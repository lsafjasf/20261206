// Package service 编排 mock 采样、覆盖矩阵分析、快照对照与按权限投递。
package service

import (
	"errors"
	"fmt"
	"time"

	"covergrid/internal/coverage"
	"covergrid/internal/delivery"
	"covergrid/internal/domain"
	"covergrid/internal/mock"
	"covergrid/internal/store"
)

// Service 是覆盖矩阵服务的应用层入口。
type Service struct {
	store     *store.Store
	mock      *mock.Source
	deliverer *delivery.Deliverer
}

// New 组装服务；baseTime 让 mock 数据在测试中完全可复现。
func New(st *store.Store, deliverer *delivery.Deliverer, baseTime time.Time) *Service {
	return &Service{
		store:     st,
		mock:      mock.New(baseTime),
		deliverer: deliverer,
	}
}

// IngestRun 生成下一轮分层候选样本、构建覆盖快照与来源报告并持久化。
func (s *Service) IngestRun() (*domain.CoverageSnapshot, domain.Run, error) {
	number := s.store.NextRunNumber()
	run := s.mock.Generate(number)
	snap := coverage.NewAnalyzer(s.store.SnapshotsInOrder()).Build(run)
	sources := coverage.BuildSourceReport(run)
	if err := s.store.SaveRun(run, snap, sources); err != nil {
		return nil, domain.Run{}, err
	}
	return snap, run, nil
}

// GetSnapshot 读取指定运行的覆盖快照。
func (s *Service) GetSnapshot(runID string) (*domain.CoverageSnapshot, error) {
	return s.store.GetSnapshot(runID)
}

// GetRun 读取指定运行及其候选样本（含两类状态字段）。
func (s *Service) GetRun(runID string) (domain.Run, error) {
	return s.store.GetRun(runID)
}

// GetSourceReport 读取来源报告。
func (s *Service) GetSourceReport(runID string) (*domain.SourceReport, error) {
	return s.store.GetSourceReport(runID)
}

// ListRuns 返回全部运行编号。
func (s *Service) ListRuns() []string {
	return s.store.ListRuns()
}

// Compare 对照两次运行的快照；旧版本结果直接拒绝比较。
func (s *Service) Compare(baseRunID, targetRunID string) (*domain.ComparisonReport, error) {
	base, err := s.store.GetSnapshot(baseRunID)
	if err != nil {
		return nil, err
	}
	target, err := s.store.GetSnapshot(targetRunID)
	if err != nil {
		return nil, err
	}
	return coverage.Compare(base, target)
}

// BuildPlan 为指定运行生成并持久化下一轮采样计划。
func (s *Service) BuildPlan(runID string) (*domain.SamplingPlan, error) {
	snap, err := s.store.GetSnapshot(runID)
	if err != nil {
		return nil, err
	}
	nextRunID, err := s.nextRunID(runID)
	if err != nil {
		return nil, err
	}
	plan := coverage.BuildPlan(snap, nextRunID)
	if err := s.store.SavePlan(plan); err != nil {
		return nil, err
	}
	return plan, nil
}

// GetPlan 读取已生成的采样计划。
func (s *Service) GetPlan(runID string) (*domain.SamplingPlan, error) {
	return s.store.GetPlan(runID)
}

// Deliveries 返回全部投递审计记录。
func (s *Service) Deliveries() []domain.DeliveryRecord {
	return s.store.Deliveries()
}

func (s *Service) nextRunID(runID string) (string, error) {
	var number int
	if _, err := fmt.Sscanf(runID, "run-%04d", &number); err != nil {
		return "", fmt.Errorf("service: parse run id %q: %w", runID, err)
	}
	return fmt.Sprintf("run-%04d", number+1), nil
}

// ErrUnknownArtifact 表示请求投递的产物类型未知。
var ErrUnknownArtifact = errors.New("service: unknown artifact kind")
