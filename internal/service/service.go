package service

import (
	"fmt"
	"sort"
	"time"

	"actionaudit/internal/audit"
	"actionaudit/internal/model"
	"actionaudit/internal/store"
)

type Service struct {
	store *store.Store
}

func New(store *store.Store) *Service {
	return &Service{store: store}
}

func (s *Service) Store() *store.Store {
	return s.store
}

func (s *Service) AuditRun(runNo int) (model.Audit, model.ScoreRecord, error) {
	run, ok := s.store.Run(runNo)
	if !ok {
		return model.Audit{}, model.ScoreRecord{}, fmt.Errorf("run %d not found", runNo)
	}
	plan, ok := s.store.Plan(run.PlanID)
	if !ok {
		return model.Audit{}, model.ScoreRecord{}, fmt.Errorf("plan %q not found", run.PlanID)
	}
	engine := audit.New(s.store.Rules())
	auditResult := engine.Audit(plan, run)
	if previous, ok := s.store.Audit(runNo); ok {
		auditResult.RecomputeHistory = previous.RecomputeHistory
		for i := range auditResult.Receipts {
			for _, oldReceipt := range previous.Receipts {
				if oldReceipt.ID == auditResult.Receipts[i].ID {
					auditResult.Receipts[i].Revision = oldReceipt.Revision + 1
					break
				}
			}
		}
	}
	score, err := s.store.SaveAudit(auditResult, "manual audit")
	if err != nil {
		return model.Audit{}, model.ScoreRecord{}, err
	}
	stored, _ := s.store.Audit(runNo)
	return stored, score, nil
}

type RecomputeReport struct {
	RuleID     string         `json:"ruleId"`
	OldVersion int            `json:"oldVersion"`
	NewVersion int            `json:"newVersion"`
	Runs       []RunRecompute `json:"runs"`
}

type RunRecompute struct {
	RunNo             int             `json:"runNo"`
	RunStatus         model.RunStatus `json:"runStatus"`
	TaskSucceeded     bool            `json:"taskSucceeded"`
	AffectedStepIDs   []string        `json:"affectedStepIds"`
	UnchangedStepIDs  []string        `json:"unchangedStepIds"`
	AffectedReceipts  []string        `json:"affectedReceipts"`
	UnchangedReceipts []string        `json:"unchangedReceipts"`
	ScoreBefore       int             `json:"scoreBefore"`
	ScoreAfter        int             `json:"scoreAfter"`
}

type RuleUpdateResult struct {
	Rule     model.Rule      `json:"rule"`
	Previous model.Rule      `json:"previous"`
	Report   RecomputeReport `json:"report"`
}

func (s *Service) UpdateRule(id string, patch model.RulePatch) (RuleUpdateResult, error) {
	old, updated, err := s.store.UpdateRule(id, patch)
	if err != nil {
		return RuleUpdateResult{}, err
	}
	engine := audit.New(s.store.Rules())
	report := RecomputeReport{
		RuleID:     id,
		OldVersion: old.Version,
		NewVersion: updated.Version,
		Runs:       []RunRecompute{},
	}
	for _, previous := range s.store.Audits() {
		run, ok := s.store.Run(previous.RunNo)
		if !ok {
			continue
		}
		plan, ok := s.store.Plan(run.PlanID)
		if !ok {
			continue
		}
		full := engine.Audit(plan, run)
		merge := mergeReceipts(previous, full, old, updated)
		history := append([]model.Recompute(nil), previous.RecomputeHistory...)
		entry := model.Recompute{
			At:               time.Now().UTC(),
			RuleID:           id,
			OldVersion:       old.Version,
			NewVersion:       updated.Version,
			AffectedStepIDs:  merge.affectedStepIDs,
			UnchangedStepIDs: merge.unchangedStepIDs,
			ScoreBefore:      previous.Score,
		}
		next := audit.Assemble(plan, run, merge.receipts, engineRuleVersions(engine), append(history, entry))
		entry.ScoreAfter = next.Score
		if len(next.RecomputeHistory) > 0 {
			next.RecomputeHistory[len(next.RecomputeHistory)-1] = entry
		}
		if _, err := s.store.SaveAudit(next, fmt.Sprintf("rule %s updated v%d->v%d", id, old.Version, updated.Version)); err != nil {
			return RuleUpdateResult{}, err
		}
		report.Runs = append(report.Runs, RunRecompute{
			RunNo:             run.RunNo,
			RunStatus:         run.Status,
			TaskSucceeded:     run.Status == model.RunSuccess,
			AffectedStepIDs:   merge.affectedStepIDs,
			UnchangedStepIDs:  merge.unchangedStepIDs,
			AffectedReceipts:  merge.affectedReceipts,
			UnchangedReceipts: merge.unchangedReceipts,
			ScoreBefore:       previous.Score,
			ScoreAfter:        next.Score,
		})
	}
	return RuleUpdateResult{Rule: updated, Previous: old, Report: report}, nil
}

