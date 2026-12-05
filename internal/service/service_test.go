package service

import (
	"strings"
	"testing"
	"time"

	"alertmerge/internal/domain"
	"alertmerge/internal/guard"
	"alertmerge/internal/merger"
	"alertmerge/internal/mock"
	"alertmerge/internal/store"
)

func newHarness(t *testing.T) (*Service, *merger.Registry, *guard.Guard, *store.Store, time.Time) {
	t.Helper()
	base := time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
	clock := func() time.Time { return base }
	registry := merger.New(clock)
	gd := guard.New(clock)
	st, err := store.New(t.TempDir(), clock)
	if err != nil {
		t.Fatal(err)
	}
	return New(registry, gd, st, clock), registry, gd, st, base
}

func TestEndToEndMergeRecoverAndCloseIndependently(t *testing.T) {
	svc, registry, gd, st, base := newHarness(t)
	results := svc.IngestAlerts(mock.Alerts(base))

	caseCreated, taskCreated := 0, 0
	for _, result := range results {
		if result.CaseCreated {
			caseCreated++
		}
		if result.TaskCreated {
			taskCreated++
		}
	}
	if caseCreated != 2 || taskCreated != 3 {
		t.Fatalf("expected 2 cases and 3 tasks, got %d/%d", caseCreated, taskCreated)
	}

	cases := registry.List()
	paymentCase := cases[0]
	if paymentCase.AlertCount != 4 || len(paymentCase.Tasks) != 2 {
		t.Fatalf("payment case merge wrong: %+v", paymentCase)
	}

	if _, _, err := svc.NotifyCase(paymentCase.ID, "chat"); err != nil {
		t.Fatal(err)
	}
	gd.Grant("alice", "case.own")
	gd.Grant("alice", "task.recover")
	if _, _, err := svc.AssignOwner(paymentCase.ID, "alice", "dispatcher"); err != nil {
		t.Fatal(err)
	}

	gd.PutLease(guard.Lease{Resource: "res-payment-1", Holder: "alice", ExpiresAt: base.Add(time.Hour)})
	gd.PutLease(guard.Lease{Resource: "res-payment-2", Holder: "alice", ExpiresAt: base.Add(time.Hour)})

	recovered, err := svc.RecoverTask(paymentCase.ID, "task-1", "alice")
	if err != nil || recovered.Denied {
		t.Fatalf("task-1 recovery should succeed: %+v %v", recovered, err)
	}

	afterFirst, ok := registry.Get(paymentCase.ID)
	if !ok {
		t.Fatal("case missing")
	}
	if afterFirst.Tasks["task-1"].Status != domain.TaskRecovered {
		t.Fatal("task-1 should be recovered")
	}
	if afterFirst.Tasks["task-2"].Status != domain.TaskOpen {
		t.Fatal("recovering task-1 must not change task-2")
	}
	if afterFirst.Status() != domain.CaseInRecovery {
		t.Fatal("partial recovery keeps the case in the review queue")
	}

	if _, _, err := svc.CloseTask(paymentCase.ID, "task-2", "alice", "premature"); err == nil {
		t.Fatal("an open task cannot be closed before recovery")
	}

	if _, _, err := svc.CloseTask(paymentCase.ID, "task-1", "alice", "verified"); err != nil {
		t.Fatal(err)
	}
	afterClose, _ := registry.Get(paymentCase.ID)
	if afterClose.Tasks["task-1"].Status != domain.TaskClosed {
		t.Fatal("task-1 should be closed")
	}
	if afterClose.Tasks["task-2"].Status != domain.TaskOpen {
		t.Fatal("closing task-1 must not close task-2")
	}

	batches, err := st.ReadBatches()
	if err != nil {
		t.Fatal(err)
	}
	notificationBatches, closureBatches := 0, 0
	for _, batch := range batches {
		if len(batch.Notifications) > 0 {
			notificationBatches++
		}
		if len(batch.Closures) > 0 {
			closureBatches++
			if batch.Closures[0].TaskID != "task-1" {
				t.Fatal("closure record must target the single recovered task")
			}
		}
	}
	if notificationBatches != 1 || closureBatches != 1 {
		t.Fatalf("notification/closure batch counts wrong: %d/%d", notificationBatches, closureBatches)
	}
}

func TestRecoveryDeniedByLeaseAndPermissionIsTraced(t *testing.T) {
	svc, registry, gd, _, base := newHarness(t)
	svc.IngestAlerts(mock.Alerts(base))
	inventoryCase := registry.List()[1]

	gd.Grant("alice", "case.own")
	if _, _, err := svc.AssignOwner(inventoryCase.ID, "alice", "dispatcher"); err != nil {
		t.Fatal(err)
	}

	gd.Grant("alice", "task.recover")
	denied, err := svc.RecoverTask(inventoryCase.ID, "task-3", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !denied.Denied || !strings.Contains(denied.Reason, "lease missing") {
		t.Fatalf("missing lease should deny recovery, got %+v", denied)
	}

	gd.PutLease(guard.Lease{Resource: "res-inventory-1", Holder: "alice", ExpiresAt: base.Add(-time.Minute)})
	denied, err = svc.RecoverTask(inventoryCase.ID, "task-3", "alice")
	if err != nil {
		t.Fatal(err)
	}
	if !denied.Denied || !strings.Contains(denied.Reason, "lease expired") {
		t.Fatalf("expired lease should deny recovery, got %+v", denied)
	}

	reviewCase, _ := registry.Get(inventoryCase.ID)
	if reviewCase.Tasks["task-3"].Status != domain.TaskOpen {
		t.Fatal("denied recovery must leave the task open")
	}
	last := reviewCase.History[len(reviewCase.History)-1]
	if last.Outcome != "denied" || last.Detail == "" {
		t.Fatalf("denial must be written as a traceable exec record: %+v", last)
	}
}

func TestAssignOwnerRequiresPermission(t *testing.T) {
	svc, registry, _, _, base := newHarness(t)
	svc.IngestAlerts(mock.Alerts(base))
	if _, _, err := svc.AssignOwner(registry.List()[0].ID, "mallory", "dispatcher"); err == nil {
		t.Fatal("owner assignment without permission must fail")
	}
}
