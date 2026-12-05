package service

import "covergrid/internal/coverage"

// QueryMatrix 在指定运行的快照上执行覆盖矩阵查询。
func (s *Service) QueryMatrix(runID string, f coverage.Filter) (*coverage.QueryResult, error) {
	snap, err := s.store.GetSnapshot(runID)
	if err != nil {
		return nil, err
	}
	return coverage.Query(snap, f), nil
}
