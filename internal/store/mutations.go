package store

import (
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"actionaudit/internal/model"
)

func (s *Store) SaveAudit(audit model.Audit, reason string) (model.ScoreRecord, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	if audit.ComputedAt.IsZero() {
		audit.ComputedAt = now
	}
	stored := clone(audit)
	s.audits[stored.RunNo] = stored
	if err := writeJSONAtomic(filepath.Join(s.dir, "audits", fmt.Sprintf("audit-%d.json", stored.RunNo)), stored); err != nil {
		return model.ScoreRecord{}, err
	}
	record := s.appendScoreLocked(stored, reason, now)
	if err := s.saveList("scores.json", s.scores); err != nil {
		return model.ScoreRecord{}, err
	}
	return clone(record), nil
}

func (s *Store) appendScoreLocked(audit model.Audit, reason string, now time.Time) model.ScoreRecord {
	sequence := 0
	for _, score := range s.scores {
		if score.RunNo == audit.RunNo {
			sequence++
		}
	}
	newID := fmt.Sprintf("SCORE-%d-%d", audit.RunNo, sequence+1)
	for i := range s.scores {
		if s.scores[i].RunNo == audit.RunNo && s.scores[i].Active {
			s.scores[i].Active = false
			s.scores[i].SupersededAt = now
			s.scores[i].SupersededBy = newID
		}
	}
	record := model.ScoreRecord{
		ID:           newID,
		RunNo:        audit.RunNo,
		Value:        audit.Score,
		Verdict:      audit.Verdict,
		RuleVersions: clone(audit.RuleVersions),
		Reason:       reason,
		ComputedAt:   now,
		Active:       true,
	}
	s.scores = append(s.scores, record)
	return record
}

func (s *Store) Scores(runNo int) []model.ScoreRecord {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var scores []model.ScoreRecord
	for _, score := range s.scores {
		if runNo == 0 || score.RunNo == runNo {
			scores = append(scores, clone(score))
		}
	}
	sort.SliceStable(scores, func(i, j int) bool {
		if scores[i].RunNo != scores[j].RunNo {
			return scores[i].RunNo < scores[j].RunNo
		}
		return scores[i].ID < scores[j].ID
	})
	if scores == nil {
		scores = []model.ScoreRecord{}
	}
	return scores
}

func (s *Store) ActiveScore(runNo int) (model.ScoreRecord, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, score := range s.scores {
		if score.RunNo == runNo && score.Active {
			return clone(score), true
		}
	}
	return model.ScoreRecord{}, false
}

func (s *Store) AddObjection(runNo int, stepID, receiptID, author, reason string) (model.Objection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if author == "" {
		return model.Objection{}, errors.New("author is required")
	}
	if reason == "" {
		return model.Objection{}, errors.New("reason is required")
	}
	run, ok := s.runs[runNo]
	if !ok {
		return model.Objection{}, fmt.Errorf("run %d not found", runNo)
	}
	if stepID == "" || receiptID == "" {
		return model.Objection{}, errors.New("stepId and receiptId are required")
	}
	validStep := false
	if _, ok := run.StepByID(stepID); ok {
		validStep = true
	}
	if plan, ok := s.plans[run.PlanID]; ok {
		if _, found := plan.StepByID(stepID); found {
			validStep = true
		}
	}
	if !validStep {
		return model.Objection{}, fmt.Errorf("step %q not found in run %d or its plan", stepID, runNo)
	}
	if auditResult, audited := s.audits[runNo]; audited {
		found := false
		for _, receipt := range auditResult.Receipts {
			if receipt.ID == receiptID {
				found = true
				break
			}
		}
		if !found {
			return model.Objection{}, fmt.Errorf("receipt %q not found in run %d audit", receiptID, runNo)
		}
	}
	sequence := 0
	for _, objection := range s.objections {
		if objection.RunNo == runNo {
			sequence++
		}
	}
	objection := model.Objection{
		ID:        fmt.Sprintf("OBJ-%d-%d", runNo, sequence+1),
		RunNo:     runNo,
		StepID:    stepID,
		ReceiptID: receiptID,
		Author:    author,
		Reason:    reason,
		Status:    model.ObjectionOpen,
		CreatedAt: time.Now().UTC(),
	}
	s.objections = append(s.objections, objection)
	if err := s.saveList("objections.json", s.objections); err != nil {
		return model.Objection{}, err
	}
	return clone(objection), nil
}

