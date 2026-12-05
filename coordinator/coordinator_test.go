package coordinator_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"longtask/coordinator"
	"longtask/mock"
	"longtask/taskstore"
)

func testConfig() coordinator.Config {
	return coordinator.Config{
		LeaseDuration:   10 * time.Second,
		ProgressTimeout: 25 * time.Second,
		SubtaskTimeout:  20 * time.Second,
	}
}

func newHarness(t *testing.T) (*coordinator.Coordinator, *mock.FakeClock, *taskstore.Store) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "store")
	store, err := taskstore.NewStore(dir)
	if err != nil {
		t.Fatalf("new store: %v", err)
	}
	clock := mock.NewFakeClock(time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC))
	return coordinator.New(store, clock, testConfig()), clock, store
}

func setupRunningTask(t *testing.T, coord *coordinator.Coordinator) (string, string, int64) {
	t.Helper()
	const task = "t1"
	if _, err := coord.CreateTask(task, []string{"a", "b"}); err != nil {
		t.Fatalf("create: %v", err)
	}
	st, err := coord.Acquire(task, "w1")
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	return task, "w1", st.FencingToken
}

// 心跳只续租，不产生真实进展；持续假活跃应在租约新鲜时被识别为停滞并接管。
func TestFakeActiveTakeoverWhileLeaseFresh(t *testing.T) {
	coord, clock, _ := newHarness(t)
	task, worker, token := setupRunningTask(t, coord)

	if err := coord.StartSubtask(task, worker, token, "a"); err != nil {
		t.Fatalf("start: %v", err)
	}
	clock.Advance(2 * time.Second)
	if _, err := coord.WriteSubtaskResult(task, worker, token, "a", 64, nil, nil); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := coord.StartSubtask(task, worker, token, "b"); err != nil {
		t.Fatalf("start b: %v", err)
	}

	// 以小于租约的间隔持续心跳，租约始终保持新鲜。
	for i := 0; i < 6; i++ {
		clock.Advance(8 * time.Second)
		if _, _, err := coord.Heartbeat(task, worker, token, ""); err != nil {
			t.Fatalf("heartbeat: %v", err)
		}
	}

	eval, st, err := coord.Evaluate(task)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if st.LeaseExpiresAt == nil || clock.Now().Before(*st.LeaseExpiresAt) == false {
		t.Fatalf("lease should be fresh, expires=%v now=%v", st.LeaseExpiresAt, clock.Now())
	}
	if !eval.ShouldTakeover {
		t.Fatalf("expected takeover for fake-active worker, reasons=%v", eval.Reasons)
	}
	if !contains(eval.Reasons, coordinator.ReasonProgressStalled) ||
		!contains(eval.Reasons, coordinator.ReasonSubtasksAllStuck) {
		t.Fatalf("missing stall reasons: %v", eval.Reasons)
	}

	st, _, err = coord.Takeover(task, "w2")
	if err != nil {
		t.Fatalf("takeover: %v", err)
	}
	if st.FencingToken != token+1 || st.Owner != "w2" {
		t.Fatalf("unexpected owner/fencing after takeover: %s/%d", st.Owner, st.FencingToken)
	}
	if len(st.StallReasons) == 0 || len(st.TakeoverLog) != 1 {
		t.Fatalf("stall evidence or takeover log not persisted")
	}
}

// 没有心跳导致租约过期时，即使进展信号不足也应接管。
func TestLeaseExpiryTakeover(t *testing.T) {
	coord, clock, _ := newHarness(t)
	task, worker, token := setupRunningTask(t, coord)

	clock.Advance(testConfig().LeaseDuration + time.Second)
	eval, _, err := coord.Evaluate(task)
	if err != nil {
		t.Fatalf("evaluate: %v", err)
	}
	if !eval.LeaseExpired || !eval.ShouldTakeover {
		t.Fatalf("expected lease-expired takeover, eval=%+v", eval)
	}
	st, _, err := coord.Takeover(task, "w2")
	if err != nil {
		t.Fatalf("takeover: %v", err)
	}
	if st.FencingToken != token+1 {
		t.Fatalf("fencing not incremented")
	}
	_ = worker
}

