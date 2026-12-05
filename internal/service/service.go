// Package service implements the idempotent orchestration core: leases with
// fencing tokens, guarded side-effect submission, reconciliation against the
// local mock downstream, compensation and the frozen-unknown rule.
package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"idemprecon/internal/downstream"
	"idemprecon/internal/model"
	"idemprecon/internal/store"
)

const (
	// DefaultLeaseTTL is how long a freshly acquired lease stays valid.
	DefaultLeaseTTL = 30 * time.Second
	maxFailures     = 3
)

// Downstream is the subset of the mock client the service depends on.
type Downstream interface {
	Invoke(key, action, paramHash string) (string, error)
	Lookup(key string) (downstream.Entry, downstream.Outcome, bool)
	Compensate(key, action string) (string, error)
}

// Service coordinates records, leases and the downstream mock.
type Service struct {
	store *store.Store
	ds    Downstream
	now   func() time.Time
	ttl   time.Duration
}

// New wires a service around a store and downstream client.
func New(st *store.Store, ds Downstream) *Service {
	return &Service{store: st, ds: ds, now: time.Now, ttl: DefaultLeaseTTL}
}

// SetClockForTests overrides the time source and lease TTL. Test-only.
func (s *Service) SetClockForTests(now func() time.Time, ttl time.Duration) {
	s.now = now
	s.ttl = ttl
}

// AcquireRequest carries the inputs for lease acquisition.
type AcquireRequest struct {
	Key       string
	AgentID   string
	RequestID string
	Address   string
}

// AcquireLease grants a fresh lease for key and bumps the fencing token.
// It refuses to touch frozen (unknown) records; an old agent that recovers
// after a timeout must re-acquire and can never reuse an old token.
func (s *Service) AcquireLease(req AcquireRequest) (model.Record, error) {
	if strings.TrimSpace(req.Key) == "" {
		return model.Record{}, fmt.Errorf("%w: key is required", model.ErrInvalidArgument)
	}
	if strings.TrimSpace(req.AgentID) == "" {
		return model.Record{}, fmt.Errorf("%w: agentId is required", model.ErrInvalidArgument)
	}
	src := s.source(req.AgentID, req.RequestID, req.Address)

	var out model.Record
	err := s.store.Mutate(func(records map[string]*model.Record) error {
		r, ok := records[req.Key]
		if !ok {
			r = &model.Record{
				Key:       req.Key,
				Source:    src,
				CreatedAt: s.now(),
			}
			records[req.Key] = r
		}
		if r.Status == model.StatusUnknown {
			return model.ErrFrozen
		}
		// A fresh record becomes executing as soon as a lease is granted;
		// existing records keep their processing state.
		if r.Status == "" {
			r.Status = model.StatusExecuting
		}
		token := int64(1)
		if r.Lease != nil {
			token = r.Lease.FencingToken + 1
		}
		r.Lease = &model.Lease{
			ID:           "lease-" + randID(),
			Key:          req.Key,
			Holder:       src,
			AcquiredAt:   s.now(),
			ExpiresAt:    s.now().Add(s.ttl),
			FencingToken: token,
		}
		r.UpdatedAt = s.now()
		out = *r
		return nil
	})
	return out, err
}

// RenewRequest extends an existing lease.
type RenewRequest struct {
	Key          string
	FencingToken int64
	AgentID      string
	RequestID    string
}

// RenewLease extends the lease if the caller holds the current token, and
// rotates the token so the previous holder (e.g. a timed-out agent) is fenced.
func (s *Service) RenewLease(req RenewRequest) (model.Record, error) {
	var out model.Record
	err := s.store.Mutate(func(records map[string]*model.Record) error {
		r, ok := records[req.Key]
		if !ok {
			return model.ErrNotFound
		}
		if r.Status == model.StatusUnknown {
			return model.ErrFrozen
		}
		if err := s.checkLease(r, req.FencingToken, req.AgentID); err != nil {
			return err
		}
		now := s.now()
		r.Lease.RenewedAt = now
		r.Lease.ExpiresAt = now.Add(s.ttl)
		r.Lease.FencingToken++
		r.Lease.Holder = s.source(req.AgentID, req.RequestID, "")
		r.UpdatedAt = now
		out = *r
		return nil
	})
	return out, err
}

