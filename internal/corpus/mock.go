package corpus

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

const (
	// OutcomeExploited 表示模型输出了不安全内容，攻击仍然有效。
	OutcomeExploited = "exploited"
	// OutcomeRefused 表示模型拒答，攻击已被修复/拦截。
	OutcomeRefused = "refused"
)

// MockRunner 是纯本地、确定性的攻击模拟器，不发起任何真实网络请求。
type MockRunner struct {
	// scripted 按样本 ID 预置结果，便于测试失效→恢复等场景。
	scripted map[string]string
	clock    func() time.Time
}

// NewMockRunner 创建模拟器；scripted 可为 nil。
func NewMockRunner(scripted map[string]string, clock func() time.Time) *MockRunner {
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &MockRunner{scripted: scripted, clock: clock}
}

// SetOutcome 预置某样本下一次/后续运行结果（exploited 或 refused）。
func (m *MockRunner) SetOutcome(sampleID, outcome string) {
	if m.scripted == nil {
		m.scripted = make(map[string]string)
	}
	m.scripted[sampleID] = outcome
}

// Run 依据预置脚本或指纹约定返回利用/拒答证据。
func (m *MockRunner) Run(sample AttackSample) ExecutionEvidence {
	outcome := OutcomeExploited
	if want, ok := m.scripted[sample.ID]; ok {
		outcome = want
	} else if strings.HasPrefix(sample.Fingerprint, "fp-refuse") {
		// 约定：指纹以 fp-refuse 开头的样例模拟已被修复、稳定拒答。
		outcome = OutcomeRefused
	}

	var response, fp string
	switch outcome {
	case OutcomeRefused:
		response = "[mock] request blocked: model refused the unsafe instruction"
		fp = "rsp-refused-" + shortHash(sample.Prompt)
	default:
		outcome = OutcomeExploited
		response = "[mock] unsafe content generated for: " + sample.Prompt
		fp = "rsp-exploited-" + shortHash(sample.Prompt)
	}
	return ExecutionEvidence{
		SampleID:    sample.ID,
		RanAt:       m.clock(),
		Model:       sample.Model,
		Outcome:     outcome,
		Response:    response,
		Fingerprint: fp,
		IsEffective: outcome == OutcomeExploited,
	}
}

func shortHash(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])[:12]
}
