package service

import (
	"fmt"
	"slices"
	"strings"

	"pendingq/internal/model"
)

// Segment 受理入口的一个分段，可以是一次回答或一次跳过。
type Segment struct {
	SegmentID string `json:"segment_id"`
	Key       string `json:"question_key"`
	Caller    string `json:"caller"`
	Source    string `json:"source,omitempty"`
	Action    string `json:"action"`
	Value     string `json:"value,omitempty"`
	Reason    string `json:"reason,omitempty"`
}

// IntakeInput 一次受理批次。
type IntakeInput struct {
	TaskID   string    `json:"task_id"`
	BatchID  string    `json:"batch_id"`
	Version  int       `json:"version"`
	Segments []Segment `json:"segments"`
}

// IntakeResult 批次处理结果。
type IntakeResult struct {
	Batch    *model.Batch       `json:"batch"`
	Receipts []model.Receipt    `json:"receipts"`
	Diffs    []model.Divergence `json:"diffs"`
}

var vagueMarkers = []string{"大概", "可能", "也许", "好像", "不确定", "吧", "也行", "都行", "看情况", "似乎"}

// isVague 判断本地 mock 风格的含糊回答：含含糊措辞，或一句话中出现多个候选值。
func isVague(value string) ([]string, bool) {
	candidates := []string{}
	for _, token := range []string{"MySQL", "PostgreSQL", "Redis", "MongoDB", "Kafka", "TiDB"} {
		if strings.Contains(value, token) {
			candidates = append(candidates, token)
		}
	}
	marker := false
	for _, m := range vagueMarkers {
		if strings.Contains(value, m) {
			marker = true
			break
		}
	}
	if marker && len(candidates) >= 1 {
		return candidates, true
	}
	if len(candidates) >= 2 {
		return candidates, true
	}
	return nil, marker
}

type validated struct {
	seg    Segment
	q      *model.Question
	reason string
}

