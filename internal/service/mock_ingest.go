package service

import (
	"time"

	"arbiter/internal/domain"
	"arbiter/internal/mock"
	"arbiter/internal/store"
)

// IngestMockContradiction 从本地 mock 摄入一组互相矛盾的引用说明。
// 两方说明都会保留：来源记录在 sources，处理状态记录在每次判断上。
func (s *Service) IngestMockContradiction(claimID, citationID, version string) (*domain.Item, *domain.Contradiction, error) {
	contradiction := mock.New().Fetch(claimID, citationID, version)
	var result *domain.Item
	err := s.store.Update(func(tx *store.Tx) error {
		now := time.Now().UTC()
		for _, position := range contradiction.Positions {
			in := SubmittedItemInput{
				Key:      contradiction.Key,
				Citation: contradiction.Citation,
				Verdict:  position.Verdict,
				Reason:   position.Reason,
				Sources:  position.Sources,
			}
			item, _ := applyJudgment(tx, in, position.AnnotatorID, now)
			// mock 自带的处理状态需要显式保留在该次判断上。
			judgment := &item.Judgments[len(item.Judgments)-1]
			judgment.ProcessingStatus = position.ProcessingStatus
			item.ProcessingStatus = aggregateStatus(item)
			item.UpdatedAt = now
			tx.PutItem(item)
			result = item
		}
		if result != nil {
			result = tx.Item(contradiction.Key)
		}
		return nil
	})
	if err != nil {
		return nil, nil, err
	}
	return clone(result), &contradiction, nil
}
