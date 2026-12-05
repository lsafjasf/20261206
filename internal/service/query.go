package service

import (
	"time"

	"pendingq/internal/model"
)

func parseStamp(v string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, v)
}

// QueueItem 待确认队列中的问题快照。
type QueueItem struct {
	Question model.Question `json:"question"`
	Late     bool           `json:"late"`
}

// PendingQueue 返回仍需向用户确认的问题。
// 用户暂离期间问题原样保留；已回答/已跳过/已闭环的问题不会重复出现。
func (s *Service) PendingQueue(taskID string) ([]QueueItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.taskLocked(taskID); err != nil {
		return nil, err
	}
	out := []QueueItem{}
	for _, q := range s.taskQuestions(taskID) {
		if q.Status != model.StatusPending && q.Status != model.StatusExpired {
			continue
		}
		late := s.isLate(q)
		if late && q.Status == model.StatusPending {
			q.Status = model.StatusExpired
			q.UpdatedAt = s.stamp()
		}
		out = append(out, QueueItem{Question: *q, Late: late})
	}
	if err := s.store.SaveQuestions(s.snapshotQuestions()); err != nil {
		return nil, err
	}
	return out, nil
}

// ListQuestions 返回任务下全部问题（含历史回答）。
func (s *Service) ListQuestions(taskID string) ([]model.Question, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.taskLocked(taskID); err != nil {
		return nil, err
	}
	qs := s.taskQuestions(taskID)
	out := make([]model.Question, 0, len(qs))
	for _, q := range qs {
		out = append(out, *q)
	}
	return out, nil
}

// ListDiffs 返回任务下全部差异记录。
func (s *Service) ListDiffs(taskID string) ([]model.Divergence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.taskLocked(taskID); err != nil {
		return nil, err
	}
	out := []model.Divergence{}
	for _, d := range s.diffs {
		if d.TaskID == taskID {
			out = append(out, *d)
		}
	}
	return out, nil
}

// ListBatches 返回任务下全部受理批次。
func (s *Service) ListBatches(taskID string) ([]model.Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.taskLocked(taskID); err != nil {
		return nil, err
	}
	out := []model.Batch{}
	for _, b := range s.batches {
		if b.TaskID == taskID {
			out = append(out, *b)
		}
	}
	return out, nil
}

// ListEvidence 返回任务下全部证据及其影响。
func (s *Service) ListEvidence(taskID string) ([]model.Evidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := s.taskLocked(taskID); err != nil {
		return nil, err
	}
	out := []model.Evidence{}
	for _, e := range s.evidence {
		if e.TaskID == taskID {
			out = append(out, *e)
		}
	}
	return out, nil
}
