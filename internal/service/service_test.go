package service_test

import (
	"errors"
	"path/filepath"
	"testing"
	"time"

	"idemprecon/internal/downstream"
	"idemprecon/internal/model"
	"idemprecon/internal/service"
	"idemprecon/internal/store"
)

func newService(t *testing.T) (*service.Service, *downstream.Client) {
	t.Helper()
	st, err := store.New(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	ds := downstream.New()
	return service.New(st, ds), ds
}

func acquire(t *testing.T, svc *service.Service, key, agent string) model.Record {
	t.Helper()
	rec, err := svc.AcquireLease(service.AcquireRequest{Key: key, AgentID: agent, RequestID: "req-" + key})
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	return rec
}

func TestHappyPathSuccessAndNoDoubleSubmit(t *testing.T) {
	svc, ds := newService(t)
	rec := acquire(t, svc, "k1", "agent-a")
	token := rec.Lease.FencingToken

	rec, err := svc.Submit(service.SubmitRequest{
		Key: "k1", Action: "charge", Params: map[string]any{"amount": 10},
		FencingToken: token, AgentID: "agent-a",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if rec.Status != model.StatusSuccess {
		t.Fatalf("expected success, got %s", rec.Status)
	}
	invokesBefore := len(ds.Snapshot())

	// Re-submitting the same key must not re-execute the side effect.
	again, err := svc.Submit(service.SubmitRequest{
		Key: "k1", Action: "charge", Params: map[string]any{"amount": 10},
		FencingToken: token, AgentID: "agent-a",
	})
	if err != nil {
		t.Fatalf("resubmit: %v", err)
	}
	if again.Status != model.StatusSuccess || again.Attempts != 1 {
		t.Fatalf("resubmit must be a no-op, got %+v", again)
	}
	if len(ds.Snapshot()) != invokesBefore {
		t.Fatal("downstream entries changed on idempotent resubmit")
	}
}

func TestParamMismatchRejected(t *testing.T) {
	svc, _ := newService(t)
	rec := acquire(t, svc, "k2", "agent-a")

	if _, err := svc.Submit(service.SubmitRequest{
		Key: "k2", Action: "charge", Params: map[string]any{"amount": 10},
		FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	}); err != nil {
		t.Fatalf("first submit: %v", err)
	}
	_, err := svc.Submit(service.SubmitRequest{
		Key: "k2", Action: "charge", Params: map[string]any{"amount": 999},
		FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	})
	if !errors.Is(err, model.ErrParamMismatch) {
		t.Fatalf("expected ErrParamMismatch, got %v", err)
	}
}

func TestStaleFencingTokenIsRejectedAfterReacquire(t *testing.T) {
	svc, _ := newService(t)
	first := acquire(t, svc, "k3", "agent-old")
	oldToken := first.Lease.FencingToken

	// Old agent times out; a new agent (or the same one after recovery)
	// re-acquires, which rotates the fencing token.
	second := acquire(t, svc, "k3", "agent-new")
	newToken := second.Lease.FencingToken
	if newToken <= oldToken {
		t.Fatalf("token must increase: old=%d new=%d", oldToken, newToken)
	}

	_, err := svc.Submit(service.SubmitRequest{
		Key: "k3", Action: "charge", Params: map[string]any{"amount": 1},
		FencingToken: oldToken, AgentID: "agent-old",
	})
	if !errors.Is(err, model.ErrLeaseInvalid) {
		t.Fatalf("stale agent must be fenced off, got %v", err)
	}

	rec, err := svc.Submit(service.SubmitRequest{
		Key: "k3", Action: "charge", Params: map[string]any{"amount": 1},
		FencingToken: newToken, AgentID: "agent-new",
	})
	if err != nil || rec.Status != model.StatusSuccess {
		t.Fatalf("current token holder should succeed: %v %+v", err, rec)
	}

	// The old agent waking up again still cannot repeat the side effect.
	if _, err := svc.Submit(service.SubmitRequest{
		Key: "k3", Action: "charge", Params: map[string]any{"amount": 1},
		FencingToken: oldToken, AgentID: "agent-old",
	}); !errors.Is(err, model.ErrLeaseInvalid) {
		t.Fatalf("old agent resubmit must remain fenced, got %v", err)
	}
}

func TestExpiredLeaseBlocksSubmitButAllowsReconcile(t *testing.T) {
	st, err := store.New(filepath.Join(t.TempDir(), "state.json"))
	if err != nil {
		t.Fatalf("store: %v", err)
	}
	ds := downstream.New()
	svc := service.New(st, ds)

	clock := time.Now()
	svc.SetClockForTests(func() time.Time { return clock }, time.Second)

	rec, err := svc.AcquireLease(service.AcquireRequest{Key: "k-exp", AgentID: "agent-a"})
	if err != nil {
		t.Fatalf("acquire: %v", err)
	}
	token := rec.Lease.FencingToken

	clock = clock.Add(2 * time.Second)
	if _, err := svc.Submit(service.SubmitRequest{
		Key: "k-exp", Action: "charge", FencingToken: token, AgentID: "agent-a",
	}); !errors.Is(err, model.ErrLeaseInvalid) {
		t.Fatalf("expired lease must block submit, got %v", err)
	}

	// Reconciliation is a recovery path: it checks fencing identity but not
	// lease expiry. The mock has never seen the key, so it retries.
	reconciled, err := svc.Reconcile(service.ReconcileRequest{
		Key: "k-exp", FencingToken: token, AgentID: "agent-a",
	})
	if err != nil {
		t.Fatalf("reconcile after expiry: %v", err)
	}
	if reconciled.Status != model.StatusSuccess {
		t.Fatalf("expected retry to succeed, got %s", reconciled.Status)
	}
}

func TestTimeoutThenReconcileFindsAppliedEffect(t *testing.T) {
	svc, ds := newService(t)
	ds.SetBehavior("k4", downstream.BehaviorTimeout)
	rec := acquire(t, svc, "k4", "agent-a")

	submitted, err := svc.Submit(service.SubmitRequest{
		Key: "k4", Action: "charge", Params: map[string]any{"amount": 5},
		FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	})
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if submitted.Status != model.StatusExecuting {
		t.Fatalf("timeout must leave record executing, got %s", submitted.Status)
	}
	if len(submitted.Failures) != 1 || submitted.Failures[0].Stage != "invoke" {
		t.Fatalf("timeout must append a failure record, got %+v", submitted.Failures)
	}

	// Reconcile queries the mock first; the effect actually landed.
	reconciled, err := svc.Reconcile(service.ReconcileRequest{
		Key: "k4", FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	})
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if reconciled.Status != model.StatusSuccess {
		t.Fatalf("reconcile should confirm success, got %s", reconciled.Status)
	}
}

func TestAmbiguousDownstreamFreezesAllWrites(t *testing.T) {
	svc, ds := newService(t)
	ds.SetBehavior("k5", downstream.BehaviorAmbiguous)
	rec := acquire(t, svc, "k5", "agent-a")

	if _, err := svc.Submit(service.SubmitRequest{
		Key: "k5", Action: "charge", Params: nil,
		FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	}); err != nil {
		t.Fatalf("submit: %v", err)
	}

	frozen, err := svc.Reconcile(service.ReconcileRequest{
		Key: "k5", FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	})
	if !errors.Is(err, model.ErrFrozen) {
		t.Fatalf("expected frozen error, got %v", err)
	}
	if frozen.Status != model.StatusUnknown {
		t.Fatalf("expected unknown status, got %s", frozen.Status)
	}

	// Every subsequent write must be rejected, including lease acquisition
	// and compensation. Reads stay available.
	if _, err := svc.AcquireLease(service.AcquireRequest{Key: "k5", AgentID: "agent-b"}); !errors.Is(err, model.ErrFrozen) {
		t.Fatalf("acquire on frozen key: %v", err)
	}
	if _, err := svc.Compensate(service.ReconcileRequest{
		Key: "k5", FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	}); !errors.Is(err, model.ErrFrozen) {
		t.Fatalf("compensate on frozen key: %v", err)
	}
	if got, err := svc.Get("k5"); err != nil || got.Status != model.StatusUnknown {
		t.Fatalf("frozen record must remain readable: %v %+v", err, got)
	}
}

func TestExplicitFailureTriggersCompensation(t *testing.T) {
	svc, ds := newService(t)
	ds.SetBehavior("k6", downstream.BehaviorFail)
	rec := acquire(t, svc, "k6", "agent-a")

	if _, err := svc.Submit(service.SubmitRequest{
		Key: "k6", Action: "reserve", Params: map[string]any{"qty": 2},
		FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	}); err != nil {
		t.Fatalf("submit: %v", err)
	}

	compensated, err := svc.Reconcile(service.ReconcileRequest{
		Key: "k6", FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	})
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if compensated.Status != model.StatusNotExecuted {
		t.Fatalf("compensated record should be not_executed, got %s", compensated.Status)
	}
	if compensated.Compensation == nil || !compensated.Compensation.Compensated {
		t.Fatal("compensation result must be recorded")
	}
	if len(compensated.Failures) == 0 {
		t.Fatal("failure history must be retained after compensation")
	}
}

func TestTimeoutLostRetriesThenCompensates(t *testing.T) {
	svc, ds := newService(t)
	ds.SetBehavior("k7", downstream.BehaviorTimeoutLost)
	rec := acquire(t, svc, "k7", "agent-a")

	if _, err := svc.Submit(service.SubmitRequest{
		Key: "k7", Action: "charge", Params: nil,
		FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
	}); err != nil {
		t.Fatalf("submit: %v", err)
	}

	var last model.Record
	for i := 0; i < 4; i++ {
		var err error
		last, err = svc.Reconcile(service.ReconcileRequest{
			Key: "k7", FencingToken: rec.Lease.FencingToken, AgentID: "agent-a",
		})
		if err != nil {
			t.Fatalf("reconcile %d: %v", i, err)
		}
		if last.Status == model.StatusNotExecuted {
			break
		}
	}
	if last.Status != model.StatusNotExecuted || last.Compensation == nil {
		t.Fatalf("expected compensation after retries, got %+v", last)
	}
	if last.Attempts < 3 {
		t.Fatalf("expected retries before compensation, attempts=%d", last.Attempts)
	}
}

func TestStatusBoardGroupsFourBuckets(t *testing.T) {
	svc, ds := newService(t)

	rec := acquire(t, svc, "g-timeout", "a")
	ds.SetBehavior("g-timeout", downstream.BehaviorTimeout)
	_, _ = svc.Submit(service.SubmitRequest{
		Key: "g-timeout", Action: "x", FencingToken: rec.Lease.FencingToken, AgentID: "a",
	})

	ok := acquire(t, svc, "g-ok", "a")
	_, _ = svc.Submit(service.SubmitRequest{
		Key: "g-ok", Action: "x", FencingToken: ok.Lease.FencingToken, AgentID: "a",
	})

	failed := acquire(t, svc, "g-fail", "a")
	ds.SetBehavior("g-fail", downstream.BehaviorFail)
	_, _ = svc.Submit(service.SubmitRequest{
		Key: "g-fail", Action: "x", FencingToken: failed.Lease.FencingToken, AgentID: "a",
	})
	if _, err := svc.Reconcile(service.ReconcileRequest{
		Key: "g-fail", FencingToken: failed.Lease.FencingToken, AgentID: "a",
	}); err != nil {
		t.Fatalf("compensate g-fail: %v", err)
	}

	amb := acquire(t, svc, "g-amb", "a")
	ds.SetBehavior("g-amb", downstream.BehaviorAmbiguous)
	_, _ = svc.Submit(service.SubmitRequest{
		Key: "g-amb", Action: "x", FencingToken: amb.Lease.FencingToken, AgentID: "a",
	})
	_, _ = svc.Reconcile(service.ReconcileRequest{
		Key: "g-amb", FencingToken: amb.Lease.FencingToken, AgentID: "a",
	})

	board := svc.StatusBoard()
	if board.Counts[model.StatusExecuting] != 1 ||
		board.Counts[model.StatusSuccess] != 1 ||
		board.Counts[model.StatusNotExecuted] != 1 ||
		board.Counts[model.StatusUnknown] != 1 {
		t.Fatalf("unexpected group counts: %+v", board.Counts)
	}
}
