package service

import (
	"testing"
	"time"

	"spreadsheetaudit/internal/archive"
	"spreadsheetaudit/internal/engine"
	"spreadsheetaudit/internal/model"
)

func testWorkbookRequest() CreateWorkbookRequest {
	binding := &model.SourceBinding{SourceID: "s1", Locator: "orders.csv"}
	return CreateWorkbookRequest{
		Name: "quarterly orders",
		Sheets: []SheetInput{{
			Name: "Data", Cells: []SheetCellInput{
				{Ref: "A1", Value: model.Number(1), Source: binding},
				{Ref: "A2", Value: model.Number(2), Source: binding},
				{Ref: "A3", Value: model.Number(3), Source: binding},
				{Ref: "B1", Formula: "=SUM(Data!A1:A3)"},
			},
		}},
		Aggregations: []model.Aggregation{{
			ID: "total", Label: "Total", Formula: "=SUM(Data!A1:A3)+Data!B1",
		}},
		Sources: []model.Source{{
			ID: "s1", URI: "file:///orders.csv", Revision: "rev-1", Checksum: "sha256:abc",
		}},
	}
}

func TestVersionedQueryArchiveAndReplay(t *testing.T) {
	clock := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	svc, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc.SetClock(func() time.Time { return clock })
	created, apiErr := svc.CreateWorkbook(testWorkbookRequest())
	if apiErr != nil {
		t.Fatalf("create: %v", apiErr)
	}
	workbookID := created.Workbook.ID
	if created.Version.ID != "v1" {
		t.Fatalf("version=%+v", created.Version)
	}

	first, apiErr := svc.Query(workbookID, QueryRequest{Question: "total?", Target: "total"})
	if apiErr != nil {
		t.Fatalf("query: %v", apiErr)
	}
	if first.Answer.String() != "12" {
		t.Fatalf("answer=%s", first.Answer)
	}
	if len(first.Rows) != 3 {
		t.Fatalf("rows=%v", first.Rows)
	}
	if !first.LeaseCheck.OK {
		t.Fatalf("lease=%+v", first.LeaseCheck)
	}
	if len(first.Provenance) != 1 || !first.Provenance[0].OK {
		t.Fatalf("provenance=%+v", first.Provenance)
	}
	replay, apiErr := svc.ReplayByID(first.QueryID)
	if apiErr != nil || !replay.OK {
		t.Fatalf("replay: err=%v result=%+v", apiErr, replay)
	}

	formula := "=SUM(Data!A1:A3)*2"
	five := model.Number(5)
	update, apiErr := svc.UpdateWorkbook(workbookID, UpdateRequest{
		Reason: "source refresh", Changes: []engine.Edit{
			{Ref: "Data!A2", Value: &five},
			{Ref: "Data!B1", Formula: &formula},
		},
	})
	if apiErr != nil {
		t.Fatalf("update: %v", apiErr)
	}
	if update.Version.ID != "v2" || update.Diff.IsEmpty() {
		t.Fatalf("update=%+v", update)
	}
	if len(update.FormulaDiff) != 1 {
		t.Fatalf("formula diff=%+v", update.FormulaDiff)
	}
	if len(update.Recalculated) != 1 || update.Recalculated[0] != "Data!B1" {
		t.Fatalf("recalc=%v", update.Recalculated)
	}

	second, apiErr := svc.Query(workbookID, QueryRequest{Target: "total", VersionID: "v2"})
	if apiErr != nil {
		t.Fatalf("query v2: %v", apiErr)
	}
	if second.Answer.String() != "27" {
		t.Fatalf("v2 answer=%s", second.Answer)
	}
	replay2, apiErr := svc.ReplayByID(second.QueryID)
	if apiErr != nil || !replay2.OK || len(replay2.FormulaDiffs) != 1 {
		t.Fatalf("v2 replay: err=%v result=%+v", apiErr, replay2)
	}

	override := model.Number(100)
	overridden, apiErr := svc.SetOverride(workbookID, OverrideRequest{Ref: "Data!B1", Value: &override, Actor: "reviewer"})
	if apiErr != nil {
		t.Fatalf("override: %v", apiErr)
	}
	if overridden.Version.ID != "v3" {
		t.Fatalf("override version=%s", overridden.Version.ID)
	}
	value, apiErr := svc.Query(workbookID, QueryRequest{Target: "total", VersionID: "v3"})
	if apiErr != nil {
		t.Fatalf("query v3: %v", apiErr)
	}
	if value.Answer.String() != "109" {
		t.Fatalf("override answer=%s", value.Answer)
	}

	ten := model.Number(10)
	after, apiErr := svc.UpdateWorkbook(workbookID, UpdateRequest{
		Reason: "source refresh", Changes: []engine.Edit{{Ref: "Data!A1", Value: &ten}},
	})
	if apiErr != nil {
		t.Fatalf("update after override: %v", apiErr)
	}
	if !contains(after.Protected, "Data!B1") {
		t.Fatalf("protected=%v", after.Protected)
	}
	version, apiErr := svc.GetVersion(workbookID, "v4")
	if apiErr != nil {
		t.Fatalf("get v4: %v", apiErr)
	}
	if version.Data.Cells["Data!B1"].Effective().String() != "100" {
		t.Fatalf("override was overwritten: %+v", version.Data.Cells["Data!B1"])
	}
	replay3, apiErr := svc.ReplayByID(value.QueryID)
	if apiErr != nil || !replay3.OK {
		t.Fatalf("override replay: err=%v result=%+v", apiErr, replay3)
	}
}

func TestExpiredLeaseIsRejected(t *testing.T) {
	clock := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	svc, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	svc.SetClock(func() time.Time { return clock })
	created, apiErr := svc.CreateWorkbook(testWorkbookRequest())
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	lease, apiErr := svc.CreateLease(LeaseRequest{
		WorkbookID: created.Workbook.ID, VersionID: "v1", Owner: "tester", TTLSeconds: 1,
	})
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	clock = clock.Add(2 * time.Second)
	_, apiErr = svc.Query(created.Workbook.ID, QueryRequest{
		Target: "total", LeaseID: lease.ID, Owner: "tester",
	})
	if apiErr == nil || apiErr.Status != 410 {
		t.Fatalf("expected expired lease error, got %+v", apiErr)
	}
}

func TestReplayDetectsTampering(t *testing.T) {
	svc, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	created, apiErr := svc.CreateWorkbook(testWorkbookRequest())
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	query, apiErr := svc.Query(created.Workbook.ID, QueryRequest{Target: "total"})
	if apiErr != nil {
		t.Fatal(apiErr)
	}
	tampered := query.QueryRecord
	tampered.Snapshot.Cells["Data!A1"] = model.Cell{Ref: "Data!A1", Value: model.Number(99)}
	result := archive.Replay(&tampered)
	if result.OK {
		t.Fatalf("tampered replay passed: %+v", result.Checks)
	}
}

func contains(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}
