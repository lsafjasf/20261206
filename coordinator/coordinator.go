// Package coordinator 在 JSON 存储之上实现长任务租赁、停滞判定与接管。
package coordinator

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"longtask/taskstore"
)

// 停滞/接管原因，可核对、可枚举。
const (
	ReasonLeaseExpired     = "lease_expired"
	ReasonProgressStalled  = "progress_stalled"
	ReasonSubtasksAllStuck = "subtasks_all_stuck"
	ReasonSubtaskStuck     = "subtask_stuck"
	ReasonNoProgressEver   = "no_progress_ever"
)

// 回执拒绝原因。
const (
	rejectFencingMismatch = "fencing_token_mismatch"
	rejectTaskNotRunning  = "task_not_running"
	rejectUnknownSubtask  = "unknown_subtask"
	rejectSubtaskDone     = "subtask_already_finished"
)

// ErrFencing 表示旧执行者（或错误的 fencing token）迟到回写被拒绝。
var ErrFencing = errors.New("fencing token rejected: stale owner write")

// ErrNotRunning 表示任务当前不接受该操作（如已被接管或已完成）。
var ErrNotRunning = errors.New("task is not running")

// 子任务回写相关错误。
var (
	errUnknownSubtask  = errors.New("unknown subtask")
	errSubtaskFinished = errors.New("subtask already finished")
)

// Clock 抽象时间来源，mock 使用可控假时钟，生产使用 time.Now。
type Clock interface {
	Now() time.Time
}

type systemClock struct{}

func (systemClock) Now() time.Time { return time.Now() }

// Config 控制租赁与停滞阈值。
type Config struct {
	// LeaseDuration 租赁期限：超过该时长没有心跳即认为租约过期。
	LeaseDuration time.Duration
	// ProgressTimeout 最近真实进展超过该时长即判定停滞（即使心跳仍新鲜）。
	ProgressTimeout time.Duration
	// SubtaskTimeout 运行中子任务超过该时长没有更新即判定卡死。
	SubtaskTimeout time.Duration
}

// Coordinator 是任务接管协调器。
type Coordinator struct {
	store  *taskstore.Store
	clock  Clock
	config Config
}

// New 创建协调器；clock 为 nil 时使用系统时钟。
func New(store *taskstore.Store, clock Clock, cfg Config) *Coordinator {
	if clock == nil {
		clock = systemClock{}
	}
	return &Coordinator{store: store, clock: clock, config: cfg}
}

// CreateTask 建立带有一组子任务（待读取分片）的新任务。
func (c *Coordinator) CreateTask(taskID string, subtaskIDs []string) (*taskstore.State, error) {
	now := c.clock.Now()
	subs := make([]taskstore.Subtask, 0, len(subtaskIDs))
	for _, id := range subtaskIDs {
		subs = append(subs, taskstore.Subtask{ID: id, Status: taskstore.SubPending})
	}
	st := &taskstore.State{
		TaskID:        taskID,
		Status:        taskstore.StatusPending,
		Subtasks:      subs,
		NextReceiptID: 1,
		SeenRequests:  map[string]int64{},
		UpdatedAt:     now,
	}
	if err := c.store.Create(st); err != nil {
		return nil, err
	}
	return st, nil
}

// Load 返回任务当前状态的只读副本。
func (c *Coordinator) Load(taskID string) (*taskstore.State, error) {
	return c.store.Load(taskID)
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// addReceipt 追加回执并登记幂等键；返回回执是否为重复请求。
func addReceipt(st *taskstore.State, r taskstore.Receipt) bool {
	if r.RequestID != "" {
		if _, ok := st.SeenRequests[r.RequestID]; ok {
			return true
		}
	}
	r.ID = st.NextReceiptID
	st.NextReceiptID++
	if r.At.IsZero() {
		r.At = time.Now()
	}
	st.Receipts = append(st.Receipts, r)
	if r.RequestID != "" {
		st.SeenRequests[r.RequestID] = r.ID
	}
	return false
}

// checkFencing 校验回写者是否仍是当前租赁持有者。
// 旧持有者在被接管后拿到的是过期 fencing token，必须被拒绝。
func checkFencing(st *taskstore.State, token int64) error {
	if st.Status != taskstore.StatusRunning {
		return ErrNotRunning
	}
	if token != st.FencingToken {
		return ErrFencing
	}
	return nil
}

func ptrTime(t time.Time) *time.Time { return &t }

// formatOffset 把数值读取偏移渲染为可核对的位点字符串。
func formatOffset(offset int64) string {
	return "offset:" + strconv.FormatInt(offset, 10)
}

func rejectReceipt(action, worker string, token int64, reqID, reason string, now time.Time) taskstore.Receipt {
	return taskstore.Receipt{
		Action:       action,
		At:           now,
		Worker:       worker,
		FencingToken: token,
		RequestID:    reqID,
		Accepted:     false,
		Reason:       reason,
	}
}
