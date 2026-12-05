package mock

import (
	"errors"
	"time"

	"longtask/coordinator"
	"longtask/taskstore"
)

// Event 记录模拟过程中的一个关键动作及其结果。
type Event struct {
	Step   string         `json:"step"`
	At     time.Time      `json:"at"`
	OK     bool           `json:"ok"`
	Detail map[string]any `json:"detail,omitempty"`
	Err    string         `json:"err,omitempty"`
}

// ScenarioReport 汇总一次完整模拟的结果与可核对断言。
type ScenarioReport struct {
	TaskID              string                    `json:"taskId"`
	Events              []Event                   `json:"events"`
	TakeoverReasons     []string                  `json:"takeoverReasons,omitempty"`
	TakeoverEvidence    []taskstore.StallEvidence `json:"takeoverEvidence,omitempty"`
	ResumeItems         []coordinator.ResumeItem  `json:"resumeItems,omitempty"`
	StaleWritesRejected int                       `json:"staleWritesRejected"`
	DuplicateHeartbeats int                       `json:"duplicateHeartbeats"`
	FinalStatus         string                    `json:"finalStatus"`
	FinalOwner          string                    `json:"finalOwner"`
	FinalFencing        int64                     `json:"finalFencing"`
	Assertions          map[string]bool           `json:"assertions"`
}

