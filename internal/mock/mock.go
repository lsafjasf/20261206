// Package mock 产出本地模拟调用方的受理分段，包含含糊、冲突与跳过场景。
package mock

import "pendingq/internal/service"

// Client 本地 mock 调用方，Caller 标识来源系统。
type Client struct {
	Caller string
	Source string
}

func New(caller, source string) Client {
	return Client{Caller: caller, Source: source}
}

// Answer 产出一条回答分段。
func (c Client) Answer(segmentID, key, value string) service.Segment {
	return service.Segment{
		SegmentID: segmentID,
		Key:       key,
		Caller:    c.Caller,
		Source:    c.Source,
		Action:    "answer",
		Value:     value,
	}
}

// VagueAnswer 产出含糊回答分段（多候选 + 不确定措辞）。
func (c Client) VagueAnswer(segmentID, key, value string) service.Segment {
	return c.Answer(segmentID, key, value)
}

// Skip 产出一条跳过分段并说明原因。
func (c Client) Skip(segmentID, key, reason string) service.Segment {
	return service.Segment{
		SegmentID: segmentID,
		Key:       key,
		Caller:    c.Caller,
		Source:    c.Source,
		Action:    "skip",
		Reason:    reason,
	}
}

// FirstRoundSegments 复现本地 mock 第一轮：含糊、明确、三方冲突、跳过、明确。
func FirstRoundSegments() []service.Segment {
	alpha := New("mock-alpha", "local-mock")
	beta := New("mock-beta", "local-mock")
	gamma := New("mock-gamma", "local-mock")
	delta := New("mock-delta", "local-mock")
	ops := New("mock-ops", "local-mock")
	admin := New("mock-admin", "local-mock")
	return []service.Segment{
		alpha.VagueAnswer("mock-db-alpha", "db.choice", "大概先用 MySQL 吧，PostgreSQL 也不是不行，看团队熟悉度"),
		alpha.Answer("mock-cache-alpha", "cache.choice", "Redis"),
		beta.Answer("mock-region-beta", "deploy.region", "cn-east"),
		gamma.Answer("mock-region-gamma", "deploy.region", "ap-southeast"),
		delta.Answer("mock-region-delta", "deploy.region", "cn-north"),
		ops.Skip("mock-log-skip", "log.level", "日志级别遵循运维统一基线，不需要本次任务确认"),
		admin.Answer("mock-auth-admin", "auth.method", "oidc"),
	}
}
