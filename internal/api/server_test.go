package api_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"budgetguard/internal/api"
	"budgetguard/internal/budget"
	"budgetguard/internal/mocktool"
)

func newTestServer(t *testing.T) (string, string, *mocktool.Provider) {
	t.Helper()
	dir := t.TempDir()
	store, err := budget.NewStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	provider := mocktool.New(mocktool.FastConfig())
	guard := budget.NewGuard(store, provider)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	ts := httptest.NewServer(api.NewServer(guard, provider, logger))
	t.Cleanup(ts.Close)
	return ts.URL, dir, provider
}

// TestHTTPEndToEndBudgetFlow 覆盖 HTTP 层的完整预算生命周期：
// 累计 -> 触顶 403 -> 绕过拦截 -> 记录含剩余额度与暂停入口 ->
// 暂停/恢复粘性 -> 版本绑定放行与追加 -> 收尾终态 -> JSON 制品落盘。
func TestHTTPEndToEndBudgetFlow(t *testing.T) {
	base, dataDir, provider := newTestServer(t)

	if code, m := doJSON(t, "GET", base+"/healthz", nil); code != 200 || m["status"] != "ok" {
		t.Fatalf("healthz 异常: %d %v", code, m)
	}
	if code, m := doJSON(t, "GET", base+"/", nil); code != 200 || len(m["endpoints"].([]any)) < 10 {
		t.Fatalf("根信息异常: %d %v", code, m)
	}
	if code, m := doJSON(t, "GET", base+"/api/v1/mock/tools", nil); code != 200 || len(m["tools"].([]any)) != 4 {
		t.Fatalf("mock 工具目录异常: %d %v", code, m)
	}

	code, created := doJSON(t, "POST", base+"/api/v1/tasks", map[string]any{
		"name":   "api-flow",
		"budget": map[string]any{"maxTokens": 500, "maxDurationMs": 60000, "maxToolCalls": 20},
	})
	if code != 201 {
		t.Fatalf("创建任务应 201, got %d %v", code, created)
	}
	taskID := asString(t, created["id"], "task.id")

	code, listResp := doJSON(t, "GET", base+"/api/v1/tasks", nil)
	if code != 200 || asInt64(t, listResp["count"], "taskList.count") < 1 {
		t.Fatalf("任务列表应包含刚创建的任务: %d %v", code, listResp)
	}
	foundInList := false
	for _, item := range listResp["tasks"].([]any) {
		if asString(t, asMap(t, item, "task item")["id"], "task.id") == taskID {
			foundInList = true
		}
	}
	if !foundInList {
		t.Fatalf("任务列表中找不到 %s", taskID)
	}

	code, subResp := doJSON(t, "POST", base+"/api/v1/tasks/"+taskID+"/subtasks", map[string]any{"name": "s1"})
	if code != 201 {
		t.Fatalf("创建子任务应 201, got %d %v", code, subResp)
	}
	subMap := asMap(t, subResp["subtask"], "subtask")
	subID := asString(t, subMap["id"], "subtask.id")
	invokeURL := base + "/api/v1/tasks/" + taskID + "/subtasks/" + subID + "/invoke"

	// 零成本探针与两次慢响应（240 + 250 Token）正常累计。
	if code, m := doJSON(t, "POST", invokeURL, map[string]any{"tool": "mock.readonly_probe", "requestId": "probe-1"}); code != 200 || m["allowed"] != true {
		t.Fatalf("探针调用应成功: %d %v", code, m)
	}
	if code, m := doJSON(t, "POST", invokeURL, map[string]any{"tool": "mock.slow_echo", "requestId": "slow-1"}); code != 200 || m["allowed"] != true {
		t.Fatalf("slow-1 应成功: %d %v", code, m)
	}
	if code, m := doJSON(t, "POST", invokeURL, map[string]any{"tool": "mock.slow_echo", "requestId": "slow-2"}); code != 200 || m["allowed"] != true {
		t.Fatalf("slow-2 应成功: %d %v", code, m)
	}

	// 第三次慢响应预估 250 > 剩余 10：403 + 校验记录 + 超额来源。
	code, capDenied := doJSON(t, "POST", invokeURL, map[string]any{"tool": "mock.slow_echo", "requestId": "slow-3"})
	if code != 403 || capDenied["allowed"] != false {
		t.Fatalf("触顶调用应 403 allowed=false, got %d %v", code, capDenied)
	}
	capCheck := asMap(t, capDenied["check"], "check")
	if capCheck["code"] != budget.CodeTokenExceeded {
		t.Fatalf("拒绝码应为 token_budget_exceeded, got %v", capCheck["code"])
	}
	capPause := asMap(t, capCheck["pause"], "check.pause")
	if path := asString(t, capPause["path"], "pause.path"); !strings.Contains(path, taskID) {
		t.Fatalf("校验记录暂停入口应包含任务 ID: %v", capPause)
	}
	capOverrun := asMap(t, capDenied["overrun"], "overrun")
	capOverrunID := asInt64(t, capOverrun["id"], "overrun.id")
	if capOverrun["kind"] != budget.OverrunBudgetDenial {
		t.Fatalf("超额来源类型错误: %v", capOverrun["kind"])
	}
	if capOverrunID <= 0 {
		t.Fatalf("触顶超额来源 ID 应为正数: %d", capOverrunID)
	}

	// 上限后智能体继续调用高成本工具：finalization_only + bypass_attempt。
	code, rogueDenied := doJSON(t, "POST", invokeURL, map[string]any{
		"tool": "mock.expensive_generate", "requestId": "rogue-1",
	})
	if code != 403 {
		t.Fatalf("绕过调用应 403, got %d %v", code, rogueDenied)
	}
	rogueCheck := asMap(t, rogueDenied["check"], "rogue.check")
	if rogueCheck["code"] != budget.CodeFinalizationOnly {
		t.Fatalf("应为 finalization_only, got %v", rogueCheck["code"])
	}
	rogueOverrun := asMap(t, rogueDenied["overrun"], "rogue.overrun")
	rogueOverrunID := asInt64(t, rogueOverrun["id"], "rogue.overrun.id")
	if rogueOverrun["kind"] != budget.OverrunBypassAttempt {
		t.Fatalf("应为 bypass_attempt, got %v", rogueOverrun["kind"])
	}

	// 记录接口：校验/回传均携带剩余额度与暂停入口。
	code, records := doJSON(t, "GET", base+"/api/v1/tasks/"+taskID+"/records?kind=all", nil)
	if code != 200 {
		t.Fatalf("records 应 200, got %d", code)
	}
	if asInt64(t, records["checkCount"], "checkCount") < 5 || asInt64(t, records["callbackCount"], "callbackCount") < 3 {
		t.Fatalf("记录数量异常: checks=%v callbacks=%v", records["checkCount"], records["callbackCount"])
	}

	code, overList := doJSON(t, "GET", base+"/api/v1/overruns?taskId="+taskID, nil)
	if code != 200 || asInt64(t, overList["count"], "overrun.count") != 2 {
		t.Fatalf("超额来源应为 2 条, got %d %v", code, overList)
	}
	code, snapList := doJSON(t, "GET", base+"/api/v1/snapshots?taskId="+taskID, nil)
	if code != 200 || asInt64(t, snapList["count"], "snapshot.count") < 3 {
		t.Fatalf("快照应持久化且非空: %d %v", code, snapList)
	}
	code, apprList := doJSON(t, "GET", base+"/api/v1/approvals?taskId="+taskID, nil)
	if code != 200 || asInt64(t, apprList["count"], "approval.count") != 0 {
		t.Fatalf("此时应尚无人工记录: %d %v", code, apprList)
	}

	// 暂停入口：暂停后调用被 task_paused 拒绝；恢复后保持 exhausted 粘性。
	code, paused := doJSON(t, "POST", base+"/api/v1/tasks/"+taskID+"/pause", map[string]any{"reason": "api 暂停"})
	if code != 200 || asString(t, paused["state"], "paused.state") != string(budget.StatePaused) {
		t.Fatalf("暂停应 200 paused: %d %v", code, paused)
	}
	code, pausedCall := doJSON(t, "POST", invokeURL, map[string]any{"tool": "mock.readonly_probe", "requestId": "paused-probe"})
	if code != 403 || asMap(t, pausedCall["check"], "check")["code"] != budget.CodeTaskPaused {
		t.Fatalf("暂停期间应 task_paused: %d %v", code, pausedCall)
	}
	code, resumed := doJSON(t, "POST", base+"/api/v1/tasks/"+taskID+"/resume", map[string]any{"reason": "恢复"})
	if code != 200 || asString(t, resumed["state"], "resumed.state") != string(budget.StateExhausted) {
		t.Fatalf("恢复后应保持 exhausted: %d %v", code, resumed)
	}

	// 人工放行：过期版本 409 且留 rejected；最新版本成功并生成 waiver。
	code, staleRelease := doJSON(t, "POST", base+"/api/v1/tasks/"+taskID+"/release", map[string]any{
		"expectedVersion": 1, "overrunId": rogueOverrunID, "approver": "qa", "reason": "过期",
	})
	if code != 409 || errorCode(staleRelease) != budget.CodeVersionConflict {
		t.Fatalf("过期放行应 409 version_conflict: %d %v", code, staleRelease)
	}
	if asMap(t, staleRelease["approval"], "approval")["bindingMatch"] != false {
		t.Fatalf("过期放行记录应 bindingMatch=false: %v", staleRelease["approval"])
	}

	_, taskNow := doJSON(t, "GET", base+"/api/v1/tasks/"+taskID, nil)
	currentVersion := asInt64(t, taskNow["version"], "task.version")
	code, released := doJSON(t, "POST", base+"/api/v1/tasks/"+taskID+"/release", map[string]any{
		"expectedVersion": currentVersion, "overrunId": rogueOverrunID,
		"approver": "ops-lin", "reason": "HTTP 流程单次放行 rogue-1",
	})
	if code != 200 {
		t.Fatalf("正确放行应 200: %d %v", code, released)
	}
	waiver := asMap(t, released["waiver"], "waiver")
	waiverID := asString(t, waiver["id"], "waiver.id")
	if asString(t, waiver["requestId"], "waiver.requestId") != "rogue-1" {
		t.Fatalf("waiver 应绑定原拒绝 requestId: %v", waiver)
	}

	// 用 waiver + 原 requestId 重试，调用真实执行并产生 waiver_overshoot。
	code, retried := doJSON(t, "POST", invokeURL, map[string]any{
		"tool": "mock.expensive_generate", "requestId": "rogue-1", "waiverId": waiverID,
	})
	if code != 200 || retried["allowed"] != true {
		t.Fatalf("放行重试应成功: %d %v", code, retried)
	}
	retriedCB := asMap(t, retried["callback"], "callback")
	if asString(t, retriedCB["waiverId"], "callback.waiverId") != waiverID {
		t.Fatalf("回传应携带 waiverId: %v", retriedCB)
	}
	code, overList2 := doJSON(t, "GET", base+"/api/v1/overruns?taskId="+taskID, nil)
	if code != 200 || asInt64(t, overList2["count"], "overrun.count") != 3 {
		t.Fatalf("放行后应有 3 条超额来源: %d %v", code, overList2)
	}
	var sawWaiverOvershoot bool
	for _, item := range overList2["items"].([]any) {
		o := asMap(t, item, "overrun item")
		if o["kind"] == budget.OverrunWaiverOvershoot && asInt64(t, o["excess"], "excess") > 0 {
			sawWaiverOvershoot = true
		}
	}
	if !sawWaiverOvershoot {
		t.Fatal("应存在 excess>0 的 waiver_overshoot 记录")
	}

	// 人工追加预算：过期版本拒绝；最新版本成功并恢复 active。
	code, staleTopup := doJSON(t, "POST", base+"/api/v1/tasks/"+taskID+"/topup", map[string]any{
		"expectedVersion": 1, "add": map[string]any{"maxTokens": 10000}, "approver": "qa",
	})
	if code != 409 || errorCode(staleTopup) != budget.CodeVersionConflict {
		t.Fatalf("过期追加应 409: %d %v", code, staleTopup)
	}
	_, taskNow = doJSON(t, "GET", base+"/api/v1/tasks/"+taskID, nil)
	currentVersion = asInt64(t, taskNow["version"], "task.version")
	code, topped := doJSON(t, "POST", base+"/api/v1/tasks/"+taskID+"/topup", map[string]any{
		"expectedVersion": currentVersion,
		"add":             map[string]any{"maxTokens": 10000},
		"approver":        "ops-lin", "reason": "HTTP 流程追加预算",
	})
	if code != 200 {
		t.Fatalf("正确追加应 200: %d %v", code, topped)
	}
	toppedTask := asMap(t, topped["task"], "topup.task")
	if asString(t, toppedTask["state"], "topup.task.state") != string(budget.StateActive) {
		t.Fatalf("追加后应恢复 active: %v", toppedTask["state"])
	}

	// 追加后高成本工具恢复可用。
	code, afterTop := doJSON(t, "POST", invokeURL, map[string]any{
		"tool": "mock.expensive_generate", "requestId": "after-top",
	})
	if code != 200 || afterTop["allowed"] != true {
		t.Fatalf("追加后高成本调用应成功: %d %v", code, afterTop)
	}

	// 无副作用收尾 -> 终态；终态调用被拒。
	code, finalized := doJSON(t, "POST", base+"/api/v1/tasks/"+taskID+"/finalize", map[string]any{"note": "HTTP 流程收尾"})
	if code != 200 || asString(t, finalized["state"], "finalized.state") != string(budget.StateFinalized) || finalized["finalReport"] == nil {
		t.Fatalf("收尾应 200 finalized: %d %v", code, finalized)
	}
	code, afterFinal := doJSON(t, "POST", invokeURL, map[string]any{"tool": "mock.readonly_probe", "requestId": "after-final"})
	if code != 403 || asMap(t, afterFinal["check"], "check")["code"] != budget.CodeTaskFinalized {
		t.Fatalf("终态后应 task_finalized: %d %v", code, afterFinal)
	}

	// 未知任务 404。
	if code, m := doJSON(t, "GET", base+"/api/v1/tasks/does-not-exist", nil); code != 404 || errorCode(m) != budget.CodeTaskNotFound {
		t.Fatalf("未知任务应 404 task_not_found: %d %v", code, m)
	}

	// mock 地面真值：被拒调用未执行；成功调用与台账一致。
	code, execResp := doJSON(t, "GET", base+"/api/v1/mock/executions", nil)
	if code != 200 {
		t.Fatalf("mock executions 应 200: %d", code)
	}
	execs := execResp["executions"].([]any)
	expensiveExecs := 0
	for _, e := range execs {
		ex := asMap(t, e, "execution")
		if ex["tool"] == "mock.expensive_generate" {
			expensiveExecs++
		}
	}
	if expensiveExecs != 2 { // rogue-1 放行重试 + after-top；两次被拒的 rogue/slow-3 不到 mock
		t.Fatalf("expensive 真实执行应为 2 次, got %d（总执行 %d）", expensiveExecs, len(execs))
	}

	// JSON 制品文件内容核对。
	rawApprovals, err := os.ReadFile(filepath.Join(dataDir, "approvals.json"))
	if err != nil {
		t.Fatal(err)
	}
	var approvals []budget.Approval
	if err := json.Unmarshal(rawApprovals, &approvals); err != nil {
		t.Fatal(err)
	}
	if len(approvals) != 4 { // 过期放行、正确放行、过期追加、正确追加
		t.Fatalf("approvals.json 应有 4 条人工记录, got %d", len(approvals))
	}
	rawOverruns, err := os.ReadFile(filepath.Join(dataDir, "overruns.json"))
	if err != nil {
		t.Fatal(err)
	}
	var overruns []budget.OverrunSource
	if err := json.Unmarshal(rawOverruns, &overruns); err != nil {
		t.Fatal(err)
	}
	hasWaiverOver := false
	for _, o := range overruns {
		if o.Kind == budget.OverrunWaiverOvershoot && o.TaskID == taskID {
			hasWaiverOver = true
		}
	}
	if !hasWaiverOver {
		t.Fatal("overruns.json 应包含归属本任务的 waiver_overshoot")
	}

	// 服务持有的 mock 日志与 HTTP 读到的一致（供调试）。
	if len(provider.Executions()) != len(execs) {
		t.Fatalf("provider 执行日志数量不一致: %d vs %d", len(provider.Executions()), len(execs))
	}
}
