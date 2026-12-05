package budget

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// ErrNotFound 表示任务状态文件不存在。
var ErrNotFound = errors.New("budget task not found")

// Outbox 收集一次任务事务中需要追加到全局 JSON 制品文件的记录。
type Outbox struct {
	Snapshots []BudgetSnapshot
	Overruns  []OverrunSource
	Approvals []Approval
}

// Store 以 JSON 文件持久化预算任务与三类制品：
//
//	<dir>/tasks/<taskId>.json   任务完整状态（原子重命名）
//	<dir>/snapshots.json        预算快照数组
//	<dir>/overruns.json         超额来源数组
//	<dir>/approvals.json        人工追加预算 / 人工放行数组
//
// 所有变更在同一把锁内串行化，任务状态与同事务制品要么一起落盘，
// 要么 fn 返回错误时整体丢弃。
type Store struct {
	dir string
	mu  sync.Mutex
}

// NewStore 创建存储目录。
func NewStore(dir string) (*Store, error) {
	if dir == "" {
		dir = "data"
	}
	if err := os.MkdirAll(filepath.Join(dir, "tasks"), 0o755); err != nil {
		return nil, fmt.Errorf("create store dir: %w", err)
	}
	return &Store{dir: dir}, nil
}

// Dir 返回数据目录。
func (s *Store) Dir() string { return s.dir }

func (s *Store) taskPath(taskID string) string {
	return filepath.Join(s.dir, "tasks", taskID+".json")
}

func (s *Store) artifactPath(name string) string {
	return filepath.Join(s.dir, name+".json")
}

// writeJSONAtomic 以「临时文件 + 原子重命名」写入 JSON，避免读到半截文件。
func writeJSONAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", filepath.Base(path), err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write temp %s: %w", path, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename %s: %w", path, err)
	}
	return nil
}

// CreateTask 写入初始任务；已存在则返回错误。
func (s *Store) CreateTask(t *Task) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	path := s.taskPath(t.ID)
	if _, err := os.Stat(path); err == nil {
		return fmt.Errorf("task %s already exists", t.ID)
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat task: %w", err)
	}
	return s.persistTaskLocked(t)
}

// LoadTask 读取任务状态；不存在返回 ErrNotFound。
func (s *Store) LoadTask(taskID string) (*Task, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.loadLocked(taskID)
}

func (s *Store) loadLocked(taskID string) (*Task, error) {
	data, err := os.ReadFile(s.taskPath(taskID))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("read task: %w", err)
	}
	var t Task
	if err := json.Unmarshal(data, &t); err != nil {
		return nil, fmt.Errorf("decode task %s: %w", taskID, err)
	}
	if t.RequestIndex == nil {
		t.RequestIndex = map[string]int64{}
	}
	return &t, nil
}

func (s *Store) persistTaskLocked(t *Task) error {
	t.UpdatedAt = timeNow()
	return writeJSONAtomic(s.taskPath(t.ID), t)
}

// UpdateTask 在一次串行事务中读取任务、执行 fn、落盘任务并追加 outbox 制品。
// fn 内对 *Task 与 *Outbox 的修改在返回 nil 后统一持久化；返回错误则全部丢弃。
func (s *Store) UpdateTask(taskID string, fn func(t *Task, out *Outbox) error) (*Task, *Outbox, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	t, err := s.loadLocked(taskID)
	if err != nil {
		return nil, nil, err
	}
	out := &Outbox{}
	if err := fn(t, out); err != nil {
		return nil, nil, err
	}
	if err := s.persistTaskLocked(t); err != nil {
		return nil, nil, err
	}
	if err := s.flushOutboxLocked(out); err != nil {
		return nil, nil, err
	}
	return t, out, nil
}

