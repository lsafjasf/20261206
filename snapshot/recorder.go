// Package snapshot 记录积压快照与降级标记，写入时保留上一份旧值。
package snapshot

import (
	"sync"
	"time"

	"eventwake/internal/jsonfile"
	"eventwake/scheduler"
)

// Thresholds 定义触发降级的阈值。
type Thresholds struct {
	MaxBacklog int
	MaxWait    time.Duration
}

// Degrade 表示降级标记，含旧值便于审计。
type Degrade struct {
	Active bool     `json:"active"`
	Reason string   `json:"reason,omitempty"`
	Prev   *Degrade `json:"prev,omitempty"`
}

// Snapshot 是一次积压快照，current/previous 同时保留，降级标记也保留旧值。
type Snapshot struct {
	Sequence        int                `json:"sequence"`
	At              time.Time          `json:"at"`
	Current         scheduler.Backlog  `json:"current"`
	Previous        *scheduler.Backlog `json:"previous,omitempty"`
	Degrade         Degrade            `json:"degrade"`
	PreviousDegrade *Degrade           `json:"previous_degrade,omitempty"`
}

// Recorder 管理快照文件。
type Recorder struct {
	mu        sync.Mutex
	path      string
	history   []Snapshot
	threshold Thresholds
	lastDeg   *Degrade
}

// NewRecorder 创建快照记录器。
func NewRecorder(path string, t Thresholds) *Recorder {
	return &Recorder{path: path, threshold: t}
}

// Evaluate 根据积压与等待时长计算降级标记。
func (r *Recorder) Evaluate(b scheduler.Backlog) Degrade {
	d := Degrade{Active: false}
	if b.Total >= r.threshold.MaxBacklog {
		d.Active = true
		d.Reason = "backlog_over_threshold"
	} else if b.OldestWaitMillis >= r.threshold.MaxWait.Milliseconds() {
		d.Active = true
		d.Reason = "wait_over_threshold"
	}
	return d
}

// Record 生成一份新快照，保留上一份积压与上一份降级标记的旧值。
func (r *Recorder) Record(b scheduler.Backlog) (Snapshot, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	var prevBacklog *scheduler.Backlog
	if len(r.history) > 0 {
		pb := r.history[len(r.history)-1].Current
		prevBacklog = &pb
	}
	prevDeg := r.lastDeg

	d := r.Evaluate(b)
	if prevDeg != nil {
		cp := *prevDeg
		d.Prev = &cp
	}

	snap := Snapshot{
		Sequence:        len(r.history) + 1,
		At:              b.At,
		Current:         b,
		Previous:        prevBacklog,
		Degrade:         d,
		PreviousDegrade: prevDeg,
	}
	r.history = append(r.history, snap)
	next := append([]Snapshot(nil), r.history...)
	if err := jsonfile.WriteJSON(r.path, next); err != nil {
		return Snapshot{}, err
	}
	dd := d
	r.lastDeg = &dd
	return snap, nil
}

// History 返回已记录快照的副本。
func (r *Recorder) History() []Snapshot {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]Snapshot(nil), r.history...)
}

// Path 返回快照文件路径。
func (r *Recorder) Path() string { return r.path }
