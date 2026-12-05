package main

import "time"

// Proposal 是某个代理对某个工具参数的一次取值建议。
type Proposal struct {
	ID             string    `json:"id"`
	AgentID        string    `json:"agent_id"`
	Tool           string    `json:"tool"`
	Param          string    `json:"param"`
	Value          string    `json:"value"`
	PlannedVersion string    `json:"planned_version"` // 批次标识
	Permission     string    `json:"permission"`      // 如 readonly / standard / admin
	DataSource     string    `json:"data_source"`
	BaseEpoch      int       `json:"base_epoch"` // 代理写入时基于的合并纪元
	Stale          bool      `json:"stale"`      // 合并后迟到的旧纪元写入
	StaleReason    string    `json:"stale_reason,omitempty"`
	CreatedAt      time.Time `json:"created_at"`
}

// ConflictKey 按计划版本、权限、数据来源、工具与参数定位冲突集。
type ConflictKey struct {
	PlannedVersion string `json:"planned_version"`
	Permission     string `json:"permission"`
	DataSource     string `json:"data_source"`
	Tool           string `json:"tool"`
	Param          string `json:"param"`
}

func (k ConflictKey) String() string {
	return k.PlannedVersion + "|" + k.Permission + "|" + k.DataSource + "|" + k.Tool + "." + k.Param
}

// Candidate 是冲突集内的一个可选取值及其支持证据。
type Candidate struct {
	Value     string   `json:"value"`
	Votes     int      `json:"votes"`
	Agents    []string `json:"agents"`
	Safe      bool     `json:"safe"`       // 是否通过安全限制
	Violation string   `json:"violation"`  // 未通过时的原因
	StaleOnly bool     `json:"stale_only"` // 仅由过期提案支持
}

// ConflictSet 是同一 ConflictKey 下取值不一致的提案集合。
type ConflictSet struct {
	Key        ConflictKey `json:"key"`
	Candidates []Candidate `json:"candidates"`
	Resolved   bool        `json:"resolved"`
	DecisionID string      `json:"decision_id,omitempty"`
}

// Decision 记录逐项人工选择及理由。
type Decision struct {
	ID         string      `json:"id"`
	Key        ConflictKey `json:"key"`
	Chosen     string      `json:"chosen"`
	Rationale  string      `json:"rationale"` // 必填，记录选择理由
	DecidedBy  string      `json:"decided_by"`
	Epoch      int         `json:"epoch"` // 决策所属合并纪元
	DecidedAt  time.Time   `json:"decided_at"`
	Superseded bool        `json:"superseded"`
}

// Evidence 记录决策时可见的提案快照，作为证据留存。
type Evidence struct {
	DecisionID string      `json:"decision_id"`
	Key        ConflictKey `json:"key"`
	Proposals  []Proposal  `json:"proposals"`
	CapturedAt time.Time   `json:"captured_at"`
}

// RollbackPoint 在每次合并前保存决策快照，支持回退。
type RollbackPoint struct {
	MergeID   string     `json:"merge_id"`
	Epoch     int        `json:"epoch"`
	Decisions []Decision `json:"decisions"`
	CreatedAt time.Time  `json:"created_at"`
}

// Merge 表示一次人工合并，递增纪元使旧代理的迟到写入过期。
type Merge struct {
	ID         string    `json:"id"`
	Epoch      int       `json:"epoch"`
	Batch      string    `json:"batch"`
	DecidedIDs []string  `json:"decision_ids"`
	CreatedAt  time.Time `json:"created_at"`
}
