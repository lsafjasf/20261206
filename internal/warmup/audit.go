package warmup

import (
	"fmt"
	"math"
	"sort"
)

// RecordManual appends an operator decision. Automatic results live in a
// different file so neither record can silently overwrite the other.
func (s *Store) RecordManual(runID, modelVersion string, budget float64, selected []string, note string) (ManualDecision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	existing, err := loadList[ManualDecision](s.File(manualFile))
	if err != nil {
		return ManualDecision{}, err
	}
	for _, decision := range existing {
		if decision.RunID == runID {
			return ManualDecision{}, fmt.Errorf("run_id %q already has a manual decision", runID)
		}
	}
	decision := ManualDecision{
		RunID:        runID,
		ModelVersion: modelVersion,
		Budget:       budget,
		Selected:     uniqueStrings(selected),
		Note:         note,
		CreatedAt:    s.now().UTC(),
	}
	if err := appendList(s.File(manualFile), decision); err != nil {
		return ManualDecision{}, err
	}
	return decision, nil
}

// ManualDecisions returns all separately persisted operator decisions.
func (s *Store) ManualDecisions() ([]ManualDecision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return loadList[ManualDecision](s.File(manualFile))
}

// AutomaticResults returns all system-generated decisions.
func (s *Store) AutomaticResults() ([]AutomaticResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return loadList[AutomaticResult](s.File(automaticFile))
}

// Reconcile locks the two audit streams by run ID and reports the exact
// selection difference and its positional range.
func (s *Store) Reconcile(runID string) (Reconciliation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	manuals, err := loadList[ManualDecision](s.File(manualFile))
	if err != nil {
		return Reconciliation{}, err
	}
	automatics, err := loadList[AutomaticResult](s.File(automaticFile))
	if err != nil {
		return Reconciliation{}, err
	}
	result := Reconciliation{
		RunID:         runID,
		Common:        []string{},
		OnlyManual:    []string{},
		OnlyAutomatic: []string{},
		RangeStart:    0,
		RangeEnd:      0,
		CheckedAt:     s.now().UTC(),
	}
	var manual *ManualDecision
	for i := range manuals {
		if manuals[i].RunID == runID {
			manual = &manuals[i]
		}
	}
	var automatic *AutomaticResult
	for i := range automatics {
		if automatics[i].RunID == runID {
			automatic = &automatics[i]
		}
	}
	switch {
	case manual == nil && automatic == nil:
		result.Status = "not_found"
		return s.persistReconciliation(result)
	case manual == nil:
		result.AutomaticCount = len(automatic.Selected)
		result.AutomaticCreatedAt = automatic.CreatedAt
		result.Status = "missing_manual"
		return s.persistReconciliation(result)
	case automatic == nil:
		setManualAuditFields(manual, &result)
		result.Status = "missing_automatic"
		return s.persistReconciliation(result)
	}

	setManualAuditFields(manual, &result)
	result.AutomaticCount = len(automatic.Selected)
	result.AutomaticCreatedAt = automatic.CreatedAt
	result.BudgetDelta = round(manual.Budget-automatic.Budget, 6)
	result.Common, result.OnlyManual, result.OnlyAutomatic = compareSelections(manual.Selected, automatic.Selected)
	result.DifferenceCount = len(result.OnlyManual) + len(result.OnlyAutomatic)
	result.RangeStart, result.RangeEnd = differenceRange(
		manual.Selected,
		automatic.Selected,
		result.OnlyManual,
		result.OnlyAutomatic,
	)
	result.Matched = result.DifferenceCount == 0 &&
		manual.ModelVersion == automatic.ModelVersion &&
		math.Abs(result.BudgetDelta) < 1e-9
	switch {
	case result.Matched:
		result.Status = "matched"
	case manual.ModelVersion != automatic.ModelVersion:
		result.Status = "version_mismatch"
	case math.Abs(result.BudgetDelta) >= 1e-9:
		result.Status = "budget_mismatch"
	default:
		result.Status = "selection_mismatch"
	}
	return s.persistReconciliation(result)
}

func setManualAuditFields(decision *ManualDecision, result *Reconciliation) {
	result.ManualCount = len(decision.Selected)
	result.ManualCreatedAt = decision.CreatedAt
}

func (s *Store) persistReconciliation(result Reconciliation) (Reconciliation, error) {
	if err := appendList(s.File(reconcileFile), result); err != nil {
		return Reconciliation{}, err
	}
	return result, nil
}

func compareSelections(manual, automatic []string) (common, onlyManual, onlyAuto []string) {
	manualSet := make(map[string]struct{}, len(manual))
	autoSet := make(map[string]struct{}, len(automatic))
	for _, query := range manual {
		manualSet[query] = struct{}{}
	}
	for _, query := range automatic {
		autoSet[query] = struct{}{}
	}

	common = make([]string, 0)
	onlyManual = make([]string, 0)
	onlyAuto = make([]string, 0)
	for _, query := range manual {
		if _, ok := autoSet[query]; ok {
			common = append(common, query)
		} else if _, exists := manualSet[query]; exists {
			onlyManual = append(onlyManual, query)
			delete(manualSet, query)
		}
	}
	for _, query := range automatic {
		if _, ok := manualSet[query]; !ok {
			onlyAuto = append(onlyAuto, query)
		}
	}
	sort.Strings(common)
	return common, onlyManual, onlyAuto
}

func differenceRange(manual, automatic, onlyManual, onlyAuto []string) (int, int) {
	if len(onlyManual) == 0 && len(onlyAuto) == 0 {
		return 0, 0
	}
	union := append([]string(nil), manual...)
	union = append(union, automatic...)
	union = uniqueStrings(union)
	sort.Strings(union)
	differences := make(map[string]struct{}, len(onlyManual)+len(onlyAuto))
	for _, query := range onlyManual {
		differences[query] = struct{}{}
	}
	for _, query := range onlyAuto {
		differences[query] = struct{}{}
	}
	start, end := -1, -1
	for i, query := range union {
		if _, differs := differences[query]; differs {
			if start == -1 {
				start = i
			}
			end = i
		}
	}
	return start, end
}

func uniqueStrings(values []string) []string {
	seen := make(map[string]struct{}, len(values))
	result := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" {
			continue
		}
		if _, exists := seen[value]; exists {
			continue
		}
		seen[value] = struct{}{}
		result = append(result, value)
	}
	return result
}
