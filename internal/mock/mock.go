package mock

import (
	"errors"
	"time"

	"claim-timeline/internal/domain"
	"claim-timeline/internal/service"
)

func mustTime(value string) *time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		panic(err)
	}
	return &parsed
}

func Records() []domain.RecordInput {
	return []domain.RecordInput{
		{
			RecordID:    "mock-alpha-early",
			Source:      "Alpha Daily",
			SourceURL:   "https://example.test/alpha/early",
			Subject:     domain.Subject{ID: "subj-alpha-corp", DisplayName: "华新公司"},
			EventType:   "service_outage",
			Location:    "华东一区",
			EventTime:   mustTime("2026-12-01T01:00:00Z"),
			PublishedAt: mustTime("2026-12-01T03:00:00Z"),
			ClaimText:   "华新公司华东一区服务中断",
			Conclusion:  "中断开始于 09:00 本地时间，持续约二十分钟",
			RawText:     "Alpha Daily 原文：华新公司华东一区服务在 12 月 1 日 09:00 中断，约二十分钟后恢复。",
			Attributes:  map[string]string{"ingestScenario": "time-skew"},
		},
		{
			RecordID:    "mock-beta-later",
			Source:      "Beta Monitor",
			SourceURL:   "https://example.test/beta/later",
			Subject:     domain.Subject{ID: "subj-alpha-corp", DisplayName: "华新公司"},
			EventType:   "service_outage",
			Location:    "华东一区",
			EventTime:   mustTime("2026-12-01T02:00:00Z"),
			PublishedAt: mustTime("2026-12-01T02:30:00Z"),
			ClaimText:   "华新公司华东一区服务中断",
			Conclusion:  "监控显示事件实际开始于 10:00 本地时间",
			RawText:     "Beta Monitor 原文：探针在 12 月 1 日 10:00 才记录到华东一区故障，09:00 无异常。",
			Attributes:  map[string]string{"ingestScenario": "time-skew", "clockSkew": "monitoring clock lagged 60 minutes"},
		},
		{
			RecordID:    "mock-gamma-contradiction",
			Source:      "Gamma Wire",
			SourceURL:   "https://example.test/gamma/outage",
			Subject:     domain.Subject{ID: "subj-alpha-corp", DisplayName: "华新公司"},
			EventType:   "service_outage",
			Location:    "华东一区",
			EventTime:   mustTime("2026-12-01T01:00:00Z"),
			PublishedAt: mustTime("2026-12-01T04:00:00Z"),
			ClaimText:   "华新公司华东一区服务中断",
			Conclusion:  "供应商确认故障源于网络策略变更",
			RawText:     "Gamma Wire 原文：值班负责人称 09:00 的中断由网络策略变更触发，并非应用发布。",
			Attributes:  map[string]string{"ingestScenario": "conflicting-conclusion"},
		},
		{
			RecordID:    "mock-delta-same-name",
			Source:      "Delta Registry",
			SourceURL:   "https://example.test/delta/registry",
			Subject:     domain.Subject{ID: "subj-huaxin-trading", DisplayName: "华新公司"},
			EventType:   "registration_change",
			Location:    "华南二区",
			EventTime:   mustTime("2026-12-01T01:00:00Z"),
			PublishedAt: mustTime("2026-12-01T05:00:00Z"),
			ClaimText:   "华新公司华南二区登记信息变更",
			Conclusion:  "同名贸易主体完成注册地址变更",
			RawText:     "Delta Registry 原文：名称同为“华新公司”的贸易主体在华南二区完成地址变更，主体编号不同。",
			Attributes:  map[string]string{"ingestScenario": "same-name-subject"},
		},
	}
}

func Load(serviceAPI *service.Service, reason string) error {
	if serviceAPI == nil {
		return errors.New("service is required")
	}
	for _, record := range Records() {
		if _, _, err := serviceAPI.Ingest(record, reason); err != nil && !errors.Is(err, service.ErrDuplicateRecord) {
			return err
		}
	}
	return nil
}
