package handoff

import (
	"context"
	"sync"
	"time"
)

// SideEffectHandler executes one idempotent side effect and returns its result.
type SideEffectHandler func(ctx context.Context, key string) (string, error)

// Service holds all handoff orchestration rules. A mutex serializes
// check-and-act transitions; side-effect bodies run outside the lock but are
// guarded per key so the same effect can never run in two sessions at once.
type Service struct {
	store     Store
	transport Transport
	clock     Clock
	leaseTTL  time.Duration

	mu       sync.Mutex
	inFlight map[string]struct{}
	handlers map[string]SideEffectHandler
}

// Option configures a Service at construction.
type Option func(*Service)

// WithClock overrides the clock (used to test lease expiry).
func WithClock(c Clock) Option { return func(s *Service) { s.clock = c } }

// WithLeaseTTL overrides the default lease duration.
func WithLeaseTTL(d time.Duration) Option {
	return func(s *Service) { s.leaseTTL = d }
}

// WithTransport injects a transport (e.g. a failure-injecting mock).
func WithTransport(t Transport) Option {
	return func(s *Service) { s.transport = t }
}

// NewService wires a service over the given snapshot store.
func NewService(store Store, opts ...Option) *Service {
	s := &Service{
		store:     store,
		transport: NewMockTransport(),
		clock:     SystemClock{},
		leaseTTL:  15 * time.Minute,
		inFlight:  map[string]struct{}{},
		handlers:  map[string]SideEffectHandler{},
	}
	for _, o := range opts {
		o(s)
	}
	return s
}

// RegisterSideEffect registers the handler for a side-effect kind.
func (s *Service) RegisterSideEffect(kind string, h SideEffectHandler) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers[kind] = h
}

// CreateTaskInput carries the initial task payload.
type CreateTaskInput struct {
	ID          string
	Title       string
	Owner       Executor
	Drafts      []Draft
	Attachments []Attachment
	Approvals   []ApprovalAction
	Goals       []Goal
	MemoryRefs  []MemoryRef
	Checkpoints []Checkpoint
}

// CreateTask persists a new task snapshot and emits the created event.
func (s *Service) CreateTask(ctx context.Context, in CreateTaskInput) (*Task, error) {
	if in.ID == "" || in.Owner.ID == "" {
		return nil, newError(CodeInvalidInput, "task id and owner are required")
	}
	now := s.clock.Now()
	task := &Task{
		ID:          in.ID,
		Title:       in.Title,
		State:       StateActive,
		Owner:       in.Owner,
		Drafts:      orDefaultDrafts(in.Drafts),
		Attachments: orDefaultAttachments(in.Attachments),
		Approvals:   orDefaultApprovals(in.Approvals),
		Goals:       in.Goals,
		MemoryRefs:  in.MemoryRefs,
		Checkpoints: in.Checkpoints,
		SideEffects: []SideEffectRun{},
		HandoffIDs:  []string{},
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.store.CreateTask(ctx, task); err != nil {
		return nil, err
	}
	_, err := s.store.AppendEvent(ctx, Event{
		Time:   now,
		TaskID: task.ID,
		Actor:  in.Owner,
		Type:   EvTaskCreated,
		Detail: map[string]any{"title": task.Title},
	})
	if err != nil {
		return nil, err
	}
	return task, nil
}

func orDefaultDrafts(d []Draft) []Draft {
	if d == nil {
		return []Draft{}
	}
	return d
}

func orDefaultAttachments(a []Attachment) []Attachment {
	if a == nil {
		return []Attachment{}
	}
	return a
}

func orDefaultApprovals(a []ApprovalAction) []ApprovalAction {
	if a == nil {
		return []ApprovalAction{}
	}
	return a
}
