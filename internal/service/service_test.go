package service

import (
	"path/filepath"
	"testing"
	"time"

	"claim-timeline/internal/domain"
)

func testTime(t *testing.T, value string) *time.Time {
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatal(err)
	}
	return &parsed
}

func newTestService(t *testing.T) (*Service, *time.Time) {
	t.Helper()
	now := time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC)
	serviceAPI, err := New(filepath.Join(t.TempDir(), "claims.json"), func() time.Time { return now })
	if err != nil {
		t.Fatal(err)
	}
	return serviceAPI, &now
}

func baseRecord(t *testing.T, eventTime *time.Time, conclusion string) domain.RecordInput {
	return domain.RecordInput{
		RecordID:   "rec-" + conclusion,
		Source:     "source-" + conclusion,
		Subject:    domain.Subject{ID: "subject-1", DisplayName: "华新公司"},
		EventType:  "service_outage",
		Location:   "华东一区",
		EventTime:  eventTime,
		ClaimText:  "华新公司华东一区服务中断",
		Conclusion: conclusion,
		RawText:    "原始报道 " + conclusion,
	}
}

func TestIngestKeepsConflictingTimelineVersionsAndRawText(t *testing.T) {
	serviceAPI, _ := newTestService(t)
	first := baseRecord(t, testTime(t, "2026-12-01T01:00:00Z"), "early")
	second := baseRecord(t, testTime(t, "2026-12-01T02:00:00Z"), "late")
	second.RecordID = "rec-late"

	firstClaim, _, err := serviceAPI.Ingest(first, "first source")
	if err != nil {
		t.Fatal(err)
	}
	secondClaim, _, err := serviceAPI.Ingest(second, "later source")
	if err != nil {
		t.Fatal(err)
	}

	if firstClaim.ID != secondClaim.ID {
		t.Fatalf("same claim was split into %s and %s", firstClaim.ID, secondClaim.ID)
	}
	if len(secondClaim.TimelineVersions) != 2 {
		t.Fatalf("expected two timeline versions, got %d", len(secondClaim.TimelineVersions))
	}
	if len(secondClaim.Evidence) != 2 || secondClaim.Evidence[0].RawText == "" || secondClaim.Evidence[1].RawText == "" {
		t.Fatal("conflicting original records were not both retained")
	}
	if !hasConflict(secondClaim.Conflicts, "TIMELINE_MISMATCH") || !hasConflict(secondClaim.Conflicts, "CONCLUSION_MISMATCH") {
		t.Fatalf("expected timeline and conclusion conflicts, got %#v", secondClaim.Conflicts)
	}
}

func TestSameDisplayNameDifferentSubjectIDDoesNotCluster(t *testing.T) {
	serviceAPI, _ := newTestService(t)
	first := baseRecord(t, testTime(t, "2026-12-01T01:00:00Z"), "same")
	second := baseRecord(t, testTime(t, "2026-12-01T01:00:00Z"), "same")
	second.RecordID = "rec-other-subject"
	second.Source = "other-source"
	second.Subject.ID = "subject-2"

	firstClaim, _, err := serviceAPI.Ingest(first, "first subject")
	if err != nil {
		t.Fatal(err)
	}
	secondClaim, _, err := serviceAPI.Ingest(second, "different subject")
	if err != nil {
		t.Fatal(err)
	}
	if firstClaim.ID == secondClaim.ID {
		t.Fatalf("same-name subjects were incorrectly clustered into %s", firstClaim.ID)
	}
	snapshot := serviceAPI.Snapshot()
	if len(snapshot.CrossClaimDiagnostics) != 1 || snapshot.CrossClaimDiagnostics[0].Code != "SAME_NAME_DIFFERENT_SUBJECT" {
		t.Fatalf("expected a same-name cross-claim diagnostic, got %#v", snapshot.CrossClaimDiagnostics)
	}
}

func TestNewEvidenceReopensConfirmedClaimWithoutReplacingReview(t *testing.T) {
	serviceAPI, now := newTestService(t)
	first := baseRecord(t, testTime(t, "2026-12-01T01:00:00Z"), "confirmed-view")
	claim, _, err := serviceAPI.Ingest(first, "initial evidence")
	if err != nil {
		t.Fatal(err)
	}
	confirmed, _, err := serviceAPI.Confirm(ConfirmRequest{
		ClaimID:    claim.ID,
		Actor:      "analyst-1",
		Conclusion: "人工确认：09:00 事件成立",
		Reason:     "reviewed initial source",
	})
	if err != nil {
		t.Fatal(err)
	}

	*now = now.Add(time.Minute)
	second := baseRecord(t, testTime(t, "2026-12-01T02:00:00Z"), "new-view")
	second.RecordID = "rec-new"
	second.Source = "new-source"
	reopened, operation, err := serviceAPI.Ingest(second, "new conflicting evidence")
	if err != nil {
		t.Fatal(err)
	}

	if reopened.Status != domain.StatusReopened {
		t.Fatalf("expected reopened status, got %s", reopened.Status)
	}
	if reopened.Review == nil || reopened.Review.Conclusion != confirmed.Review.Conclusion {
		t.Fatal("human conclusion was overwritten or removed")
	}
	if len(serviceAPI.Snapshot().Reviews) != 1 || serviceAPI.Snapshot().Reviews[0].Conclusion != confirmed.Review.Conclusion {
		t.Fatal("the review history did not retain the original human conclusion")
	}
	if reopened.Review.SupersededAt == nil {
		t.Fatal("expected the preserved review to be marked superseded")
	}
	if operation.Action != "ingest.reopen" || operation.Before == nil {
		t.Fatalf("reopen operation did not preserve the old value: %#v", operation)
	}
}

