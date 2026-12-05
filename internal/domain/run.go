package domain

import "time"

// Run 保留一次分层采样运行的编号与全部候选样本。
// 候选样本同时保留业务状态 state 与处理状态 processingStatus。
type Run struct {
	RunID      string      `json:"runId"`
	StartedAt  time.Time   `json:"startedAt"`
	Candidates []Candidate `json:"candidates"`
}
