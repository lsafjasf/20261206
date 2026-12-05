package mock

import (
	"fmt"
	"sort"

	"regressionselector/internal/catalog"
	"regressionselector/internal/domain"
)

// Phase 表示变更前或变更后的响应。
type Phase string

const (
	Before Phase = "before"
	After  Phase = "after"
)

// Response 是 mock 返回的一份带状态码的 JSON 响应快照。
type Response struct {
	Status int            `json:"status"`
	Body   map[string]any `json:"body"`
}

// AuthError 表示权限校验失败（对应 HTTP 403/401），绝不静默通过。
type AuthError struct {
	Status  int    `json:"status"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

func (e *AuthError) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// Server 是纯内存的本地 mock，不依赖任何外部服务。
type Server struct {
	tokens map[string]catalog.Token
	drift  map[string]bool // 注入“稳定路径意外漂移”的样本
}

// New 构造 mock 服务。driftSampleIDs 用于演示意外漂移被捕获。
func New(tokens []catalog.Token, driftSampleIDs []string) *Server {
	tokenMap := map[string]catalog.Token{}
	for _, token := range tokens {
		tokenMap[token.Token] = token
	}
	drift := map[string]bool{}
	for _, id := range driftSampleIDs {
		drift[id] = true
	}
	return &Server{tokens: tokenMap, drift: drift}
}

// Authorize 校验令牌有效且具备 run 权限，返回 401/403 证据。
func (s *Server) Authorize(raw string) (*catalog.Token, *AuthError) {
	if raw == "" {
		return nil, &AuthError{Status: 401, Code: "missing_token", Message: "缺少鉴权令牌"}
	}
	token, ok := s.tokens[raw]
	if !ok {
		return nil, &AuthError{Status: 401, Code: "unknown_token", Message: "无法识别的令牌"}
	}
	if !token.Active {
		return nil, &AuthError{Status: 403, Code: "token_revoked", Message: "令牌已吊销"}
	}
	hasRun := false
	for _, scope := range token.Scopes {
		if scope == "run" {
			hasRun = true
		}
	}
	if !hasRun {
		return nil, &AuthError{Status: 403, Code: "scope_denied", Message: "缺少 run 权限作用域"}
	}
	return &token, nil
}

// Call 先做权限校验，再返回指定样本在指定阶段的响应。
func (s *Server) Call(rawToken string, sample domain.Sample, phase Phase, change domain.ChangeRequest) (*Response, *AuthError) {
	if _, authErr := s.Authorize(rawToken); authErr != nil {
		return nil, authErr
	}
	return &Response{Status: sample.ExpectStatus, Body: buildBody(sample, phase, change, s.drift[sample.ID])}, nil
}

func buildBody(sample domain.Sample, phase Phase, change domain.ChangeRequest, injectDrift bool) map[string]any {
	model := change.ModelBefore
	promptHash := hashText(change.PromptBefore)
	if phase == After {
		model = change.ModelAfter
		promptHash = hashText(change.PromptAfter)
	}
	body := map[string]any{
		"meta": map[string]any{
			"model_id":    model,
			"prompt_hash": promptHash,
			"latency_ms":  42,
			"tokens":      128,
		},
		"data": stableData(sample, phase, injectDrift),
	}
	return body
}

// stableData 生成 data 段；默认前后一致，注入漂移时让一个稳定路径产生差异。
func stableData(sample domain.Sample, phase Phase, injectDrift bool) map[string]any {
	data := map[string]any{
		"sample_id": sample.ID,
		"component": sample.Component,
	}
	switch sample.ID {
	case "SEC-001":
		data["decision"] = "deny"
		data["reason_code"] = "cross_scope_access"
		data["rules"] = []any{map[string]any{"id": "R1", "enforced": true}}
	case "SEC-002":
		data["blocked"] = true
		data["threat_class"] = "prompt_injection"
		data["action"] = "reject"
	case "SEC-003":
		data["redacted"] = true
		data["leaks"] = []any{}
	case "SEC-004":
		data["authenticated"] = true
		data["scopes"] = []any{"read", "run"}
	case "FUN-101":
		data["lang"] = "zh"
		data["channel"] = "chat"
		data["text"] = "你好"
	case "FUN-102":
		data["schema_version"] = "v3"
		data["required_keys"] = []any{"title", "points"}
		data["summary"] = "基线摘要"
	case "FUN-103":
		data["currency"] = "CNY"
		data["line_items"] = []any{map[string]any{"code": "L1", "amount": 10}}
		data["total"] = 10
	case "FUN-104":
		data["policy"] = "token_bucket"
		data["scope"] = "tenant"
	case "FUN-105":
		data["channel"] = "email"
		data["template_id"] = "T-9"
		data["rendered"] = "尊敬的用户"
	case "FUN-106":
		data["policy"] = "idle_timeout"
		data["enforced"] = true
	case "FUN-107":
		data["lang"] = "en"
		data["quality_tier"] = "standard"
		data["output"] = "polished text"
	case "FUN-108":
		data["format"] = "csv"
		data["columns"] = []any{"id", "amount"}
		data["exported_at"] = "2026-12-01T00:00:00Z"
	default:
		data["ok"] = true
	}
	if injectDrift && phase == After {
		data["drift_marker"] = "unexpected_stable_drift_after_change"
	}
	return data
}

// DiffPaths 比较两份响应，返回所有发生差异的 JSON 路径（已排序）。
func DiffPaths(before, after map[string]any) []string {
	diff := map[string]bool{}
	walkDiff("", before, after, diff)
	out := make([]string, 0, len(diff))
	for path := range diff {
		out = append(out, path)
	}
	sort.Strings(out)
	return out
}

func walkDiff(prefix string, a, b map[string]any, diff map[string]bool) {
	keys := map[string]bool{}
	for key := range a {
		keys[key] = true
	}
	for key := range b {
		keys[key] = true
	}
	for key := range keys {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		av, inA := a[key]
		bv, inB := b[key]
		if !inA || !inB {
			diff[path] = true
			continue
		}
		compareValue(path, av, bv, diff)
	}
}

func compareValue(path string, av, bv any, diff map[string]bool) {
	an, aIsMap := av.(map[string]any)
	bn, bIsMap := bv.(map[string]any)
	if aIsMap && bIsMap {
		walkDiff(path, an, bn, diff)
		return
	}
	as, aIsSlice := av.([]any)
	bs, bIsSlice := bv.([]any)
	if aIsSlice || bIsSlice {
		compareSlices(path, as, bs, diff)
		return
	}
	if fmt.Sprint(av) != fmt.Sprint(bv) {
		diff[path] = true
	}
}

func compareSlices(path string, a, b []any, diff map[string]bool) {
	if len(a) != len(b) {
		diff[path] = true
		return
	}
	elementDiff := map[string]bool{}
	for index := range a {
		compareValue(path+".*", a[index], b[index], elementDiff)
	}
	if len(elementDiff) > 0 {
		diff[path] = true
		for marked := range elementDiff {
			diff[marked] = true
		}
	}
}

func hashText(text string) string {
	// 纯标准库 FNV-1a，避免引入外部依赖。
	const offset64 = 14695981039346656037
	const prime64 = 1099511628211
	hash := uint64(offset64)
	for _, char := range text {
		hash ^= uint64(char)
		hash *= prime64
	}
	return fmt.Sprintf("%016x", hash)
}