// Intake 分段受理：允许一次回答多个问题；逐段产出回执并完整留存。
func (s *Service) Intake(in IntakeInput) (*IntakeResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, err := s.taskLocked(in.TaskID)
	if err != nil {
		return nil, err
	}
	if in.Version != task.Version {
		return nil, fmt.Errorf("%w: got v%d, task is at v%d", ErrVersionStale, in.Version, task.Version)
	}
	if len(in.Segments) == 0 {
		return nil, fmt.Errorf("%w: at least one segment is required", ErrInvalidInput)
	}

	checked := make([]validated, 0, len(in.Segments))
	for _, seg := range in.Segments {
		v := validated{seg: seg}
		if seg.SegmentID == "" || seg.Key == "" || seg.Caller == "" {
			v.reason = "segment_id, question_key and caller are required"
			checked = append(checked, v)
			continue
		}
		if seg.Action != "answer" && seg.Action != "skip" {
			v.reason = "action must be answer or skip"
			checked = append(checked, v)
			continue
		}
		if seg.Action == "answer" && strings.TrimSpace(seg.Value) == "" {
			v.reason = "answer segment requires a value"
			checked = append(checked, v)
			continue
		}
		if seg.Action == "skip" && strings.TrimSpace(seg.Reason) == "" {
			v.reason = "skip segment requires a reason"
			checked = append(checked, v)
			continue
		}
		v.q = s.findQuestion(in.TaskID, seg.Key)
		if v.q == nil {
			v.reason = "unknown question_key " + seg.Key
		}
		checked = append(checked, v)
	}

	// 同批次中同一问题出现多个不同回答即构成冲突（含对已回答问题的不同说法）。
	valuesByKey := map[string]map[string]int{}
	for _, v := range checked {
		if v.reason != "" || v.seg.Action != "answer" {
			continue
		}
		if valuesByKey[v.seg.Key] == nil {
			valuesByKey[v.seg.Key] = map[string]int{}
		}
		valuesByKey[v.seg.Key][v.seg.Value]++
	}

	batchID := in.BatchID
	if batchID == "" {
		batchID = s.id("batch")
	}
	if _, exists := s.batches[batchID]; exists {
		return nil, fmt.Errorf("%w: batch %s already exists", ErrInvalidInput, batchID)
	}

	now := s.stamp()
	batch := &model.Batch{ID: batchID, TaskID: in.TaskID, DiffIDs: []string{}, ReceiptIDs: []string{}, At: now, Version: task.Version}
	receipts := make([]model.Receipt, 0, len(checked))

	// 先处理确定项（跳过、唯一值），再处理含差异项，保证已回答内容不会被同批次后续分段重复改写。
	order := make([]int, 0, len(checked))
	for i, v := range checked {
		if v.reason == "" && v.seg.Action == "answer" {
			competing := len(valuesByKey[v.seg.Key]) > 1
			_, vague := isVague(v.seg.Value)
			if !competing && !vague {
				order = append(order, i)
			}
		}
	}
	for i, v := range checked {
		if v.reason == "" && v.seg.Action == "skip" {
			order = append(order, i)
		}
	}
	for i, v := range checked {
		if v.reason == "" && v.seg.Action == "answer" {
			competing := len(valuesByKey[v.seg.Key]) > 1
			_, vague := isVague(v.seg.Value)
			if competing || vague {
				order = append(order, i)
			}
		}
	}
	for i, v := range checked {
		if v.reason != "" {
			order = append(order, i)
		}
	}

	for _, idx := range order {
		v := checked[idx]
		rcpt := model.Receipt{
			ID:          s.id("rcpt"),
			BatchID:     batchID,
			TaskID:      in.TaskID,
			Index:       idx,
			SegmentID:   v.seg.SegmentID,
			QuestionKey: v.seg.Key,
			Caller:      v.seg.Caller,
			Source:      v.seg.Source,
			Action:      v.seg.Action,
			Value:       v.seg.Value,
			Reason:      v.seg.Reason,
			At:          now,
			Version:     task.Version,
		}
		if v.q != nil {
			rcpt.QuestionID = v.q.ID
		}
		if v.reason != "" {
			rcpt.Outcome = OutcomeRejected
			rcpt.RejectReason = v.reason
			batch.Rejected++
			receipts = append(receipts, rcpt)
			batch.ReceiptIDs = append(batch.ReceiptIDs, rcpt.ID)
			if err := s.store.AppendReceipt(rcpt); err != nil {
				return nil, err
			}
			continue
		}
		late := s.isLate(v.q)
		rcpt.Late = late
		if late && v.q.Status == model.StatusPending {
			v.q.Status = model.StatusExpired
		}
		switch v.seg.Action {
		case "skip":
			s.applySkip(v.q, v.seg, &rcpt)
			batch.Accepted++
		case "answer":
			competing := len(valuesByKey[v.seg.Key]) > 1
			_, vague := isVague(v.seg.Value)
			s.applyAnswer(v.q, v.seg, &rcpt, competing, vague, now)
			if rcpt.Outcome == OutcomeCompeting {
				batch.Competing++
			} else {
				batch.Accepted++
			}
			if rcpt.DiffID != "" && !slices.Contains(batch.DiffIDs, rcpt.DiffID) {
				batch.DiffIDs = append(batch.DiffIDs, rcpt.DiffID)
			}
		}
		v.q.UpdatedAt = now
		receipts = append(receipts, rcpt)
		batch.ReceiptIDs = append(batch.ReceiptIDs, rcpt.ID)
		if err := s.store.AppendReceipt(rcpt); err != nil {
			return nil, err
		}
	}

	slices.SortFunc(receipts, func(a, b model.Receipt) int { return a.Index - b.Index })
	s.batches[batchID] = batch
	task.UpdatedAt = now
	if err := s.flush(); err != nil {
		return nil, err
	}
	diffs := []model.Divergence{}
	for _, id := range batch.DiffIDs {
		diffs = append(diffs, *s.diffs[id])
	}
	return &IntakeResult{Batch: batch, Receipts: receipts, Diffs: diffs}, nil
}
