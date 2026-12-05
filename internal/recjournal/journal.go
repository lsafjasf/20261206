package recjournal

import (
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"reconcile/internal/store"
)

var ErrNotFound = errors.New("journal record not found")

// Journal 将冲突、裁决、补偿记录按版本写入独立 JSON 文件，
// 例如 data/journal/v1/conflicts.json、data/journal/v2/compensations.json。
type Journal[T any] struct {
	mu  sync.Mutex
	dir string
}

func New[T any](baseDir string) *Journal[T] {
	return &Journal[T]{dir: baseDir}
}

func (j *Journal[T]) path(version, kind string) string {
	return filepath.Join(j.dir, version, kind+".json")
}

func (j *Journal[T]) Append(version, kind string, record T) error {
	j.mu.Lock()
	defer j.mu.Unlock()

	path := j.path(version, kind)
	var records []T
	if err := store.LoadJSON(path, &records); err != nil {
		return err
	}
	records = append(records, record)
	return store.WriteJSONAtomic(path, records)
}

func (j *Journal[T]) List(version, kind string) ([]T, error) {
	j.mu.Lock()
	defer j.mu.Unlock()

	var records []T
	if err := store.LoadJSON(j.path(version, kind), &records); err != nil {
		return nil, err
	}
	return records, nil
}

// Replace 用完整切片覆盖某个版本/类型的日志文件（用于回写裁决结论）。
func (j *Journal[T]) Replace(version, kind string, records []T) error {
	j.mu.Lock()
	defer j.mu.Unlock()
	return store.WriteJSONAtomic(j.path(version, kind), records)
}

// ListAll 汇总所有版本目录，返回结果按版本排序。
func (j *Journal[T]) ListAll(kind string) (map[string][]T, error) {
	j.mu.Lock()
	defer j.mu.Unlock()

	out := map[string][]T{}
	entries, err := os.ReadDir(j.dir)
	if errors.Is(err, os.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	versions := make([]string, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			versions = append(versions, e.Name())
		}
	}
	sort.Strings(versions)
	for _, version := range versions {
		var records []T
		path := j.path(version, kind)
		if err := store.LoadJSON(path, &records); err != nil {
			return nil, err
		}
		out[version] = records
	}
	return out, nil
}
