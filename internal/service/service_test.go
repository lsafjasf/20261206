package service

import (
	"errors"
	"testing"
	"time"

	"pendingq/internal/model"
	"pendingq/internal/store"
)

type fixture struct {
	svc   *Service
	clock *controllableClock
	dir   string
}

type controllableClock struct{ cur time.Time }

func (c *controllableClock) now() time.Time { return c.cur }

func newFixture(t *testing.T) *fixture {
	t.Helper()
	dir := t.TempDir()
	clock := &controllableClock{cur: time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)}
	st, err := store.New(dir)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := New(st, clock.now)
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{svc: svc, clock: clock, dir: dir}
}

func (f *fixture) seedTaskWithQuestions(t *testing.T, timeoutSec int, keys ...string) string {
	t.Helper()
	const taskID = "task-1"
	if _, err := f.svc.CreateTask(CreateTaskInput{ID: taskID, Title: "t", TimeoutSeconds: timeoutSec}); err != nil {
		t.Fatal(err)
	}
	questions := make([]PlanQuestionInput, 0, len(keys))
	for i, key := range keys {
		questions = append(questions, PlanQuestionInput{Key: key, Text: key, Tags: []string{key}})
		_ = i
	}
	if _, err := f.svc.AddPlan(AddPlanInput{TaskID: taskID, PlanID: "plan-1", Title: "p", Questions: questions}); err != nil {
		t.Fatal(err)
	}
	return taskID
}

func TestPendingQuestionsPersistAndNoReAskAfterAnswer(t *testing.T) {
	f := newFixture(t)
	taskID := f.seedTaskWithQuestions(t, 3600, "q1", "q2")

	queue, err := f.svc.PendingQueue(taskID)
	if err != nil || len(queue) != 2 {
		t.Fatalf("initial queue = %d, err = %v", len(queue), err)
	}

	// 用户暂离后再次拉取，问题原样保留而不是重新生成。
	queue2, _ := f.svc.PendingQueue(taskID)
	if len(queue2) != 2 || queue2[0].Question.ID != queue[0].Question.ID {
		t.Fatalf("question identity changed across pulls: %+v vs %+v", queue, queue2)
	}

	if _, err := f.svc.Intake(IntakeInput{
		TaskID:   taskID,
		Version:  1,
		Segments: []Segment{{SegmentID: "s1", Key: "q1", Caller: "user", Action: "answer", Value: "yes"}},
	}); err != nil {
		t.Fatal(err)
	}
	queue3, _ := f.svc.PendingQueue(taskID)
	if len(queue3) != 1 || queue3[0].Question.Key != "q2" {
		t.Fatalf("answered question must leave the queue: %+v", queue3)
	}
}