func (s *Store) ResolveObjection(id string, status model.ObjectiveStatus, operator, note string) (model.Objection, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if status != model.ObjectionUpheld && status != model.ObjectionRejected {
		return model.Objection{}, errors.New("status must be upheld or rejected")
	}
	if operator == "" {
		return model.Objection{}, errors.New("operator is required")
	}
	for i := range s.objections {
		if s.objections[i].ID != id {
			continue
		}
		s.objections[i].Status = status
		s.objections[i].Resolutions = append(s.objections[i].Resolutions, model.Resolution{
			At:       time.Now().UTC(),
			Operator: operator,
			Status:   status,
			Note:     note,
		})
		if err := s.saveList("objections.json", s.objections); err != nil {
			return model.Objection{}, err
		}
		return clone(s.objections[i]), nil
	}
	return model.Objection{}, fmt.Errorf("objection %q not found", id)
}

func (s *Store) Objections(runNo int, stepID string) []model.Objection {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var objections []model.Objection
	for _, objection := range s.objections {
		if runNo != 0 && objection.RunNo != runNo {
			continue
		}
		if stepID != "" && objection.StepID != stepID {
			continue
		}
		objections = append(objections, clone(objection))
	}
	if objections == nil {
		objections = []model.Objection{}
	}
	return objections
}

func (s *Store) UpdateRule(id string, patch model.RulePatch) (model.Rule, model.Rule, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	old, ok := s.rules[id]
	if !ok {
		return model.Rule{}, model.Rule{}, fmt.Errorf("rule %q not found", id)
	}
	now := time.Now().UTC()
	operator := patch.Operator
	if operator == "" {
		operator = "human"
	}
	oldSnapshot := ruleVersion(old, old.UpdatedAt, old.UpdatedBy, patch.Reason)
	updated := clone(old)
	updated.History = append(updated.History, oldSnapshot)
	updated.Version = old.Version + 1
	updated.UpdatedAt = now
	updated.UpdatedBy = operator
	if patch.Description != nil {
		updated.Description = *patch.Description
	}
	if patch.Tools != nil {
		updated.Tools = append([]string(nil), (*patch.Tools)...)
	}
	if patch.Capabilities != nil {
		updated.Capabilities = append([]string(nil), (*patch.Capabilities)...)
	}
	if patch.StepIDs != nil {
		updated.StepIDs = append([]string(nil), (*patch.StepIDs)...)
	}
	if patch.ParamPolicy != nil {
		updated.ParamPolicy = *patch.ParamPolicy
	}
	if patch.ToolPolicy != nil {
		updated.ToolPolicy = *patch.ToolPolicy
	}
	if patch.Advisory != nil {
		updated.Advisory = *patch.Advisory
	}
	if err := validateRule(updated); err != nil {
		return model.Rule{}, model.Rule{}, err
	}
	s.rules[id] = clone(updated)
	if err := s.saveList("rules.json", s.ruleSliceLocked()); err != nil {
		return model.Rule{}, model.Rule{}, err
	}
	return clone(old), clone(updated), nil
}

func ruleVersion(rule model.Rule, at time.Time, operator, reason string) model.RuleVersion {
	return model.RuleVersion{
		Version:      rule.Version,
		Description:  rule.Description,
		Tools:        append([]string(nil), rule.Tools...),
		Capabilities: append([]string(nil), rule.Capabilities...),
		StepIDs:      append([]string(nil), rule.StepIDs...),
		ParamPolicy:  rule.ParamPolicy,
		ToolPolicy:   rule.ToolPolicy,
		Advisory:     rule.Advisory,
		UpdatedAt:    at,
		UpdatedBy:    operator,
		Reason:       reason,
	}
}

func validateRule(rule model.Rule) error {
	switch rule.ParamPolicy {
	case model.ParamStrict, model.ParamAllowExtra, model.ParamIgnore:
	default:
		return fmt.Errorf("invalid paramPolicy %q", rule.ParamPolicy)
	}
	switch rule.ToolPolicy {
	case model.ToolStrict, model.ToolAllow:
	default:
		return fmt.Errorf("invalid toolPolicy %q", rule.ToolPolicy)
	}
	return nil
}