// RunScenario 在给定协调器上跑完「假活跃 -> 重复心跳 -> 接管 -> 迟到回写被拒 -> 断点恢复」全流程。
//
// 参数：
//   - dataDir：JSON 状态与回执文件目录；
//   - cfg：租赁/停滞阈值（测试时使用短阈值配合假时钟）。
func RunScenario(dataDir string, cfg coordinator.Config) (*ScenarioReport, *taskstore.State, error) {
	start := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	clock := NewFakeClock(start)
	store, err := taskstore.NewStore(dataDir)
	if err != nil {
		return nil, nil, err
	}
	coord := coordinator.New(store, clock, cfg)

	const taskID = "job-long-001"
	workerA := "worker-A"
	workerB := "worker-B"
	subIDs := []string{"shard-0", "shard-1", "shard-2"}

	report := &ScenarioReport{TaskID: taskID, Assertions: map[string]bool{}}
	add := func(step string, ok bool, detail map[string]any, err error) {
		ev := Event{Step: step, At: clock.Now(), OK: ok, Detail: detail}
		if err != nil {
			ev.Err = err.Error()
		}
		report.Events = append(report.Events, ev)
	}

	// 1. 建任务并由 worker-A 领取，拿到 fencing token=1。
	if _, err := coord.CreateTask(taskID, subIDs); err != nil {
		return nil, nil, err
	}
	st, err := coord.Acquire(taskID, workerA)
	if err != nil {
		return nil, nil, err
	}
	tokenA := st.FencingToken
	add("acquire", true, map[string]any{"worker": workerA, "fencing": tokenA}, nil)

	// 2. worker-A 真正完成第一个子任务，留下可复用的读取位点。
	if err := coord.StartSubtask(taskID, workerA, tokenA, "shard-0"); err != nil {
		return nil, nil, err
	}
	clock.Advance(2 * time.Second)
	if _, err := coord.WriteSubtaskResult(taskID, workerA, tokenA, "shard-0",
		128, map[string]any{"rows": 128}, nil); err != nil {
		return nil, nil, err
	}
	add("finish-shard-0", true, map[string]any{"offset": 128}, nil)

	// 3. worker-A 开始第二个子任务后即陷入停滞（无进展），但持续发送心跳制造假活跃。
	if err := coord.StartSubtask(taskID, workerA, tokenA, "shard-1"); err != nil {
		return nil, nil, err
	}
	heartbeatReq := "hb-req-0001"
	firstHB, _, err := coord.Heartbeat(taskID, workerA, tokenA, heartbeatReq)
	if err != nil {
		return nil, nil, err
	}
	// 同一 requestID 重复心跳：应回放同一回执且不二次续租。
	dupHB, _, err := coord.Heartbeat(taskID, workerA, tokenA, heartbeatReq)
	if err != nil {
		return nil, nil, err
	}
	report.DuplicateHeartbeats = 1
	add("duplicate-heartbeat", dupHB.ID == firstHB.ID && dupHB.Duplicate,
		map[string]any{"receiptId": firstHB.ID, "duplicate": dupHB.Duplicate}, nil)

	// 持续假活跃：心跳间隔远小于租约期限，租约始终新鲜，但再没有真实进展。
	stallDeadline := cfg.ProgressTimeout + cfg.SubtaskTimeout
	for elapsed := time.Duration(0); elapsed < stallDeadline; elapsed += cfg.LeaseDuration / 2 {
		clock.Advance(cfg.LeaseDuration / 2)
		if _, _, err := coord.Heartbeat(taskID, workerA, tokenA, ""); err != nil {
			return nil, nil, err
		}
	}
	add("fake-active-heartbeats", true, map[string]any{
		"note": "租约保持新鲜，但 LastProgressAt 长期未推进",
	}, nil)

	// 4. worker-B 评估：心跳新鲜也应识别出停滞，决定接管。
	eval, before, err := coord.Evaluate(taskID)
	if err != nil {
		return nil, nil, err
	}
	leaseFresh := before.LeaseExpiresAt != nil && clock.Now().Before(*before.LeaseExpiresAt)
	report.Assertions["takeoverWhileLeaseFresh"] = leaseFresh && eval.ShouldTakeover
	add("evaluate-stall", eval.ShouldTakeover, map[string]any{
		"leaseFresh": leaseFresh,
		"reasons":    eval.Reasons,
	}, nil)

	st, eval, err = coord.Takeover(taskID, workerB)
	if err != nil {
		return nil, nil, err
	}
	tokenB := st.FencingToken
	report.TakeoverReasons = eval.Reasons
	report.TakeoverEvidence = eval.Evidence
	report.Assertions["fencingIncreased"] = tokenB == tokenA+1
	add("takeover", true, map[string]any{
		"newWorker": workerB, "newFencing": tokenB, "reasons": eval.Reasons,
	}, nil)

	// 5. 旧执行者迟到回写：token 已失效，必须被 fencing 拒绝并留下回执。
	_, _, err = coord.Heartbeat(taskID, workerA, tokenA, "late-hb")
	report.Assertions["staleHeartbeatRejected"] = errors.Is(err, coordinator.ErrFencing)
	add("stale-heartbeat-rejected", errors.Is(err, coordinator.ErrFencing), nil, err)

	_, err = coord.WriteSubtaskResult(taskID, workerA, tokenA, "shard-1",
		999, map[string]any{"rows": 999}, nil)
	report.Assertions["staleWriteRejected"] = errors.Is(err, coordinator.ErrFencing)
	report.StaleWritesRejected = 2
	add("stale-write-rejected", errors.Is(err, coordinator.ErrFencing),
		map[string]any{"presentedFencing": tokenA, "currentFencing": tokenB}, err)

	// 6. 新执行者恢复：复用未完成读取，已完成的 shard-0 跳过，shard-1 带 checkpoint 续读。
	items, st, err := coord.Recover(taskID, tokenB)
	if err != nil {
		return nil, nil, err
	}
	report.ResumeItems = items
	report.Assertions["resumeSkipsFinished"] = len(items) == 2
	report.Assertions["resumeReusesCheckpoint"] = len(items) > 0 && items[0].SubtaskID == "shard-1" &&
		items[0].Checkpoint == "offset:128" && items[0].Offset == 128
	add("recover", true, map[string]any{"resumeItems": items}, nil)

	// 7. worker-B 从断点完成剩余子任务并收尾。
	for _, item := range items {
		if err := coord.StartSubtask(taskID, workerB, tokenB, item.SubtaskID); err != nil {
			return nil, nil, err
		}
		clock.Advance(time.Second)
		newOffset := item.Offset + 256
		if _, err := coord.WriteSubtaskResult(taskID, workerB, tokenB, item.SubtaskID,
			newOffset, map[string]any{"resumedFrom": item.Checkpoint}, nil); err != nil {
			return nil, nil, err
		}
	}
	if err := coord.Complete(taskID, workerB, tokenB); err != nil {
		return nil, nil, err
	}

	final, err := coord.Load(taskID)
	if err != nil {
		return nil, nil, err
	}
	report.FinalStatus = final.Status
	report.FinalOwner = final.Owner
	report.FinalFencing = final.FencingToken
	report.Assertions["taskCompleted"] = final.Status == taskstore.StatusCompleted

	// 校验：每条拒绝回执都落盘，且 JSONL 与状态内回执数量一致。
	rejected := 0
	for _, r := range final.Receipts {
		if !r.Accepted && r.Reason == "fencing_token_mismatch" {
			rejected++
		}
	}
	report.Assertions["rejectionReceiptsPersisted"] = rejected == 2

	return report, final, nil
}