func TestTimeoutMarksExpiredButAnswerStillAcceptedAsLate(t *testing.T) {
	f := newFixture(t)
	taskID := f.seedTaskWithQuestions(t, 60, "q1")
	f.clock.cur = f.clock.cur.Add(61 * time.Second)

	queue, err := f.svc.PendingQueue(taskID)
	if err != nil || len(queue) != 1 || !queue[0].Late || queue[0].Question.Status != model.StatusExpired {
		t.Fatalf("expected one expired late item, got %+v err=%v", queue, err)
	}

	result, err := f.svc.Intake(IntakeInput{
		TaskID:   taskID,
		Version:  1,
		Segments: []Segment{{SegmentID: "s1", Key: "q1", Caller: "user", Action: "answer", Value: "late-yes"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	rcpt := result.Receipts[0]
	if !rcpt.Late || rcpt.Outcome != OutcomeAccepted {
		t.Fatalf("late answer should be accepted with late flag: %+v", rcpt)
	}
	qs, _ := f.svc.ListQuestions(taskID)
	if qs[0].Status != model.StatusAnswered || !qs[0].Answer.Late {
		t.Fatalf("question not answered late: %+v", qs[0])
	}
}

func TestStaleVersionRejected(t *testing.T) {
	f := newFixture(t)
	taskID := f.seedTaskWithQuestions(t, 3600, "q1")
	// 计划修订使版本从 v1 升到 v2。
	if _, err := f.svc.AddPlan(AddPlanInput{
		TaskID: taskID, PlanID: "plan-2", Title: "p2",
		Questions: []PlanQuestionInput{{Key: "q2", Text: "q2"}},
	}); err != nil {
		t.Fatal(err)
	}
	_, err := f.svc.Intake(IntakeInput{
		TaskID:   taskID,
		Version:  1,
		Segments: []Segment{{SegmentID: "s1", Key: "q1", Caller: "user", Action: "answer", Value: "x"}},
	})
	if !errors.Is(err, ErrVersionStale) {
		t.Fatalf("expected ErrVersionStale, got %v", err)
	}
}

func TestEvidenceReopensOnlyAffectedQuestionAndKeepsHistory(t *testing.T) {
	f := newFixture(t)
	taskID := f.seedTaskWithQuestions(t, 3600, "q1", "q2")
	if _, err := f.svc.Intake(IntakeInput{
		TaskID:  taskID,
		Version: 1,
		Segments: []Segment{
			{SegmentID: "s1", Key: "q1", Caller: "user", Action: "answer", Value: "v1"},
			{SegmentID: "s2", Key: "q2", Caller: "user", Action: "answer", Value: "v2"},
		},
	}); err != nil {
		t.Fatal(err)
	}

	ev, err := f.svc.ApplyEvidence(EvidenceInput{
		TaskID: taskID, EvidenceID: "ev-1", Key: "k1",
		TargetType: TargetQuestionKey, TargetValue: "q1",
		Summary: "new driver info", Version: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if ev.Version != 2 || len(ev.Matched) != 1 || !ev.Matched[0].Reopened {
		t.Fatalf("unexpected evidence result: %+v", ev)
	}
	qs, _ := f.svc.ListQuestions(taskID)
	var reopened, untouched *model.Question
	for i := range qs {
		switch qs[i].Key {
		case "q1":
			reopened = &qs[i]
		case "q2":
			untouched = &qs[i]
		}
	}
	if reopened.Status != model.StatusPending || reopened.Answer != nil || len(reopened.History) != 1 || reopened.History[0].Value != "v1" {
		t.Fatalf("reopened question wrong state: %+v", reopened)
	}
	if untouched.Status != model.StatusAnswered || untouched.Answer == nil || untouched.Answer.Value != "v2" {
		t.Fatalf("unaffected question must stay answered: %+v", untouched)
	}
	queue, _ := f.svc.PendingQueue(taskID)
	if len(queue) != 1 || queue[0].Question.Key != "q1" {
		t.Fatalf("only affected question re-enters queue: %+v", queue)
	}
}

func TestVagueAndConflictDiffsKeepScopeAndCallers(t *testing.T) {
	f := newFixture(t)
	taskID := f.seedTaskWithQuestions(t, 3600, "db", "region")
	result, err := f.svc.Intake(IntakeInput{
		TaskID:  taskID,
		Version: 1,
		Segments: []Segment{
			{SegmentID: "s-db", Key: "db", Caller: "alpha", Action: "answer", Value: "大概用 MySQL 吧，PostgreSQL 也行"},
			{SegmentID: "s-r1", Key: "region", Caller: "beta", Action: "answer", Value: "cn-east"},
			{SegmentID: "s-r2", Key: "region", Caller: "gamma", Action: "answer", Value: "cn-north"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Batch.Accepted != 1 || result.Batch.Competing != 2 {
		t.Fatalf("batch counts wrong: %+v", result.Batch)
	}
	if len(result.Diffs) != 2 {
		t.Fatalf("expected vague + conflict diffs, got %d", len(result.Diffs))
	}
	var vague, conflict *model.Divergence
	for i := range result.Diffs {
		switch result.Diffs[i].Kind {
		case DiffVague:
			vague = &result.Diffs[i]
		case DiffConflict:
			conflict = &result.Diffs[i]
		}
	}
	if vague == nil || vague.Status != DiffClarifying || vague.Callers[0] != "alpha" {
		t.Fatalf("vague diff wrong: %+v", vague)
	}
	if conflict == nil || len(conflict.Entries) != 2 || len(conflict.Values) != 2 {
		t.Fatalf("conflict diff wrong: %+v", conflict)
	}

	rcpt, q, err := f.svc.ResolveDiff(ResolveDiffInput{TaskID: taskID, DiffID: conflict.ID, Value: "cn-east", Caller: "human"})
	if err != nil {
		t.Fatal(err)
	}
	if rcpt.Outcome != OutcomeAccepted || q.Status != model.StatusAnswered {
		t.Fatalf("resolution failed: rcpt=%+v q=%+v", rcpt, q)
	}
	diffs, _ := f.svc.ListDiffs(taskID)
	for _, d := range diffs {
		if d.ID == conflict.ID && (d.Status != DiffResolved || d.ResolvedBy != "human" || len(d.Entries) != 2) {
			t.Fatalf("resolved diff must keep original entries: %+v", d)
		}
	}
}

func TestSkipRequiresReasonAndRejectedSegmentsDoNotMutateState(t *testing.T) {
	f := newFixture(t)
	taskID := f.seedTaskWithQuestions(t, 3600, "q1", "q2")
	result, err := f.svc.Intake(IntakeInput{
		TaskID:  taskID,
		Version: 1,
		Segments: []Segment{
			{SegmentID: "s1", Key: "q1", Caller: "ops", Action: "skip"},
			{SegmentID: "s2", Key: "missing", Caller: "ops", Action: "answer", Value: "x"},
			{SegmentID: "s3", Key: "q2", Caller: "ops", Action: "skip", Reason: "baseline"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Batch.Rejected != 2 || result.Batch.Accepted != 1 {
		t.Fatalf("unexpected counts: %+v", result.Batch)
	}
	qs, _ := f.svc.ListQuestions(taskID)
	if qs[0].Status != model.StatusPending || qs[1].Status != model.StatusSkipped {
		t.Fatalf("state mutated by rejected segment: %+v", qs)
	}
}

func TestStateReloadsFromJSONFiles(t *testing.T) {
	f := newFixture(t)
	taskID := f.seedTaskWithQuestions(t, 3600, "q1")
	if _, err := f.svc.Intake(IntakeInput{
		TaskID:   taskID,
		Version:  1,
		Segments: []Segment{{SegmentID: "s1", Key: "q1", Caller: "user", Action: "answer", Value: "yes"}},
	}); err != nil {
		t.Fatal(err)
	}
	st, err := store.New(f.dir)
	if err != nil {
		t.Fatal(err)
	}
	restarted, err := New(st, f.clock.now)
	if err != nil {
		t.Fatal(err)
	}
	queue, err := restarted.PendingQueue(taskID)
	if err != nil || len(queue) != 0 {
		t.Fatalf("reloaded state should retain answered question: %+v err=%v", queue, err)
	}
}
