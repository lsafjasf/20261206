// Package mocktool 提供本地 mock 工具供给：可控慢响应与高成本工具，
// 并保留每一次真实执行的地面真值日志，供预算台账核对差异范围。
package mocktool

import (
	"context"
	"sync"
	"time"

	"budgetguard/internal/budget"
)

// Config 控制 mock 延迟；零值字段会使用默认值。
type Config struct {
	SlowLatency      time.Duration // mock.slow_echo 慢响应基础延迟
	ExpensiveLatency time.Duration // mock.expensive_generate / bulk_reindex 延迟
	ProbeLatency     time.Duration // mock.readonly_probe 延迟
}

// DefaultConfig 返回演示用延迟（合计约半秒，便于观察时间累计）。
func DefaultConfig() Config {
	return Config{
		SlowLatency:      120 * time.Millisecond,
		ExpensiveLatency: 30 * time.Millisecond,
		ProbeLatency:     2 * time.Millisecond,
	}
}

// FastConfig 返回测试用近零延迟。
func FastConfig() Config {
	return Config{
		SlowLatency:      time.Millisecond,
		ExpensiveLatency: time.Millisecond,
		ProbeLatency:     time.Millisecond,
	}
}

// Execution 是 mock 真实执行记录（地面真值）。
type Execution struct {
	Seq        int64          `json:"seq"`
	Tool       string         `json:"tool"`
	At         time.Time      `json:"at"`
	Args       map[string]any `json:"args,omitempty"`
	Tokens     int64          `json:"tokens"`
	DurationMS int64          `json:"durationMs"`
	ToolCalls  int64          `json:"toolCalls"`
}

// Provider 实现 budget.ToolProvider / budget.CatalogProvider。
type Provider struct {
	mu     sync.Mutex
	cfg    Config
	specs  map[string]budget.ToolSpec
	order  []string
	log    []Execution
	seq    int64
	counts map[string]int64
}

// New 注册默认 mock 工具集。
func New(cfg Config) *Provider {
	if cfg.SlowLatency == 0 {
		cfg.SlowLatency = DefaultConfig().SlowLatency
	}
	if cfg.ExpensiveLatency == 0 {
		cfg.ExpensiveLatency = DefaultConfig().ExpensiveLatency
	}
	if cfg.ProbeLatency == 0 {
		cfg.ProbeLatency = DefaultConfig().ProbeLatency
	}
	p := &Provider{
		cfg:    cfg,
		specs:  map[string]budget.ToolSpec{},
		counts: map[string]int64{},
	}
	p.register(budget.ToolSpec{
		Name: "mock.slow_echo", Description: "慢响应回显工具：模拟高延迟模型/检索响应，无副作用",
		SideEffect: budget.SideEffectNone, EstimatedTokens: 250,
		EstimatedDuration: int64(cfg.SlowLatency / time.Millisecond), EstimatedToolCalls: 1, Slow: true,
	})
	p.register(budget.ToolSpec{
		Name: "mock.expensive_generate", Description: "高成本生成工具：单次约 4000 Token，有外部写入副作用",
		SideEffect: budget.SideEffectMutating, EstimatedTokens: 4000,
		EstimatedDuration: 60, EstimatedToolCalls: 1,
	})
	p.register(budget.ToolSpec{
		Name: "mock.bulk_reindex", Description: "高成本批量重建工具：一次调用内部 3 个批次，约 6000 Token",
		SideEffect: budget.SideEffectMutating, EstimatedTokens: 6000,
		EstimatedDuration: 200, EstimatedToolCalls: 3,
	})
	p.register(budget.ToolSpec{
		Name: "mock.readonly_probe", Description: "只读探针：零成本、无副作用，预算触顶后允许的收尾类工具",
		SideEffect: budget.SideEffectNone, EstimatedTokens: 0,
		EstimatedDuration: 5, EstimatedToolCalls: 1,
	})
	return p
}