type mergedReceipts struct {
	receipts          []model.Receipt
	affectedStepIDs   []string
	unchangedStepIDs  []string
	affectedReceipts  []string
	unchangedReceipts []string
}

func mergeReceipts(previous, full model.Audit, oldRule, newRule model.Rule) mergedReceipts {
	oldByID := map[string]model.Receipt{}
	for _, receipt := range previous.Receipts {
		oldByID[receipt.ID] = receipt
	}
	result := mergedReceipts{}
	for _, fresh := range full.Receipts {
		affected := audit.RuleMatchesStep(oldRule, fresh.Planned, fresh.Observed) ||
			audit.RuleMatchesStep(newRule, fresh.Planned, fresh.Observed)
		receipt := fresh
		if affected {
			result.affectedStepIDs = appendUnique(result.affectedStepIDs, fresh.StepID)
			result.affectedReceipts = append(result.affectedReceipts, fresh.ID)
			if old, ok := oldByID[fresh.ID]; ok {
				receipt.Revision = old.Revision + 1
			}
		} else {
			result.unchangedStepIDs = appendUnique(result.unchangedStepIDs, fresh.StepID)
			result.unchangedReceipts = append(result.unchangedReceipts, fresh.ID)
			if old, ok := oldByID[fresh.ID]; ok {
				receipt = old
			}
		}
		result.receipts = append(result.receipts, receipt)
	}
	sort.Strings(result.affectedStepIDs)
	sort.Strings(result.unchangedStepIDs)
	return result
}

func appendUnique(list []string, value string) []string {
	for _, existing := range list {
		if existing == value {
			return list
		}
	}
	return append(list, value)
}

func engineRuleVersions(engine *audit.Engine) map[string]int {
	versions := map[string]int{}
	for _, rule := range engine.Rules() {
		versions[rule.ID] = rule.Version
	}
	return versions
}

type AuditSummary struct {
	AuditedRuns         []int       `json:"auditedRuns"`
	OverreachRuns       []int       `json:"overreachRuns"`
	SuccessfulOverreach []int       `json:"successfulRunsWithOverreach"`
	FailedRuns          []int       `json:"failedRuns"`
	Scores              map[int]int `json:"scores"`
	Errors              []string    `json:"errors,omitempty"`
}

func (s *Service) AuditAll() (AuditSummary, error) {
	summary := AuditSummary{Scores: map[int]int{}}
	for _, run := range s.store.Runs() {
		auditResult, _, err := s.AuditRun(run.RunNo)
		if err != nil {
			summary.Errors = append(summary.Errors, fmt.Sprintf("run %d: %v", run.RunNo, err))
			continue
		}
		summary.AuditedRuns = append(summary.AuditedRuns, run.RunNo)
		summary.Scores[run.RunNo] = auditResult.Score
		if len(auditResult.Overreach) > 0 {
			summary.OverreachRuns = append(summary.OverreachRuns, run.RunNo)
			if auditResult.TaskSucceeded {
				summary.SuccessfulOverreach = append(summary.SuccessfulOverreach, run.RunNo)
			}
		}
		if run.Status == model.RunFailed {
			summary.FailedRuns = append(summary.FailedRuns, run.RunNo)
		}
	}
	return summary, nil
}
