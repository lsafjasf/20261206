package handoff

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sync"
)

// Store persists tasks, handoff packages and the append-only event log.
type Store interface {
	CreateTask(ctx context.Context, task *Task) error
	GetTask(ctx context.Context, id string) (*Task, error)
	SaveTask(ctx context.Context, task *Task) error
	SaveHandoff(ctx context.Context, pkg *HandoffPackage) error
	GetHandoff(ctx context.Context, id string) (*HandoffPackage, error)
	ListHandoffs(ctx context.Context, taskID string) ([]*HandoffPackage, error)
	AppendEvent(ctx context.Context, ev Event) (Event, error)
	Events(ctx context.Context, taskID string) ([]Event, error)
}

var safeID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,128}$`)

func validID(id string) bool { return safeID.MatchString(id) }

// FileStore keeps JSON snapshots on disk and an authoritative cache in memory.
// A single mutex serializes every mutation, which also makes side-effect and
// handoff races impossible to interleave within one service process.
type FileStore struct {
	root string
	mu   sync.RWMutex

	tasks    map[string]*Task
	handoffs map[string]*HandoffPackage
	seq      map[string]int64
}

// NewFileStore opens (or creates) the snapshot directory tree under root.
func NewFileStore(root string) (*FileStore, error) {
	for _, sub := range []string{"tasks", "handoffs", "events"} {
		if err := os.MkdirAll(filepath.Join(root, sub), 0o755); err != nil {
			return nil, fmt.Errorf("init store: %w", err)
		}
	}
	s := &FileStore{
		root:     root,
		tasks:    map[string]*Task{},
		handoffs: map[string]*HandoffPackage{},
		seq:      map[string]int64{},
	}
	if err := s.load(); err != nil {
		return nil, err
	}
	return s, nil
}

func (s *FileStore) taskPath(id string) string {
	return filepath.Join(s.root, "tasks", id+".json")
}

func (s *FileStore) handoffPath(id string) string {
	return filepath.Join(s.root, "handoffs", id+".json")
}

func (s *FileStore) eventPath(taskID string) string {
	return filepath.Join(s.root, "events", taskID+".jsonl")
}

// writeAtomic writes JSON to a temp file then renames it onto the target,
// so a crash never leaves a partially-written snapshot.
func writeAtomic(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func clone[T any](in *T) (*T, error) {
	data, err := json.Marshal(in)
	if err != nil {
		return nil, err
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

var errUnsafeID = errors.New("id contains unsupported characters")