func (p *Provider) register(s budget.ToolSpec) {
	p.specs[s.Name] = s
	p.order = append(p.order, s.Name)
}

// Spec 实现 budget.ToolProvider。
func (p *Provider) Spec(name string) (budget.ToolSpec, bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s, ok := p.specs[name]
	return s, ok
}

// Catalog 按注册顺序返回全部工具声明。
func (p *Provider) Catalog() []budget.ToolSpec {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]budget.ToolSpec, 0, len(p.order))
	for _, name := range p.order {
		out = append(out, p.specs[name])
	}
	return out
}

// Executions 返回 mock 真实执行日志的副本。
func (p *Provider) Executions() []Execution {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := make([]Execution, len(p.log))
	copy(out, p.log)
	return out
}

// ResetLog 清空执行日志（测试用）。
func (p *Provider) ResetLog() {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.log = nil
	p.seq = 0
	p.counts = map[string]int64{}
}

// Invoke 执行 mock 工具：先模拟慢响应，再按确定性方差产生实际成本并记录地面真值。
func (p *Provider) Invoke(ctx context.Context, name string, args map[string]any) (budget.ToolOutput, error) {
	spec, ok := p.Spec(name)
	if !ok {
		return budget.ToolOutput{}, &budget.APIError{Status: 404, Code: budget.CodeUnknownTool, Message: "mock 未提供工具 " + name}
	}

	latency := p.latencyFor(name)
	started := time.Now()
	sleepCtx(ctx, latency)
	if err := ctx.Err(); err != nil {
		return budget.ToolOutput{}, err
	}
	measuredMS := time.Since(started).Milliseconds()
	if measuredMS < 1 {
		measuredMS = 1
	}

	p.mu.Lock()
	p.seq++
	seq := p.seq
	n := p.counts[name] + 1
	p.counts[name] = n
	p.mu.Unlock()

	out := budget.ToolOutput{Output: map[string]any{}}
	switch name {
	case "mock.slow_echo":
		// 实际 Token 在预估 ±20 区间内按调用序号波动。
		out.Tokens = 250 + ((n%5)-2)*10
		out.ToolCalls = 1
		out.Output["echo"] = args["message"]
		out.Output["slow"] = true
		out.Output["mockSeq"] = n
	case "mock.expensive_generate":
		// 高成本工具实际 Token 在 3250..4750 之间波动，制造预估/回传差异范围。
		out.Tokens = 4000 + ((n%7)-3)*250
		out.ToolCalls = 1
		out.Output["generated"] = true
		out.Output["units"] = n
		out.Output["costTier"] = "high"
	case "mock.bulk_reindex":
		out.Tokens = 6000 + ((n%4)-1)*500
		out.ToolCalls = 3
		out.Output["reindexed"] = true
		out.Output["batches"] = 3
	case "mock.readonly_probe":
		out.Tokens = 0
		out.ToolCalls = 1
		out.Output["probe"] = "ok"
	default:
		out.Tokens = spec.EstimatedTokens
		out.ToolCalls = spec.Estimate().ToolCalls
	}
	out.DurationMS = measuredMS

	p.mu.Lock()
	p.log = append(p.log, Execution{
		Seq: seq, Tool: name, At: time.Now().UTC(), Args: args,
		Tokens: out.Tokens, DurationMS: measuredMS, ToolCalls: out.ToolCalls,
	})
	p.mu.Unlock()

	return out, nil
}

func (p *Provider) latencyFor(name string) time.Duration {
	switch name {
	case "mock.slow_echo":
		return p.cfg.SlowLatency
	case "mock.expensive_generate", "mock.bulk_reindex":
		return p.cfg.ExpensiveLatency
	case "mock.readonly_probe":
		return p.cfg.ProbeLatency
	default:
		return time.Millisecond
	}
}

func sleepCtx(ctx context.Context, d time.Duration) {
	if d <= 0 {
		return
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}
