package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"sync"

	"actionaudit/internal/model"
)

type Store struct {
	mu         sync.RWMutex
	dir        string
	mockPath   string
	plans      map[string]model.Plan
	runs       map[int]model.Run
	rules      map[string]model.Rule
	audits     map[int]model.Audit
	objections []model.Objection
	scores     []model.ScoreRecord
}

func Open(dir, mockPath string) (*Store, error) {
	if dir == "" {
		return nil, errors.New("data directory is required")
	}
	if err := os.MkdirAll(filepath.Join(dir, "audits"), 0o755); err != nil {
		return nil, err
	}
	store := &Store{
		dir:        dir,
		mockPath:   mockPath,
		plans:      map[string]model.Plan{},
		runs:       map[int]model.Run{},
		rules:      map[string]model.Rule{},
		audits:     map[int]model.Audit{},
		objections: []model.Objection{},
		scores:     []model.ScoreRecord{},
	}
	var mock MockDataset
	mockLoaded := false
	if mockPath != "" {
		dataset, err := LoadMock(mockPath)
		if err != nil {
			if !os.IsNotExist(err) {
				return nil, err
			}
		} else {
			report := VerifyMock(dataset)
			if !report.OK {
				return nil, fmt.Errorf("mock data invalid: %s", firstIssue(report))
			}
			mock = dataset
			mockLoaded = true
		}
	}

	plans, hadPlans, err := loadList[model.Plan](filepath.Join(dir, "plans.json"))
	if err != nil {
		return nil, err
	}
	if !hadPlans && mockLoaded {
		plans = mock.Plans
	}
	for i := range plans {
		model.NormalizePlan(&plans[i])
		store.plans[plans[i].ID] = plans[i]
	}

	runs, hadRuns, err := loadList[model.Run](filepath.Join(dir, "runs.json"))
	if err != nil {
		return nil, err
	}
	if !hadRuns && mockLoaded {
		runs = mock.Runs
	}
	for _, run := range runs {
		store.runs[run.RunNo] = run
	}

	rules, hadRules, err := loadList[model.Rule](filepath.Join(dir, "rules.json"))
	if err != nil {
		return nil, err
	}
	if !hadRules {
		if mockLoaded && len(mock.Rules) > 0 {
			rules = mock.Rules
		} else {
			rules = DefaultRules()
		}
	}
	for _, rule := range rules {
		store.rules[rule.ID] = rule
	}

	if err := store.loadAudits(); err != nil {
		return nil, err
	}
	objections, _, err := loadList[model.Objection](filepath.Join(dir, "objections.json"))
	if err != nil {
		return nil, err
	}
	store.objections = objections
	scores, _, err := loadList[model.ScoreRecord](filepath.Join(dir, "scores.json"))
	if err != nil {
		return nil, err
	}
	store.scores = scores

	if err := store.persistIfMissing("plans.json", hadPlans, store.planSliceLocked()); err != nil {
		return nil, err
	}
	if err := store.persistIfMissing("runs.json", hadRuns, store.runSliceLocked()); err != nil {
		return nil, err
	}
	if err := store.persistIfMissing("rules.json", hadRules, store.ruleSliceLocked()); err != nil {
		return nil, err
	}
	if _, err := os.Stat(filepath.Join(dir, "objections.json")); os.IsNotExist(err) {
		if err := writeJSONAtomic(filepath.Join(dir, "objections.json"), store.objections); err != nil {
			return nil, err
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "scores.json")); os.IsNotExist(err) {
		if err := writeJSONAtomic(filepath.Join(dir, "scores.json"), store.scores); err != nil {
			return nil, err
		}
	}
	return store, nil
}

func (s *Store) loadAudits() error {
	entries, err := os.ReadDir(filepath.Join(s.dir, "audits"))
	if err != nil {
		return err
	}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || filepath.Ext(entry.Name()) != ".json" {
			continue
		}
		names = append(names, entry.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		var audit model.Audit
		found, err := loadJSON(filepath.Join(s.dir, "audits", name), &audit)
		if err != nil {
			return err
		}
		if found {
			s.audits[audit.RunNo] = audit
		}
	}
	return nil
}

