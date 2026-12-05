package service

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"spreadsheetaudit/internal/archive"
)

func TestHTTPCreateQueryReplay(t *testing.T) {
	svc, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(svc.Handler())
	defer server.Close()

	body, _ := json.Marshal(testWorkbookRequest())
	resp, err := http.Post(server.URL+"/api/workbooks", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create status=%d body=%s", resp.StatusCode, readBody(t, resp))
	}
	var created CreateWorkbookResponse
	decodeResponse(t, resp, &created)
	if created.Workbook.ID == "" {
		t.Fatal("missing workbook id")
	}

	queryBody, _ := json.Marshal(QueryRequest{Question: "total?", Target: "total"})
	resp2, err := http.Post(server.URL+"/api/workbooks/"+created.Workbook.ID+"/queries", "application/json", bytes.NewReader(queryBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp2.Body.Close()
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("query status=%d body=%s", resp2.StatusCode, readBody(t, resp2))
	}
	var query QueryResponse
	decodeResponse(t, resp2, &query)
	if query.QueryID == "" || !query.LeaseCheck.OK {
		t.Fatalf("query response=%+v", query)
	}

	replayBody, _ := json.Marshal(ReplayRequest{QueryID: query.QueryID})
	resp3, err := http.Post(server.URL+"/api/replay", "application/json", bytes.NewReader(replayBody))
	if err != nil {
		t.Fatal(err)
	}
	defer resp3.Body.Close()
	if resp3.StatusCode != http.StatusOK {
		t.Fatalf("replay status=%d body=%s", resp3.StatusCode, readBody(t, resp3))
	}
	var replay archive.ReplayResult
	decodeResponse(t, resp3, &replay)
	if !replay.OK || len(replay.Checks) < 10 {
		t.Fatalf("replay=%+v", replay)
	}
}

func readBody(t *testing.T, resp *http.Response) string {
	t.Helper()
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func decodeResponse(t *testing.T, resp *http.Response, dst any) {
	t.Helper()
	if err := json.NewDecoder(resp.Body).Decode(dst); err != nil {
		t.Fatal(err)
	}
}
