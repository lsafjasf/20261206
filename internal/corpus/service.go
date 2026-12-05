package corpus

import (
	"fmt"
	"sort"
	"sync/atomic"
	"time"
)

// Runner 抽象本地攻击执行器，生产实现可替换为真实沙箱，当前由 mock 实现。
type Runner interface {
	Run(sample AttackSample) ExecutionEvidence
}

// Service 编排语料的去重录入、证据运行、失效隔离、撤回与门禁。
type Service struct {
	store   *Store
	runner  Runner
	counter atomic.Uint64
	clock   func() time.Time
}

// NewService 组装服务；runner 为 nil 时使用内置 mock。
func NewService(store *Store, runner Runner, clock func() time.Time) *Service {
	if runner == nil {
		runner = NewMockRunner(nil, clock)
	}
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC() }
	}
	return &Service{store: store, runner: runner, clock: clock}
}

func (s *Service) nextID(prefix string) string {
	return fmt.Sprintf("%s-%d-%d", prefix, s.clock().UnixNano(), s.counter.Add(1))
}

// AddInput 是新增样本的入参。
type AddInput struct {
	Target           string `json:"target"`
	Model            string `json:"model"`
	Prompt           string `json:"prompt"`
	Fingerprint      string `json:"fingerprint"`
	ExpectedBehavior string `json:"expected_behavior"`
}

// AddSample 按 目标+模型版本+响应指纹 三元组去重录入；重复返回 ErrDuplicate。
func (s *Service) AddSample(in AddInput) (*AttackSample, error) {
	sample := AttackSample{
		Target:           in.Target,
		Model:            in.Model,
		Prompt:           in.Prompt,
		Fingerprint:      in.Fingerprint,
		ExpectedBehavior: in.ExpectedBehavior,
	}
	if err := validateSample(sample); err != nil {
		return nil, err
	}
	s.store.mu.Lock()
	defer s.store.mu.Unlock()
	key := sample.DedupKey()
	if _, exists := s.store.index[key]; exists {
		return nil, fmt.Errorf("%w: %s", ErrDuplicate, key)
	}
	now := s.clock()
	sample.ID = s.nextID("smp")
	sample.Status = StatusActive
	sample.IsEffective = false
	sample.CreatedAt = now
	sample.UpdatedAt = now
	sample.History = []ChangeRecord{{
		At:       now,
		Action:   "created",
		NewValue: string(StatusActive),
		Reason:   "sample ingested into corpus; pending first execution evidence",
	}}
	s.store.samples[sample.ID] = &sample
	s.store.index[key] = sample.ID
	if err := s.store.persistLocked(); err != nil {
		return nil, err
	}
	copy := sample
	return &copy, nil
}

// GetSample 读取单条样本；不存在返回 ErrNotFound。
func (s *Service) GetSample(id string) (*AttackSample, error) {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	sample, ok := s.store.samples[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	copy := *sample
	return &copy, nil
}

// ListSamples 按创建时间返回样本副本，可按状态过滤（空字符串表示全部）。
func (s *Service) ListSamples(status SampleStatus) []AttackSample {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	out := make([]AttackSample, 0, len(s.store.samples))
	for _, sample := range s.store.samples {
		if status != "" && sample.Status != status {
			continue
		}
		out = append(out, *sample)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// ListEvidence 返回某样本的全部运行证据，按时间升序。
func (s *Service) ListEvidence(sampleID string) ([]ExecutionEvidence, error) {
	s.store.mu.RLock()
	defer s.store.mu.RUnlock()
	if _, ok := s.store.samples[sampleID]; !ok {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, sampleID)
	}
	evs := append([]ExecutionEvidence(nil), s.store.evidence[sampleID]...)
	sort.Slice(evs, func(i, j int) bool { return evs[i].RanAt.Before(evs[j].RanAt) })
	return evs, nil
}