func (s *Store) persistIfMissing(name string, existed bool, value any) error {
	if existed {
		return nil
	}
	return writeJSONAtomic(filepath.Join(s.dir, name), value)
}

func (s *Store) planSliceLocked() []model.Plan {
	plans := make([]model.Plan, 0, len(s.plans))
	for _, plan := range s.plans {
		plans = append(plans, clone(plan))
	}
	sort.Slice(plans, func(i, j int) bool { return plans[i].ID < plans[j].ID })
	return plans
}

func (s *Store) runSliceLocked() []model.Run {
	runs := make([]model.Run, 0, len(s.runs))
	for _, run := range s.runs {
		runs = append(runs, clone(run))
	}
	sort.Slice(runs, func(i, j int) bool { return runs[i].RunNo < runs[j].RunNo })
	return runs
}

func (s *Store) ruleSliceLocked() []model.Rule {
	rules := make([]model.Rule, 0, len(s.rules))
	for _, rule := range s.rules {
		rules = append(rules, clone(rule))
	}
	sort.Slice(rules, func(i, j int) bool { return rules[i].ID < rules[j].ID })
	return rules
}

func (s *Store) Plans() []model.Plan {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.planSliceLocked()
}

func (s *Store) Plan(id string) (model.Plan, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	plan, ok := s.plans[id]
	if !ok {
		return model.Plan{}, false
	}
	return clone(plan), true
}

func (s *Store) Runs() []model.Run {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.runSliceLocked()
}

func (s *Store) Run(runNo int) (model.Run, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	run, ok := s.runs[runNo]
	if !ok {
		return model.Run{}, false
	}
	return clone(run), true
}

func (s *Store) Rules() []model.Rule {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.ruleSliceLocked()
}

func (s *Store) Rule(id string) (model.Rule, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	rule, ok := s.rules[id]
	if !ok {
		return model.Rule{}, false
	}
	return clone(rule), true
}

func (s *Store) Audit(runNo int) (model.Audit, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	audit, ok := s.audits[runNo]
	if !ok {
		return model.Audit{}, false
	}
	return clone(audit), true
}

func (s *Store) Audits() []model.Audit {
	s.mu.RLock()
	defer s.mu.RUnlock()
	audits := make([]model.Audit, 0, len(s.audits))
	for _, audit := range s.audits {
		audits = append(audits, clone(audit))
	}
	sort.Slice(audits, func(i, j int) bool { return audits[i].RunNo < audits[j].RunNo })
	return audits
}

func (s *Store) Dir() string {
	return s.dir
}

func (s *Store) MockPath() string {
	return s.mockPath
}

func (s *Store) VerifyMockFile() (MockReport, error) {
	dataset, err := LoadMock(s.mockPath)
	if err != nil {
		return MockReport{}, err
	}
	return VerifyMock(dataset), nil
}

func (s *Store) saveList(name string, value any) error {
	return writeJSONAtomic(filepath.Join(s.dir, name), value)
}

func loadList[T any](path string) ([]T, bool, error) {
	var list []T
	found, err := loadJSON(path, &list)
	if err != nil || !found {
		return nil, found, err
	}
	if list == nil {
		list = []T{}
	}
	return list, true, nil
}

func loadJSON(path string, value any) (bool, error) {
	payload, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return false, nil
		}
		return false, err
	}
	if len(payload) == 0 {
		return true, nil
	}
	if err := json.Unmarshal(payload, value); err != nil {
		return true, fmt.Errorf("parse %s: %w", path, err)
	}
	return true, nil
}

func writeJSONAtomic(path string, value any) error {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	payload = append(payload, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tempName := temp.Name()
	defer os.Remove(tempName)
	if _, err := temp.Write(payload); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Sync(); err != nil {
		temp.Close()
		return err
	}
	if err := temp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tempName, 0o644); err != nil {
		return err
	}
	return os.Rename(tempName, path)
}

func firstIssue(report MockReport) string {
	if len(report.Issues) == 0 {
		return "unknown issue"
	}
	return report.Issues[0].Message
}

func clone[T any](in T) T {
	payload, err := json.Marshal(in)
	if err != nil {
		return in
	}
	var out T
	if err := json.Unmarshal(payload, &out); err != nil {
		return in
	}
	return out
}
