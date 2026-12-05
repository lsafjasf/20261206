package service

import (
	"io/fs"

	"covergrid/internal/delivery"
	"covergrid/internal/domain"
)

// DeliverArtifact 按当前角色权限把指定运行的某类产物投递为 JSON 文件。
// 权限不足或写入失败都会先落一条投递审计记录，再把错误返回给调用方。
func (s *Service) DeliverArtifact(role delivery.Role, runID string, kind domain.ArtifactKind) (domain.DeliveryRecord, error) {
	payload, err := s.payloadFor(runID, kind)
	if err != nil {
		return domain.DeliveryRecord{}, err
	}
	rec, err := s.deliverer.Deliver(role, runID, kind, payload)
	_ = s.store.AppendDelivery(rec)
	return rec, err
}

// ReadArtifact 读取已投递的 JSON 产物。
func (s *Service) ReadArtifact(name string) ([]byte, fs.FileInfo, error) {
	return s.deliverer.ReadArtifact(name)
}

// DeliveryDir 暴露投递目录，供入口层展示。
func (s *Service) DeliveryDir() string {
	return s.deliverer.Dir()
}

func (s *Service) payloadFor(runID string, kind domain.ArtifactKind) (any, error) {
	switch kind {
	case domain.ArtifactSnapshot:
		return s.store.GetSnapshot(runID)
	case domain.ArtifactSources:
		return s.store.GetSourceReport(runID)
	case domain.ArtifactPlan:
		plan, err := s.store.GetPlan(runID)
		if err != nil {
			// 计划尚未生成时即时构建，保证投递链路自洽。
			return s.BuildPlan(runID)
		}
		return plan, nil
	default:
		return nil, ErrUnknownArtifact
	}
}
