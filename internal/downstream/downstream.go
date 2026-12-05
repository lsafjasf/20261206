// Package downstream provides the local mock of the external side-effect
// system. The orchestrator never trusts a caller's claim about whether a
// side effect happened: it always asks this mock via Lookup, exactly as a
// real system would query a reconciliation endpoint.
package downstream

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sync"
	"time"
)

// Outcome is what the mock believes happened for one idempotency key.
type Outcome string

const (
	// OutcomeAbsent means the mock has never applied the effect.
	OutcomeAbsent Outcome = "absent"
	// OutcomeApplied means the effect is in place.
	OutcomeApplied Outcome = "applied"
	// OutcomeFailed means the mock recorded an explicit terminal failure.
	OutcomeFailed Outcome = "failed"
	// OutcomeAmbiguous means the mock itself cannot answer (e.g. its own
	// upstream timed out). The orchestrator must freeze the key.
	OutcomeAmbiguous Outcome = "ambiguous"
)

// Behavior controls how Invoke behaves for a given key, allowing tests to
// simulate timeouts and failures deterministically.
type Behavior string

const (
	// BehaviorSucceed applies the effect on the first invoke.
	BehaviorSucceed Behavior = "succeed"
	// BehaviorTimeout makes every invoke time out, but the effect may still
	// land (succeed=true) — the classic "delegated agent timed out" case.
	BehaviorTimeout Behavior = "timeout"
	// BehaviorTimeoutLost times out without the effect ever landing.
	BehaviorTimeoutLost Behavior = "timeout_lost"
	// BehaviorFail fails explicitly and records a terminal failure.
	BehaviorFail Behavior = "fail"
	// BehaviorAmbiguous makes both invoke and lookup return ambiguity.
	BehaviorAmbiguous Behavior = "ambiguous"
)

// Entry is the mock's internal bookkeeping for one key.
type Entry struct {
	Key        string
	Outcome    Outcome
	Action     string
	ParamHash  string
	Ref        string
	Invokes    int
	FailReason string
	UpdatedAt  time.Time
}

// Client is an in-process, concurrency-safe mock downstream.
type Client struct {
	mu        sync.Mutex
	entries   map[string]*Entry
	behaviors map[string]Behavior
	now       func() time.Time
}

// New builds a mock client. All keys default to BehaviorSucceed unless
// overridden with SetBehavior.
func New() *Client {
	return &Client{
		entries:   make(map[string]*Entry),
		behaviors: make(map[string]Behavior),
		now:       time.Now,
	}
}

// SetBehavior configures the simulated failure mode for one key.
func (c *Client) SetBehavior(key string, b Behavior) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.behaviors[key] = b
}

// Snapshot returns a copy of all mock entries (used by diagnostics/tests).
func (c *Client) Snapshot() []Entry {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make([]Entry, 0, len(c.entries))
	for _, e := range c.entries {
		out = append(out, *e)
	}
	return out
}

// InvokeError describes a simulated invocation failure. The effect may still
// have landed; callers must reconcile rather than assume failure.
type InvokeError struct {
	TimedOut bool
	Message  string
	Applied  bool
}

func (e *InvokeError) Error() string { return e.Message }

// Invoke attempts the side effect. A returned error does NOT mean the effect
// did not happen: check Lookup afterwards. Repeating an already-applied key
// with the same parameters is a no-op (idempotent).
func (c *Client) Invoke(key, action, paramHash string) (ref string, err error) {
	c.mu.Lock()
	defer c.mu.Unlock()

	now := c.now()
	e := c.entries[key]
	if e != nil && e.Outcome == OutcomeApplied {
		e.Invokes++
		e.UpdatedAt = now
		return e.Ref, nil
	}
	if e == nil {
		e = &Entry{Key: key, Action: action, ParamHash: paramHash}
		c.entries[key] = e
	}
	e.Invokes++
	e.UpdatedAt = now

	switch c.behaviors[key] {
	case BehaviorFail:
		e.Outcome = OutcomeFailed
		e.FailReason = "simulated explicit failure"
		return "", &InvokeError{TimedOut: false, Applied: false, Message: e.FailReason}
	case BehaviorAmbiguous:
		e.Outcome = OutcomeAmbiguous
		return "", &InvokeError{TimedOut: false, Applied: false, Message: "downstream state ambiguous"}
	case BehaviorTimeout:
		// The call appears to time out to the agent, but the effect lands.
		e.Outcome = OutcomeApplied
		e.Ref = newRef()
		return e.Ref, &InvokeError{TimedOut: true, Applied: true, Message: "simulated timeout; effect may have landed"}
	case BehaviorTimeoutLost:
		e.Outcome = OutcomeAbsent
		e.FailReason = "simulated timeout; effect lost"
		return "", &InvokeError{TimedOut: true, Applied: false, Message: e.FailReason}
	default:
		e.Outcome = OutcomeApplied
		e.Ref = newRef()
		return e.Ref, nil
	}
}

// Lookup is the reconciliation query: what does the mock believe happened?
func (c *Client) Lookup(key string) (Entry, Outcome, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.entries[key]
	if !ok {
		return Entry{}, OutcomeAbsent, false
	}
	return *e, e.Outcome, true
}

// Compensate undoes a previously applied effect. Compensating an absent key
// is idempotent and reports success so retries are safe.
func (c *Client) Compensate(key, action string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	e, ok := c.entries[key]
	if !ok {
		return "comp-" + newRef(), nil
	}
	if c.behaviors[key] == BehaviorAmbiguous {
		return "", fmt.Errorf("compensation refused: downstream state ambiguous")
	}
	e.Outcome = OutcomeAbsent
	e.UpdatedAt = now
	return "comp-" + newRef(), nil
}

func newRef() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
