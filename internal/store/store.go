package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"retrievalplan/internal/domain"
)

var (
	ErrNotFound = errors.New("not found")
	planIDRE    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	versionRE   = regexp.MustCompile(`^v([1-9][0-9]*)\.json$`)
)

type Store struct {
	root string
	mu   sync.Mutex
}

func New(root string) *Store {
	return &Store{root: root}
}

func (s *Store) Root() string {
	return s.root
}

func (s *Store) Init() error {
	for _, dir := range []string{
		s.root,
		filepath.Join(s.root, "plans"),
	} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return err
		}
	}
	return nil
}

func ValidatePlanID(id string) error {
	if !planIDRE.MatchString(id) {
		return fmt.Errorf("plan id must match %s", planIDRE.String())
	}
	return nil
}

func (s *Store) planDir(planID string) (string, error) {
	if err := ValidatePlanID(planID); err != nil {
		return "", err
	}
	return filepath.Join(s.root, "plans", planID), nil
}

func (s *Store) PlanPath(planID string) (string, error) {
	dir, err := s.planDir(planID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "plan.json"), nil
}

func (s *Store) VersionPath(planID string, version int) (string, error) {
	if version < 1 {
		return "", fmt.Errorf("version must be positive")
	}
	dir, err := s.planDir(planID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "versions", fmt.Sprintf("v%d.json", version)), nil
}

func RelativeVersionFile(version int) string {
	return fmt.Sprintf("versions/v%d.json", version)
}

func (s *Store) WritePlan(meta domain.PlanMeta) error {
	path, err := s.PlanPath(meta.ID)
	if err != nil {
		return err
	}
	return s.WriteJSON(path, meta)
}

func (s *Store) ReadPlan(planID string) (domain.PlanMeta, error) {
	var meta domain.PlanMeta
	path, err := s.PlanPath(planID)
	if err != nil {
		return meta, err
	}
	err = s.ReadJSON(path, &meta)
	return meta, err
}

func (s *Store) ListPlans() ([]domain.PlanMeta, error) {
	entries, err := os.ReadDir(filepath.Join(s.root, "plans"))
	if errors.Is(err, fs.ErrNotExist) {
		return []domain.PlanMeta{}, nil
	}
	if err != nil {
		return nil, err
	}
	plans := make([]domain.PlanMeta, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			meta, err := s.ReadPlan(entry.Name())
			if err == nil {
				plans = append(plans, meta)
			}
		}
	}
	sort.Slice(plans, func(i, j int) bool {
		return plans[i].UpdatedAt.After(plans[j].UpdatedAt)
	})
	return plans, nil
}

func (s *Store) WriteVersion(v domain.Version) error {
	path, err := s.VersionPath(v.PlanID, v.Version)
	if err != nil {
		return err
	}
	return s.WriteJSON(path, v)
}

func (s *Store) ReadVersion(planID string, version int) (domain.Version, error) {
	var record domain.Version
	path, err := s.VersionPath(planID, version)
	if err != nil {
		return record, err
	}
	err = s.ReadJSON(path, &record)
	return record, err
}

func (s *Store) ListVersions(planID string) ([]domain.Version, error) {
	dir, err := s.planDir(planID)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "versions"))
	if errors.Is(err, fs.ErrNotExist) {
		return []domain.Version{}, nil
	}
	if err != nil {
		return nil, err
	}
	versions := make([]domain.Version, 0, len(entries))
	for _, entry := range entries {
		version, ok := parseVersionFile(entry.Name())
		if !ok {
			continue
		}
		v, err := s.ReadVersion(planID, version)
		if err == nil {
			versions = append(versions, v)
		}
	}
	sort.Slice(versions, func(i, j int) bool {
		return versions[i].Version < versions[j].Version
	})
	return versions, nil
}

func (s *Store) CachePath(planID string, version int, requestKey string) (string, error) {
	if version < 1 {
		return "", fmt.Errorf("version must be positive")
	}
	if !regexp.MustCompile(`^[a-zA-Z0-9_-]+$`).MatchString(requestKey) {
		return "", fmt.Errorf("invalid cache key")
	}
	dir, err := s.planDir(planID)
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "cache", fmt.Sprintf("v%d-%s.json", version, requestKey)), nil
}

func (s *Store) WriteCache(env domain.CacheEnvelope) error {
	path, err := s.CachePath(env.PlanID, env.PlanVersion, env.RequestKey)
	if err != nil {
		return err
	}
	return s.WriteJSON(path, env)
}

func (s *Store) ReadCache(planID string, version int, requestKey string) (domain.CacheEnvelope, error) {
	var env domain.CacheEnvelope
	path, err := s.CachePath(planID, version, requestKey)
	if err != nil {
		return env, err
	}
	err = s.ReadJSON(path, &env)
	return env, err
}

func (s *Store) ListCaches(planID string) ([]domain.CacheEnvelope, error) {
	dir, err := s.planDir(planID)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(filepath.Join(dir, "cache"))
	if errors.Is(err, fs.ErrNotExist) {
		return []domain.CacheEnvelope{}, nil
	}
	if err != nil {
		return nil, err
	}
	results := make([]domain.CacheEnvelope, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		var env domain.CacheEnvelope
		if err := s.ReadJSON(filepath.Join(dir, "cache", entry.Name()), &env); err == nil {
			results = append(results, env)
		}
	}
	sort.Slice(results, func(i, j int) bool {
		return results[i].CreatedAt.After(results[j].CreatedAt)
	})
	return results, nil
}

func (s *Store) AppendFailures(entry domain.FailureLog) error {
	path := filepath.Join(s.root, "failures.json")
	s.mu.Lock()
	defer s.mu.Unlock()

	var entries []domain.FailureLog
	if err := s.readJSONUnlocked(path, &entries); err != nil && !errors.Is(err, ErrNotFound) {
		return err
	}
	entries = append(entries, entry)
	if len(entries) > 500 {
		entries = entries[len(entries)-500:]
	}
	return s.writeJSONUnlocked(path, entries)
}

func (s *Store) ListFailures(limit int) ([]domain.FailureLog, error) {
	path := filepath.Join(s.root, "failures.json")
	var entries []domain.FailureLog
	if err := s.ReadJSON(path, &entries); errors.Is(err, ErrNotFound) {
		return []domain.FailureLog{}, nil
	} else if err != nil {
		return nil, err
	}
	if limit > 0 && len(entries) > limit {
		entries = entries[len(entries)-limit:]
	}
	return entries, nil
}

func (s *Store) WriteJSON(path string, value any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.writeJSONUnlocked(path, value)
}

func (s *Store) ReadJSON(path string, value any) error {
	return s.readJSONUnlocked(path, value)
}

func (s *Store) readJSONUnlocked(path string, value any) error {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%w: %s", ErrNotFound, path)
	}
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, value); err != nil {
		return fmt.Errorf("decode %s: %w", path, err)
	}
	return nil
}

func (s *Store) writeJSONUnlocked(path string, value any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".tmp-*")
	if err != nil {
		return err
	}
	tmp := file.Name()
	defer os.Remove(tmp)

	enc := json.NewEncoder(file)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		file.Close()
		return err
	}
	if err := file.Chmod(0o600); err != nil {
		file.Close()
		return err
	}
	if err := file.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func parseVersionFile(name string) (int, bool) {
	match := versionRE.FindStringSubmatch(name)
	if len(match) != 2 {
		return 0, false
	}
	version, err := strconv.Atoi(match[1])
	return version, err == nil
}