func (s *Store) flushOutboxLocked(out *Outbox) error {
	if len(out.Snapshots) > 0 {
		if err := appendJSONArray(s.artifactPath("snapshots"), out.Snapshots,
			func(x BudgetSnapshot) int64 { return x.ID },
			func(x *BudgetSnapshot, id int64) { x.ID = id }); err != nil {
			return err
		}
	}
	if len(out.Overruns) > 0 {
		if err := appendJSONArray(s.artifactPath("overruns"), out.Overruns,
			func(x OverrunSource) int64 { return x.ID },
			func(x *OverrunSource, id int64) { x.ID = id }); err != nil {
			return err
		}
	}
	if len(out.Approvals) > 0 {
		if err := appendJSONArray(s.artifactPath("approvals"), out.Approvals,
			func(x Approval) int64 { return x.ID },
			func(x *Approval, id int64) { x.ID = id }); err != nil {
			return err
		}
	}
	return nil
}

// appendJSONArray 把 items 追加到 path 对应的 JSON 数组文件；
// ID 为 0 的记录按既有数组长度顺序分配单调 ID，并回写 outbox 切片。
func appendJSONArray[T any](path string, items []T, idOf func(T) int64, setID func(*T, int64)) error {
	var existing []T
	data, err := os.ReadFile(path)
	switch {
	case err == nil:
		if err := json.Unmarshal(data, &existing); err != nil {
			return fmt.Errorf("decode %s: %w", filepath.Base(path), err)
		}
	case errors.Is(err, os.ErrNotExist):
		existing = nil
	default:
		return fmt.Errorf("read %s: %w", path, err)
	}
	start := int64(len(existing))
	for i := range items {
		if idOf(items[i]) == 0 {
			setID(&items[i], start+int64(i)+1)
		}
	}
	existing = append(existing, items...)
	return writeJSONAtomic(path, existing)
}

// ListTasks 返回全部任务（按创建时间排序）。
func (s *Store) ListTasks() ([]*Task, error) {
	entries, err := os.ReadDir(filepath.Join(s.dir, "tasks"))
	if err != nil {
		return nil, fmt.Errorf("read tasks dir: %w", err)
	}
	var tasks []*Task
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		id := strings.TrimSuffix(e.Name(), ".json")
		t, err := s.LoadTask(id)
		if err != nil {
			return nil, err
		}
		tasks = append(tasks, t)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].CreatedAt.Before(tasks[j].CreatedAt) })
	return tasks, nil
}

// ListSnapshots 读取预算快照，可按 taskID 过滤（空串表示全部）。
func (s *Store) ListSnapshots(taskID string) ([]BudgetSnapshot, error) {
	var all []BudgetSnapshot
	if err := readJSONArray(s.artifactPath("snapshots"), &all); err != nil {
		return nil, err
	}
	return filterByTask(all, taskID, func(x BudgetSnapshot) string { return x.TaskID }), nil
}

// ListOverruns 读取超额来源，可按 taskID 过滤。
func (s *Store) ListOverruns(taskID string) ([]OverrunSource, error) {
	var all []OverrunSource
	if err := readJSONArray(s.artifactPath("overruns"), &all); err != nil {
		return nil, err
	}
	return filterByTask(all, taskID, func(x OverrunSource) string { return x.TaskID }), nil
}

// ListApprovals 读取人工放行/追加预算记录，可按 taskID 过滤。
func (s *Store) ListApprovals(taskID string) ([]Approval, error) {
	var all []Approval
	if err := readJSONArray(s.artifactPath("approvals"), &all); err != nil {
		return nil, err
	}
	return filterByTask(all, taskID, func(x Approval) string { return x.TaskID }), nil
}

func readJSONArray(path string, dst any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %s: %w", filepath.Base(path), err)
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("decode %s: %w", filepath.Base(path), err)
	}
	return nil
}

func filterByTask[T any](items []T, taskID string, taskOf func(T) string) []T {
	if taskID == "" {
		return items
	}
	out := make([]T, 0, len(items))
	for _, x := range items {
		if taskOf(x) == taskID {
			out = append(out, x)
		}
	}
	return out
}
