package replan

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server, *Store) {
	t.Helper()
	st, err := OpenStore(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	az := NewPermissionStore()
	e := NewEngine(st, az, NewMockGateway())
	srv := NewServer(e)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return srv, ts, st
}

func TestHTTPLockDeleteAndCompensateFlow(t *testing.T) {
	_, ts, st := newTestServer(t)
	client := ts.Client()
	base := ts.URL

	v1 := &Plan{Version: "v1", Goal: Goal{Text: "补偿流程目标"}, Steps: []Step{
		{ID: "w1", Kind: StepWrite, Tool: "fs_write", Scope: "fs:write", Targets: []string{"/tmp/x.txt"}},
		{ID: "r1", Kind: StepRead, Tool: "fs_read", Scope: "fs:read", Targets: []string{"/tmp/c.json"}},
	}}
	create := doJSON(t, client, http.MethodPost, base+"/runs", map[string]any{"id": "admin-1", "plan": v1})
	if create.code != http.StatusCreated {
		t.Fatalf("create: %d %s", create.code, create.body)
	}
	// Grants come from the permission API.
	if r := doJSON(t, client, http.MethodPost, base+"/permissions/grant", map[string]string{"scope": "fs:write"}); r.code != 200 {
		t.Fatalf("grant fs:write: %d %s", r.code, r.body)
	}
	if r := doJSON(t, client, http.MethodPost, base+"/permissions/grant", map[string]string{"scope": "fs:read"}); r.code != 200 {
		t.Fatalf("grant fs:read: %d %s", r.code, r.body)
	}
	if r := doJSON(t, client, http.MethodPost, base+"/runs/admin-1/run", map[string]string{}); r.code != 200 {
		t.Fatalf("run: %d %s", r.code, r.body)
	}

	// Lock then delete with an empty body (DELETE has no JSON payload).
	lk := doJSON(t, client, http.MethodPost, base+"/runs/admin-1/locks", map[string]string{"step_id": "r1", "reason": "x"})
	if lk.code != http.StatusCreated {
		t.Fatalf("lock: %d %s", lk.code, lk.body)
	}
	del := doJSON(t, client, http.MethodDelete, base+"/runs/admin-1/locks/r1", nil)
	if del.code != http.StatusOK {
		t.Fatalf("delete lock (empty body) 应 200，得到 %d %s", del.code, del.body)
	}

	// Revoke write permission and revise away w1: rollback blocks on permission.
	if r := doJSON(t, client, http.MethodPost, base+"/permissions/revoke", map[string]string{"scope": "fs:write"}); r.code != 200 {
		t.Fatalf("revoke: %d", r.code)
	}
	v2 := &Plan{Version: "v2", Goal: Goal{Text: "新目标"}, Steps: []Step{
		{ID: "r1", Kind: StepRead, Tool: "fs_read", Scope: "fs:read", Targets: []string{"/tmp/c.json"}},
	}}
	rev := doJSON(t, client, http.MethodPost, base+"/runs/admin-1/revise", map[string]any{"plan": v2})
	if rev.code != http.StatusOK {
		t.Fatalf("revise: %d %s", rev.code, rev.body)
	}
	var snap Snapshot
	if err := json.Unmarshal(rev.body, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Status != "awaiting_permission" {
		t.Fatalf("应 awaiting_permission，得到 %s", snap.Status)
	}
	var rbID string
	for _, rb := range snap.RollbackPoints {
		if rb.StepID == "w1" {
			rbID = rb.ID
		}
	}
	if rbID == "" {
		t.Fatal("缺少 w1 回退点")
	}

	// Compensate with empty body while still denied: 403.
	denied := doJSON(t, client, http.MethodPost, base+"/runs/admin-1/rollbacks/"+rbID+"/compensate", nil)
	if denied.code != http.StatusForbidden {
		t.Fatalf("未授权补偿应 403，得到 %d %s", denied.code, denied.body)
	}
	// Grant then retry with an explicit operator body: 200 compensated.
	doJSON(t, client, http.MethodPost, base+"/permissions/grant", map[string]string{"scope": "fs:write", "operator": "admin"})
	ok := doJSON(t, client, http.MethodPost, base+"/runs/admin-1/rollbacks/"+rbID+"/compensate", map[string]string{"operator": "admin"})
	if ok.code != http.StatusOK {
		t.Fatalf("授权后补偿应 200，得到 %d %s", ok.code, ok.body)
	}
	var rb RollbackPoint
	if err := json.Unmarshal(ok.body, &rb); err != nil {
		t.Fatal(err)
	}
	if rb.Status != "compensated" {
		t.Errorf("回退点应为 compensated，得到 %s", rb.Status)
	}
	cp := st.LoadCheckpoint("admin-1")
	if cp.Nodes["w1"].State != NodeRevoked {
		t.Errorf("w1 应为 revoked，得到 %s", cp.Nodes["w1"].State)
	}
}
