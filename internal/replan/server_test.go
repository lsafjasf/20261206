package replan

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type httpResult struct {
	code int
	body []byte
	err  error
}

func doJSON(t *testing.T, client *http.Client, method, url string, payload any) httpResult {
	t.Helper()
	var reader io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return httpResult{err: err}
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	return httpResult{code: resp.StatusCode, body: body}
}

func waitGatewayEntered(t *testing.T, gw *ScriptedGateway, want string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		select {
		case id := <-gw.Entered:
			if id == want {
				return
			}
		case <-time.After(20 * time.Millisecond):
		}
	}
	t.Fatalf("等待网关进入步骤 %s 超时", want)
}

// TestHTTPEndToEndConflictReconciliation drives the real HTTP stack:
// concurrent /run blocked on the mock write, /revise mid-flight, lock
// dedup, stale result 409 and the on-disk deduplicated snapshot.
func TestHTTPEndToEndConflictReconciliation(t *testing.T) {
	dir := t.TempDir()
	st, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	az := NewPermissionStore()
	az.Seed(MockScopes...)
	gw := NewScriptedGateway()
	e := NewEngine(st, az, gw)
	srv := NewServer(e)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()
	client := ts.Client()
	base := ts.URL

	create := doJSON(t, client, http.MethodPost, base+"/runs", map[string]any{
		"id": "http-demo", "operator": "tester", "plan": MockPlanV1(),
	})
	if create.code != http.StatusCreated {
		t.Fatalf("创建 run 失败: %d %s", create.code, create.body)
	}
	// Same manual lock submitted twice over HTTP.
	for i := 0; i < 2; i++ {
		lk := doJSON(t, client, http.MethodPost, base+"/runs/http-demo/locks", map[string]string{
			"step_id": "read-lock", "reason": "人工锁定配置", "locked_by": "user-lin",
		})
		if lk.code != http.StatusCreated {
			t.Fatalf("加锁失败: %d %s", lk.code, lk.body)
		}
	}

	gw.Hold("w-old")
	runCh := make(chan httpResult, 1)
	go func() {
		runCh <- doJSON(t, client, http.MethodPost, base+"/runs/http-demo/run", map[string]string{"operator": "executor"})
	}()
	waitGatewayEntered(t, gw, "w-old")

	revise := doJSON(t, client, http.MethodPost, base+"/runs/http-demo/revise", map[string]any{
		"operator": "user-lin", "plan": MockPlanV2(),
	})
	if revise.code != http.StatusOK {
		t.Fatalf("revise 失败: %d %s", revise.code, revise.body)
	}
	var snap Snapshot
	if err := json.Unmarshal(revise.body, &snap); err != nil {
		t.Fatal(err)
	}
	if snap.Status != "reconciled" {
		t.Errorf("快照状态应为 reconciled，得到 %s（body=%s）", snap.Status, revise.body)
	}
	if len(snap.Locks) != 1 {
		t.Errorf("HTTP 重复加锁后快照应只有 1 条锁，得到 %d", len(snap.Locks))
	}
	var revokeRB string
	for _, d := range snap.Decisions {
		if d.StepID == "w-old" && d.Action == ActionRevoke {
			revokeRB = d.RollbackID
		}
	}
	if revokeRB == "" {
		t.Fatalf("w-old 决策应带回退点 id: %+v", snap.Decisions)
	}

	gw.Release("w-old")
	select {
	case runRes := <-runCh:
		if runRes.err != nil {
			t.Fatalf("run 请求错误: %v", runRes.err)
		}
		if runRes.code != http.StatusOK {
			t.Fatalf("run 应 200，得到 %d %s", runRes.code, runRes.body)
		}
	case <-time.After(15 * time.Second):
		t.Fatal("等待 /run 完成超时")
	}

	// Late old-version result is rejected as evidence (409) and writes nothing.
	stale := doJSON(t, client, http.MethodPost, base+"/runs/http-demo/results", map[string]string{
		"step_id": "w-down", "plan_version": "v1.0.0", "output": "late cache write",
	})
	if stale.code != http.StatusConflict {
		t.Errorf("迟到旧结果应返回 409，得到 %d %s", stale.code, stale.body)
	}
	if gw.CallCount("w-down") != 0 {
		t.Error("迟到结果不得触发 w-down 派发/写入")
	}

	// The snapshot JSON file exists on disk and is the deduped artifact.
	snapPath := filepath.Join(dir, "snapshots", snap.ID+".json")
	data, err := os.ReadFile(snapPath)
	if err != nil {
		t.Fatalf("读取快照文件失败: %v", err)
	}
	var disk Snapshot
	if err := json.Unmarshal(data, &disk); err != nil {
		t.Fatal(err)
	}
	if disk.RunID != "http-demo" || disk.Dedup.LocksAfter != 1 {
		t.Errorf("磁盘快照内容异常: run=%s dedup=%+v", disk.RunID, disk.Dedup)
	}

	// Evidence store contains the rejected late result.
	var lateEvidence int
	for _, ev := range st.EvidenceFor("http-demo") {
		if ev.Disposition == "evidence_only" && ev.Kind == "late_result" {
			lateEvidence++
		}
	}
	if lateEvidence < 1 {
		t.Error("迟到结果应作为 evidence_only 留存")
	}

	// The built-in mock scenario endpoint runs the barrier demo over HTTP.
	sc := doJSON(t, client, http.MethodPost, base+"/mock/scenario", nil)
	if sc.code != http.StatusOK {
		t.Fatalf("/mock/scenario 失败: %d %s", sc.code, sc.body)
	}
	var report ScenarioReport
	if err := json.Unmarshal(sc.body, &report); err != nil {
		t.Fatal(err)
	}
	if !report.WOldCompensated || report.LateResultsReject != 2 || report.ReadACalls != 1 {
		t.Errorf("mock 场景报告异常: %+v", report)
	}

	// Permission endpoints reflect live grants.
	perms := doJSON(t, client, http.MethodGet, base+"/permissions", nil)
	if perms.code != http.StatusOK || !bytes.Contains(perms.body, []byte(`"fs:write":true`)) {
		t.Errorf("权限快照应包含 fs:write=true: %d %s", perms.code, perms.body)
	}
	rev := doJSON(t, client, http.MethodPost, base+"/permissions/revoke", map[string]string{
		"scope": "fs:write", "operator": "tester",
	})
	if rev.code != http.StatusOK {
		t.Fatalf("撤销权限失败: %d %s", rev.code, rev.body)
	}

	// Unknown run is 404.
	missing := doJSON(t, client, http.MethodGet, base+"/runs/nope", nil)
	if missing.code != http.StatusNotFound {
		t.Errorf("未知 run 应 404，得到 %d", missing.code)
	}
}
