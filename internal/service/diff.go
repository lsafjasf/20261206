package service

import (
	"slices"

	"pendingq/internal/model"
)

func (s *Service) isLate(q *model.Question) bool {
	deadline, err := parseStamp(q.Deadline)
	if err != nil {
		return false
	}
	return s.now().After(deadline)
}

func (s *Service) applySkip(q *model.Question, seg Segment, rcpt *model.Receipt) {
	q.Status = model.StatusSkipped
	q.SkipReason = seg.Reason
	rcpt.Outcome = OutcomeAccepted
	rcpt.Status = string(model.StatusSkipped)
}

func (s *Service) applyAnswer(q *model.Question, seg Segment, rcpt *model.Receipt, competing, vague bool, now string) {
	entry := model.DiffEntry{
		QuestionKey: q.Key,
		Value:       seg.Value,
		Caller:      seg.Caller,
		SegmentID:   seg.SegmentID,
		ReceiptID:   rcpt.ID,
		At:          now,
	}
	switch {
	case competing:
		entry.Kind = DiffConflict
		diff := s.mergeDiff(q, DiffConflict, entry)
		rcpt.Outcome = OutcomeCompeting
		rcpt.Status = string(model.StatusPending)
		rcpt.DiffID = diff.ID
		// 冲突未消解前问题保持待答，任何一方说法都不能直接覆盖已回答内容。
		if q.Status == model.StatusPending || q.Status == model.StatusExpired {
			q.Status = model.StatusPending
		}
	case vague:
		entry.Kind = DiffVague
		diff := s.mergeDiff(q, DiffVague, entry)
		// 含糊回答被受理并留存，但不足以闭环问题；冲突才记为 competing。
		rcpt.Outcome = OutcomeAccepted
		rcpt.Status = string(model.StatusPending)
		rcpt.DiffID = diff.ID
		q.Status = model.StatusPending
	default:
		ans := model.Answer{
			Value:     seg.Value,
			Caller:    seg.Caller,
			SegmentID: seg.SegmentID,
			ReceiptID: rcpt.ID,
			At:        now,
			Version:   rcpt.Version,
			Late:      rcpt.Late,
		}
		if q.Answer != nil {
			q.History = append(q.History, *q.Answer)
		}
		q.Answer = &ans
		q.SkipReason = ""
		q.Status = model.StatusAnswered
		rcpt.Outcome = OutcomeAccepted
		rcpt.Status = string(model.StatusAnswered)
		s.markDiffsResolvedByAnswer(q, ans)
	}
}

// mergeDiff 找到该问题上同类且仍在澄清中的差异并追加说法，否则新建一份差异。
func (s *Service) mergeDiff(q *model.Question, kind string, entry model.DiffEntry) *model.Divergence {
	for _, d := range s.diffs {
		if d.TaskID == q.TaskID && d.Kind == kind && d.Status == DiffClarifying &&
			slices.Contains(d.QuestionKeys, q.Key) {
			s.absorbEntry(d, entry)
			d.UpdatedAt = s.stamp()
			return d
		}
	}
	d := &model.Divergence{
		ID:           s.id("diff"),
		TaskID:       q.TaskID,
		Kind:         kind,
		Status:       DiffClarifying,
		QuestionKeys: []string{q.Key},
		Fields:       []string{"answer.value"},
		Values:       []string{},
		SegmentIDs:   []string{},
		Callers:      []string{},
		ReceiptIDs:   []string{},
		Entries:      []model.DiffEntry{},
		CreatedAt:    s.stamp(),
		UpdatedAt:    s.stamp(),
	}
	s.absorbEntry(d, entry)
	s.diffs[d.ID] = d
	return d
}

