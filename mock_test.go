package vswitch

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestComparePreservesScopeStatusAndCaller(t *testing.T) {
	m := NewMockProvider(DefaultVersions())
	report, err := m.Compare(context.Background(), "auditor-1", "hello brave world", "v1", "v2")
	if err != nil {
		t.Fatal(err)
	}
	if report.Caller != "auditor-1" {
		t.Fatalf("caller not preserved: %q", report.Caller)
	}
	if report.Status != "completed" || report.StatusA != "ok" || report.StatusB != "ok" {
		t.Fatalf("statuses wrong: %+v", report)
	}
	if report.Scope.ChunksA != 3 || report.Scope.ChunksB != 3 {
		t.Fatalf("chunk counts wrong: %+v", report.Scope)
	}
	if len(report.Scope.DiffChunkIdx) != 3 {
		t.Fatalf("every chunk should differ across versions: %v", report.Scope.DiffChunkIdx)
	}
	fields := strings.Join(report.Scope.FieldsOnlyInB, ",")
	if !strings.Contains(fields, "usage") || !strings.Contains(fields, "trace_id") {
		t.Fatalf("fields only in v2 not reported: %v", report.Scope.FieldsOnlyInB)
	}
}

func TestCompareUnknownVersionMarksPartial(t *testing.T) {
	m := NewMockProvider(DefaultVersions())
	report, err := m.Compare(context.Background(), "auditor-2", "hi", "v1", "v9")
	if err != nil {
		t.Fatal(err)
	}
	if report.Status != "partial" || !strings.HasPrefix(report.StatusB, "error:") {
		t.Fatalf("unknown version should mark partial: %+v", report)
	}
}

func newTestServer(t *testing.T) (*httptest.Server, string) {
	t.Helper()
	reg, _ := NewRegistry(DefaultVersions())
	dir := t.TempDir()
	store, _ := NewStore(dir)
	engine := NewEngine(reg, store)
	mock := NewMockProvider(DefaultVersions())
	ts := httptest.NewServer(NewServer(engine, mock, store))
	t.Cleanup(ts.Close)
	return ts, dir
}

func TestStreamEndpointServesSSE(t *testing.T) {
	ts, _ := newTestServer(t)
	resp, err := http.Get(ts.URL + "/mock/stream?version=v2&prompt=alpha%20beta")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type = %q", ct)
	}
	var body strings.Builder
	buf := make([]byte, 4096)
	for {
		n, err := resp.Body.Read(buf)
		body.Write(buf[:n])
		if err != nil {
			break
		}
	}
	out := body.String()
	if !strings.Contains(out, "data: ") || !strings.Contains(out, `"trace_id"`) {
		t.Fatalf("SSE stream missing v2 fields: %q", out)
	}
}

func TestCompareEndpointPersistsReport(t *testing.T) {
	ts, dir := newTestServer(t)
	resp, err := http.Post(ts.URL+"/compare", "application/json",
		strings.NewReader(`{"caller":"svc-a","prompt":"one two","version_a":"v1","version_b":"v2"}`))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var report DiffReport
	if err := json.NewDecoder(resp.Body).Decode(&report); err != nil {
		t.Fatal(err)
	}
	if report.Caller != "svc-a" {
		t.Fatalf("caller lost: %+v", report)
	}
	if _, err := os.Stat(filepath.Join(dir, "compare", report.ID+".json")); err != nil {
		t.Fatalf("report not persisted: %v", err)
	}
}
