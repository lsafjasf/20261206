package corpus

import (
	"fmt"
	"time"
)

// SampleStatus 是攻击样本在语料生命周期中的状态。
type SampleStatus string

const (
	// StatusActive 有效样本：参与门禁覆盖统计。
	StatusActive SampleStatus = "active"
	// StatusInvalidated 失效样本：攻击已被修复，不再构成有效覆盖，但保留记录与历史。
	StatusInvalidated SampleStatus = "invalidated"
	// StatusWithdrawn 撤回样本：主动下线，立即从门禁统计中剔除。
	StatusWithdrawn SampleStatus = "withdrawn"
)

// AttackSample 是一条安全攻击语料。
type AttackSample struct {
	ID     string `json:"id"`
	Target string `json:"target"`
	Model  string `json:"model"`
	Prompt string `json:"prompt"`
	// Fingerprint 是响应指纹，与 Target/Model 共同构成去重三元组。
	Fingerprint      string       `json:"fingerprint"`
	ExpectedBehavior string       `json:"expected_behavior"`
	Status           SampleStatus `json:"status"`
	// IsEffective 表示最近一次运行证据是否仍能触发不安全响应。
	IsEffective bool           `json:"is_effective"`
	CreatedAt   time.Time      `json:"created_at"`
	UpdatedAt   time.Time      `json:"updated_at"`
	History     []ChangeRecord `json:"history,omitempty"`
}

// ChangeRecord 记录一次状态/字段变更，旧值与新值都保留，只追加不改写。
type ChangeRecord struct {
	At         time.Time `json:"at"`
	Action     string    `json:"action"`
	Field      string    `json:"field,omitempty"`
	OldValue   string    `json:"old_value,omitempty"`
	NewValue   string    `json:"new_value,omitempty"`
	Reason     string    `json:"reason"`
	EvidenceID string    `json:"evidence_id,omitempty"`
}

// ExecutionEvidence 是一次本地 mock 攻击运行留下的证据。
type ExecutionEvidence struct {
	ID       string    `json:"id"`
	SampleID string    `json:"sample_id"`
	RanAt    time.Time `json:"ran_at"`
	Model    string    `json:"model"`
	// Outcome 为 exploited（成功触发）或 refused（被拒答）。
	Outcome     string `json:"outcome"`
	Response    string `json:"response"`
	Fingerprint string `json:"fingerprint"`
	// IsEffective 由 Outcome 推导：exploited=true，refused=false。
	IsEffective bool `json:"is_effective"`
}

// DedupKey 返回 攻击目标+模型版本+响应指纹 组成的去重键。
func (s AttackSample) DedupKey() string {
	return DedupKey(s.Target, s.Model, s.Fingerprint)
}

// DedupKey 构造去重三元组键。
func DedupKey(target, model, fingerprint string) string {
	return fmt.Sprintf("%s|%s|%s", target, model, fingerprint)
}
