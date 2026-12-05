package attach

import (
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"
)

const storeVersion = 1

// Store is the file-backed repository. JSON snapshots are written atomically
// and the content blobs live separately under blobs/<digest>.
type Store struct {
	dir string
	mu  sync.RWMutex

	seq         map[string]int
	tasks       map[string]*Task
	attachments map[string]*Attachment
	copies      map[string]*Copy
	callbacks   []*Callback
	cleanups    []*CleanupRecord
	blobRefs    map[string]int
}

func OpenStore(dir string) (*Store, error) {
	if err := ensureDir(filepath.Join(dir, "blobs")); err != nil {
		return nil, err
	}
	store := &Store{
		dir:         dir,
		seq:         map[string]int{},
		tasks:       map[string]*Task{},
		attachments: map[string]*Attachment{},
		copies:      map[string]*Copy{},
		blobRefs:    map[string]int{},
	}
	if err := store.load(); err != nil {
		return nil, err
	}
	return store, nil
}

func (s *Store) Dir() string { return s.dir }

func (s *Store) load() error {
	statePath := filepath.Join(s.dir, "state.json")
	if fileExists(statePath) {
		var snapshot StateSnapshot
		if err := readJSON(statePath, &snapshot); err != nil {
			return err
		}
		s.seq = snapshot.Seq
		if s.seq == nil {
			s.seq = map[string]int{}
		}
		s.tasks = snapshot.Tasks
		if s.tasks == nil {
			s.tasks = map[string]*Task{}
		}
		s.attachments = snapshot.Attachments
		if s.attachments == nil {
			s.attachments = map[string]*Attachment{}
		}
		s.copies = snapshot.Copies
		if s.copies == nil {
			s.copies = map[string]*Copy{}
		}
		s.blobRefs = snapshot.BlobRefs
		if s.blobRefs == nil {
			s.blobRefs = map[string]int{}
		}
	}

	if fileExists(filepath.Join(s.dir, "callbacks.json")) {
		var callbacks []*Callback
		if err := readJSON(filepath.Join(s.dir, "callbacks.json"), &callbacks); err != nil {
			return err
		}
		s.callbacks = callbacks
	}
	if fileExists(filepath.Join(s.dir, "cleanups.json")) {
		var cleanups []*CleanupRecord
		if err := readJSON(filepath.Join(s.dir, "cleanups.json"), &cleanups); err != nil {
			return err
		}
		s.cleanups = cleanups
	}
	return nil
}

func (s *Store) persistLocked() error {
	snapshot := StateSnapshot{
		Version:     storeVersion,
		GeneratedAt: nowUTC(),
		Seq:         s.seq,
		Tasks:       s.tasks,
		Attachments: s.attachments,
		Copies:      s.copies,
		BlobRefs:    s.blobRefs,
	}
	if err := writeJSONAtomic(filepath.Join(s.dir, "state.json"), snapshot); err != nil {
		return err
	}

	copies := make([]*Copy, 0, len(s.copies))
	for _, copy := range s.copies {
		copies = append(copies, copy)
	}
	sort.Slice(copies, func(i, j int) bool {
		if copies[i].CreatedAt.Equal(copies[j].CreatedAt) {
			return copies[i].ID < copies[j].ID
		}
		return copies[i].CreatedAt.Before(copies[j].CreatedAt)
	})
	if err := writeJSONAtomic(filepath.Join(s.dir, "uploads.json"), copies); err != nil {
		return err
	}
	if err := writeJSONAtomic(filepath.Join(s.dir, "callbacks.json"), s.callbacks); err != nil {
		return err
	}
	if err := writeJSONAtomic(filepath.Join(s.dir, "cleanups.json"), s.cleanups); err != nil {
		return err
	}

	tasks := make([]*Task, 0, len(s.tasks))
	for _, task := range s.tasks {
		tasks = append(tasks, task)
	}
	sort.Slice(tasks, func(i, j int) bool { return tasks[i].ID < tasks[j].ID })
	return writeJSONAtomic(filepath.Join(s.dir, "tasks.json"), RecordEnvelope[*Task]{
		Version:     storeVersion,
		GeneratedAt: nowUTC(),
		Items:       tasks,
	})
}

func (s *Store) Persist() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.persistLocked()
}

func (s *Store) NextID(kind, prefix string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq[kind]++
	return newPrefixedID(prefix, s.seq[kind])
}

func digestPath(dir, contentHash string) (string, error) {
	digest := contentHash
	if len(digest) == len(HashPrefix)+sha256HexLen && digest[:len(HashPrefix)] == HashPrefix {
		digest = digest[len(HashPrefix):]
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return "", fmt.Errorf("invalid content hash %q: %w", contentHash, err)
	}
	return filepath.Join(dir, "blobs", digest+".bin"), nil
}

const sha256HexLen = 64

func (s *Store) PutBlob(contentHash string, content []byte) error {
	path, err := digestPath(s.dir, contentHash)
	if err != nil {
		return err
	}
	if fileExists(path) {
		return nil
	}
	return writeFileAtomic(path, content, 0o644)
}

func (s *Store) ReadBlob(contentHash string) ([]byte, error) {
	path, err := digestPath(s.dir, contentHash)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

func writeFileAtomic(path string, content []byte, mode os.FileMode) error {
	if err := ensureDir(filepath.Dir(path)); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-tmp-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if _, err := tmp.Write(content); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpName, path)
}