// SubmitRequest is an agent's request to perform the side effect.
type SubmitRequest struct {
	Key          string
	Action       string
	Params       map[string]any
	FencingToken int64
	AgentID      string
	RequestID    string
	Address      string
}

// Submit performs the side effect under full idempotency protection:
//   - frozen (unknown) keys reject every write;
//   - successful keys are returned as-is, never re-executed;
//   - a key reused with different parameters is rejected;
//   - only the holder of the current fencing token may execute;
//   - a timeout does not declare failure: the record stays executing and the
//     caller is told to reconcile.
func (s *Service) Submit(req SubmitRequest) (model.Record, error) {
	if strings.TrimSpace(req.Key) == "" || strings.TrimSpace(req.Action) == "" {
		return model.Record{}, fmt.Errorf("%w: key and action are required", model.ErrInvalidArgument)
	}
	if strings.TrimSpace(req.AgentID) == "" {
		return model.Record{}, fmt.Errorf("%w: agentId is required", model.ErrInvalidArgument)
	}
	hash := HashParams(req.Action, req.Params)
	src := s.source(req.AgentID, req.RequestID, req.Address)

	var out model.Record
	err := s.store.Mutate(func(records map[string]*model.Record) error {
		r, ok := records[req.Key]
		if !ok {
			return model.ErrNotFound
		}
		if r.Status == model.StatusUnknown {
			return model.ErrFrozen
		}
		if err := s.checkLease(r, req.FencingToken, req.AgentID); err != nil {
			return err
		}
		if r.Attempts > 0 {
			if r.ParamHash != hash {
				return model.ErrParamMismatch
			}
		} else {
			r.Action = req.Action
			r.ParamHash = hash
			r.Params = cloneParams(req.Params)
		}

		if r.Status == model.StatusSuccess {
			// Confirmed effect: never submit the same side effect twice.
			out = *r
			return nil
		}

		r.Attempts++
		r.Status = model.StatusExecuting
		r.Source = src
		r.UpdatedAt = s.now()

		ref, invokeErr := s.ds.Invoke(req.Key, req.Action, hash)
		if invokeErr != nil {
			r.Failures = append(r.Failures, model.FailureRecord{
				Attempt:    r.Attempts,
				Stage:      "invoke",
				Reason:     invokeErr.Error(),
				ObservedAt: s.now(),
				Source:     src,
			})
			if ref != "" {
				r.DownstreamRef = ref
			}
			// Timeout/failure is not a verdict. Reconciliation decides.
			out = *r
			return nil
		}
		r.DownstreamRef = ref
		r.Status = model.StatusSuccess
		r.UpdatedAt = s.now()
		out = *r
		return nil
	})
	return out, err
}

// checkLease enforces fencing: the caller must present the current token and
// the lease must not have expired. A stale agent recovering after a timeout
// fails here and can never repeat the side effect with its old token.
func (s *Service) checkLease(r *model.Record, token int64, agentID string) error {
	if r.Lease == nil {
		return model.ErrLeaseInvalid
	}
	if r.Lease.FencingToken != token {
		return fmt.Errorf("%w: expected token %d, got %d",
			model.ErrLeaseInvalid, r.Lease.FencingToken, token)
	}
	if !r.Lease.ValidAt(s.now()) {
		return fmt.Errorf("%w: lease expired at %s", model.ErrLeaseInvalid,
			r.Lease.ExpiresAt.Format(time.RFC3339))
	}
	if agentID != "" && r.Lease.Holder.AgentID != agentID {
		return fmt.Errorf("%w: lease held by %s", model.ErrLeaseInvalid,
			r.Lease.Holder.AgentID)
	}
	return nil
}

func (s *Service) source(agentID, requestID, address string) model.Source {
	return model.Source{AgentID: agentID, RequestID: requestID, Address: address, At: s.now()}
}

// HashParams produces the canonical SHA-256 hash of action and parameters.
// JSON encoding with sorted map keys makes the hash stable across requests.
func HashParams(action string, params map[string]any) string {
	canonical := map[string]any{"action": action, "params": params}
	data, _ := json.Marshal(canonical)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func cloneParams(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	data, _ := json.Marshal(in)
	var out map[string]any
	_ = json.Unmarshal(data, &out)
	return out
}

func randID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