func (s *Service) absorbEntry(d *model.Divergence, entry model.DiffEntry) {
	d.Entries = append(d.Entries, entry)
	if !slices.Contains(d.Values, entry.Value) {
		d.Values = append(d.Values, entry.Value)
	}
	if !slices.Contains(d.SegmentIDs, entry.SegmentID) {
		d.SegmentIDs = append(d.SegmentIDs, entry.SegmentID)
	}
	if !slices.Contains(d.Callers, entry.Caller) {
		d.Callers = append(d.Callers, entry.Caller)
	}
	if !slices.Contains(d.ReceiptIDs, entry.ReceiptID) {
		d.ReceiptIDs = append(d.ReceiptIDs, entry.ReceiptID)
	}
	slices.Sort(d.Values)
	slices.Sort(d.SegmentIDs)
	slices.Sort(d.Callers)
	slices.Sort(d.ReceiptIDs)
}

// markDiffsResolvedByAnswer 明确回答到达后，关联的澄清中差异自动闭环。
func (s *Service) markDiffsResolvedByAnswer(q *model.Question, ans model.Answer) {
	for _, d := range s.diffs {
		if d.TaskID == q.TaskID && d.Status == DiffClarifying && slices.Contains(d.QuestionKeys, q.Key) {
			d.Status = DiffResolved
			d.Resolution = ans.Value
			d.ResolvedBy = ans.Caller
			d.ResolutionReceiptID = ans.ReceiptID
			d.ResolvedAt = ans.At
			d.UpdatedAt = ans.At
		}
	}
}

// ResolveDiffInput 人工消解含糊/冲突差异。
type ResolveDiffInput struct {
	TaskID string `json:"task_id"`
	DiffID string `json:"diff_id"`
	Value  string `json:"value"`
	Caller string `json:"caller"`
}

// ResolveDiff 人工给出最终值；差异的范围、原始说法、调用方与回执全部保留。
func (s *Service) ResolveDiff(in ResolveDiffInput) (*model.Receipt, *model.Question, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	task, err := s.taskLocked(in.TaskID)
	if err != nil {
		return nil, nil, err
	}
	var diff *model.Divergence
	for _, d := range s.diffs {
		if d.ID == in.DiffID && d.TaskID == in.TaskID {
			diff = d
			break
		}
	}
	if diff == nil {
		return nil, nil, ErrNotFound
	}
	if in.Value == "" || in.Caller == "" {
		return nil, nil, ErrInvalidInput
	}
	now := s.stamp()
	rcpt := model.Receipt{
		ID:          s.id("rcpt"),
		TaskID:      in.TaskID,
		QuestionKey: diff.QuestionKeys[0],
		Caller:      in.Caller,
		Action:      "resolve_diff",
		Value:       in.Value,
		Outcome:     OutcomeAccepted,
		DiffID:      diff.ID,
		At:          now,
		Version:     task.Version,
	}
	q := s.findQuestion(in.TaskID, diff.QuestionKeys[0])
	if q != nil {
		rcpt.QuestionID = q.ID
		rcpt.Late = s.isLate(q)
		ans := model.Answer{
			Value:     in.Value,
			Caller:    in.Caller,
			SegmentID: "diff-resolution:" + diff.ID,
			ReceiptID: rcpt.ID,
			At:        now,
			Version:   task.Version,
			Late:      rcpt.Late,
		}
		if q.Answer != nil {
			q.History = append(q.History, *q.Answer)
		}
		q.Answer = &ans
		q.Status = model.StatusAnswered
		q.SkipReason = ""
		q.UpdatedAt = now
		rcpt.Status = string(model.StatusAnswered)
	}
	diff.Status = DiffResolved
	diff.Resolution = in.Value
	diff.ResolvedBy = in.Caller
	diff.ResolutionReceiptID = rcpt.ID
	diff.ResolvedAt = now
	diff.UpdatedAt = now
	if err := s.store.AppendReceipt(rcpt); err != nil {
		return nil, nil, err
	}
	task.UpdatedAt = now
	if err := s.flush(); err != nil {
		return nil, nil, err
	}
	return &rcpt, q, nil
}