func TestNonConflictingNewEvidenceStillReopensConfirmedClaim(t *testing.T) {
	serviceAPI, now := newTestService(t)
	first := baseRecord(t, testTime(t, "2026-12-01T01:00:00Z"), "same-conclusion")
	first.RecordID = "rec-first"
	claim, _, err := serviceAPI.Ingest(first, "initial evidence")
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := serviceAPI.Confirm(ConfirmRequest{
		ClaimID:    claim.ID,
		Actor:      "analyst-1",
		Conclusion: "人工确认结论",
	}); err != nil {
		t.Fatal(err)
	}

	*now = now.Add(time.Minute)
	second := baseRecord(t, testTime(t, "2026-12-01T01:00:00Z"), "same-conclusion")
	second.RecordID = "rec-second"
	second.Source = "corroborating-source"
	reopened, operation, err := serviceAPI.Ingest(second, "corroborating evidence")
	if err != nil {
		t.Fatal(err)
	}

	if reopened.Status != domain.StatusReopened {
		t.Fatalf("expected reopened status, got %s", reopened.Status)
	}
	if reopened.Review == nil || reopened.Review.Conclusion != "人工确认结论" {
		t.Fatal("human conclusion was overwritten or removed")
	}
	if operation.Action != "ingest.reopen" {
		t.Fatalf("expected ingest.reopen operation, got %s", operation.Action)
	}
}

func TestPersistenceReloadsClaimsAndOperations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "claims.json")
	serviceAPI, err := New(path, func() time.Time { return time.Date(2026, 12, 6, 8, 0, 0, 0, time.UTC) })
	if err != nil {
		t.Fatal(err)
	}
	record := baseRecord(t, testTime(t, "2026-12-01T01:00:00Z"), "persisted")
	claim, _, err := serviceAPI.Ingest(record, "persist first record")
	if err != nil {
		t.Fatal(err)
	}

	reloaded, err := New(path, time.Now)
	if err != nil {
		t.Fatal(err)
	}
	reloadedClaim, ok := reloaded.GetClaim(claim.ID)
	if !ok {
		t.Fatal("reloaded store did not contain the claim")
	}
	if len(reloadedClaim.Evidence) != 1 || reloadedClaim.Evidence[0].RawText != record.RawText {
		t.Fatal("reloaded evidence did not preserve the original raw text")
	}
	if len(reloaded.Snapshot().Operations) != 1 {
		t.Fatal("reloaded store did not preserve the operation history")
	}
}

func TestMergeRejectsDifferentTimelineVersionAndSplitKeepsOldSnapshot(t *testing.T) {
	serviceAPI, _ := newTestService(t)
	first := baseRecord(t, testTime(t, "2026-12-01T01:00:00Z"), "one")
	firstClaim, _, err := serviceAPI.Ingest(first, "first")
	if err != nil {
		t.Fatal(err)
	}
	second := baseRecord(t, testTime(t, "2026-12-01T01:00:00Z"), "two")
	second.RecordID = "rec-two"
	second.Source = "source-two"
	second.ClaimText = "另一条可人工归并的服务中断主张"
	secondClaim, _, err := serviceAPI.Ingest(second, "second")
	if err != nil {
		t.Fatal(err)
	}

	_, _, err = serviceAPI.Merge(MergeRequest{
		TargetClaimID: firstClaim.ID,
		SourceClaimID: secondClaim.ID,
		Actor:         "analyst-1",
		EvidenceIDs:   []string{"rec-two"},
	})
	if err != nil {
		t.Fatalf("same timeline version should merge: %v", err)
	}

	third := baseRecord(t, testTime(t, "2026-12-01T02:00:00Z"), "three")
	third.RecordID = "rec-three"
	third.Source = "source-three"
	third.ClaimText = "另一条时间错位主张"
	thirdClaim, _, err := serviceAPI.Ingest(third, "third")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = serviceAPI.Merge(MergeRequest{
		TargetClaimID: firstClaim.ID,
		SourceClaimID: thirdClaim.ID,
		Actor:         "analyst-1",
	})
	if err == nil {
		t.Fatal("merge across different event-time versions was allowed")
	}

	splitClaims, splitOperation, err := serviceAPI.Split(SplitRequest{
		ClaimID: firstClaim.ID,
		Actor:   "analyst-2",
		Reason:  "separate wording variants",
		Groups: [][]string{
			{"rec-one"},
			{"rec-two"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(splitClaims) != 2 || splitOperation.Before == nil {
		t.Fatal("split did not create two claims or did not retain the old value")
	}
}

func hasConflict(conflicts []domain.Conflict, code string) bool {
	for _, conflict := range conflicts {
		if conflict.Code == code {
			return true
		}
	}
	return false
}