// 重复心跳幂等：回放同一回执、不续租、不新增回执。
func TestDuplicateHeartbeatIdempotent(t *testing.T) {
	coord, clock, _ := newHarness(t)
	task, worker, token := setupRunningTask(t, coord)

	first, st, err := coord.Heartbeat(task, worker, token, "req-1")
	if err != nil {
		t.Fatalf("heartbeat: %v", err)
	}
	firstExpiry := st.LeaseExpiresAt
	clock.Advance(5 * time.Second)
	second, st2, err := coord.Heartbeat(task, worker, token, "req-1")
	if err != nil {
		t.Fatalf("duplicate heartbeat: %v", err)
	}
	if !second.Duplicate || second.ID != first.ID {
		t.Fatalf("duplicate not recognized: first=%+v second=%+v", first, second)
	}
	if !st2.LeaseExpiresAt.Equal(*firstExpiry) {
		t.Fatalf("duplicate heartbeat must not renew lease: %v vs %v",
			st2.LeaseExpiresAt, firstExpiry)
	}
	receipts := countReceipts(st2, taskstore.ReceiptHeartbeat)
	if receipts != 1 { // 一次真实心跳 + 一次重复请求，只应保留一条心跳回执
		t.Fatalf("expected exactly 1 heartbeat receipt after duplicate, got %d", receipts)
	}
}

// 旧执行者在接管后的迟到回写必须被 fencing token 拒绝，且拒绝回执落盘。
func TestStaleWriteFencingRejected(t *testing.T) {
	coord, clock, _ := newHarness(t)
	task, worker, tokenA := setupRunningTask(t, coord)
	if err := coord.StartSubtask(task, worker, tokenA, "a"); err != nil {
		t.Fatalf("start: %v", err)
	}
	clock.Advance(testConfig().LeaseDuration + time.Second)
	st, _, err := coord.Takeover(task, "w2")
	if err != nil {
		t.Fatalf("takeover: %v", err)
	}
	tokenB := st.FencingToken

	if _, _, err := coord.Heartbeat(task, worker, tokenA, "late"); !errors.Is(err, coordinator.ErrFencing) {
		t.Fatalf("expected ErrFencing for stale heartbeat, got %v", err)
	}
	if _, err := coord.WriteSubtaskResult(task, worker, tokenA, "a", 10, nil, nil); !errors.Is(err, coordinator.ErrFencing) {
		t.Fatalf("expected ErrFencing for stale write, got %v", err)
	}

	final, err := coord.Load(task)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	rejected := 0
	for _, r := range final.Receipts {
		if !r.Accepted && r.Reason == "fencing_token_mismatch" {
			rejected++
		}
	}
	if rejected != 2 {
		t.Fatalf("expected 2 persisted rejection receipts, got %d", rejected)
	}

	// 新 token 的回写正常接受。
	if err := coord.StartSubtask(task, "w2", tokenB, "a"); err != nil {
		t.Fatalf("new owner start: %v", err)
	}
	if _, err := coord.WriteSubtaskResult(task, "w2", tokenB, "a", 10, nil, nil); err != nil {
		t.Fatalf("new owner write: %v", err)
	}
}

// 恢复必须跳过已完成子任务，并让未完成子任务复用已累积的读取偏移。
func TestRecoverReusesUnfinishedReads(t *testing.T) {
	coord, _, _ := newHarness(t)
	task, worker, token := setupRunningTask(t, coord)

	if err := coord.StartSubtask(task, worker, token, "a"); err != nil {
		t.Fatalf("start a: %v", err)
	}
	if _, err := coord.WriteSubtaskResult(task, worker, token, "a", 128, nil, nil); err != nil {
		t.Fatalf("write a: %v", err)
	}
	if err := coord.StartSubtask(task, worker, token, "b"); err != nil {
		t.Fatalf("start b: %v", err)
	}

	st, _, err := coord.Takeover(task, "w2")
	if err != nil {
		t.Fatalf("takeover: %v", err)
	}
	items, final, err := coord.Recover(task, st.FencingToken)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if len(items) != 1 || items[0].SubtaskID != "b" || items[0].Offset != 128 {
		t.Fatalf("unexpected resume items: %+v", items)
	}
	if final.GlobalOffset != 128 {
		t.Fatalf("global offset not retained: %d", final.GlobalOffset)
	}
	// 接管时运行中的子任务应回退为 pending，等待新执行者续跑。
	for _, sub := range final.Subtasks {
		if sub.ID == "b" && sub.Status != taskstore.SubPending {
			t.Fatalf("subtask b should be pending after takeover, got %s", sub.Status)
		}
	}
}

func contains(xs []string, target string) bool {
	for _, x := range xs {
		if x == target {
			return true
		}
	}
	return false
}

func countReceipts(st *taskstore.State, action string) int {
	n := 0
	for _, r := range st.Receipts {
		if r.Action == action {
			n++
		}
	}
	return n
}
