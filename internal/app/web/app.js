(() => {
  "use strict";

  const state = {
    role: "editor",
    actorName: "editor",
    runs: [],
    selectedRunId: null,
    models: [],
    interfaces: null,
    permissions: [],
    activeView: "runs",
  };

  const statusLabels = {
    completed: "Completed",
    partial: "Partial",
    failed: "Failed",
    succeeded: "Succeeded",
    validated: "Validated",
    blocked: "Blocked",
  };

  const kindLabels = {
    number: "数字",
    entity: "实体",
    commitment: "承诺",
    custom: "自定义",
  };

  const dom = {};
  let toastTimer = null;

  document.addEventListener("DOMContentLoaded", init);

  async function init() {
    [
      "actorName", "permissionBadge", "createForm", "answerInput", "variantsInput",
      "modelInput", "protectedInput", "failureRows", "addFailure", "createButton",
      "demoButton", "refreshRuns", "runList", "runCount", "runDetail", "writeNote",
      "interfacePanel", "archivePanel", "archiveCount", "downloadArchive",
      "serviceState", "jsonDialog", "jsonPreview", "closeDialog", "toast",
    ].forEach((id) => {
      dom[id] = document.getElementById(id);
    });

    bindEvents();
    await Promise.all([loadModels(), loadPermissions()]);
    await loadRuns();
    const initialView = location.hash.slice(1);
    switchView(["interfaces", "archive", "runs"].includes(initialView) ? initialView : "runs");
    setServiceState(true);
  }

  function bindEvents() {
    document.querySelectorAll(".role-switch button").forEach((button) => {
      button.addEventListener("click", () => changeRole(button.dataset.role));
    });
    document.querySelectorAll(".tab").forEach((button) => {
      button.addEventListener("click", () => switchView(button.dataset.view));
    });
    window.addEventListener("hashchange", () => {
      const view = location.hash.slice(1);
      switchView(["interfaces", "archive", "runs"].includes(view) ? view : "runs");
    });
    dom.actorName.addEventListener("change", () => {
      state.actorName = dom.actorName.value.trim() || "operator";
      loadPermissions();
    });
    dom.createForm.addEventListener("submit", createRun);
    dom.demoButton.addEventListener("click", createDemo);
    dom.refreshRuns.addEventListener("click", () => loadRuns(state.selectedRunId));
    dom.runList.addEventListener("click", (event) => {
      const item = event.target.closest("[data-run-id]");
      if (!item) return;
      selectRun(item.dataset.runId);
    });
    dom.runDetail.addEventListener("click", handleDetailAction);
    dom.addFailure.addEventListener("click", () => addFailureRow());
    dom.failureRows.addEventListener("click", (event) => {
      const remove = event.target.closest("[data-remove-failure]");
      if (remove) remove.closest(".failure-row").remove();
    });
    dom.archivePanel.addEventListener("click", handleArchiveAction);
    dom.downloadArchive.addEventListener("click", downloadArchive);
    dom.closeDialog.addEventListener("click", () => dom.jsonDialog.close());
    dom.jsonDialog.addEventListener("click", (event) => {
      if (event.target === dom.jsonDialog) dom.jsonDialog.close();
    });
  }

  async function api(path, options = {}) {
    const headers = {
      "X-Actor-Name": state.actorName || "operator",
      "X-Actor-Role": state.role,
      ...(options.body ? { "Content-Type": "application/json" } : {}),
      ...(options.headers || {}),
    };
    const response = await fetch(path, { ...options, headers });
    const text = await response.text();
    let data = null;
    if (text) {
      try {
        data = JSON.parse(text);
      } catch {
        data = { error: text };
      }
    }
    if (!response.ok) {
      const error = new Error((data && data.error) || `HTTP ${response.status}`);
      error.status = response.status;
      throw error;
    }
    return data;
  }

  async function changeRole(role) {
    if (!["admin", "editor", "viewer"].includes(role)) return;
    state.role = role;
    document.querySelectorAll(".role-switch button").forEach((button) => {
      button.classList.toggle("active", button.dataset.role === role);
    });
    await loadPermissions();
    await loadRuns(state.selectedRunId);
    if (state.activeView === "archive") await loadArchive();
  }

  async function loadPermissions() {
    try {
      const data = await api("/api/permissions");
      state.permissions = data.permissions || [];
      dom.permissionBadge.textContent = `${state.permissions.length} permissions`;
      const canWrite = state.permissions.includes("runs:write");
      dom.createButton.disabled = !canWrite;
      dom.demoButton.disabled = !canWrite;
      dom.writeNote.hidden = canWrite;
      if (state.selectedRunId) renderDetail();
    } catch (error) {
      showToast(error.message, true);
    }
  }

  async function loadModels() {
    try {
      const data = await api("/api/models");
      state.models = data.models || [];
      dom.modelInput.innerHTML = state.models.map((model) => (
        `<option value="${escapeHTML(model.id)}"${model.default ? " selected" : ""}>` +
        `${escapeHTML(model.label)} · ${escapeHTML(model.description)}</option>`
      )).join("");
    } catch (error) {
      showToast(`模型列表加载失败：${error.message}`, true);
    }
  }

  function switchView(view) {
    state.activeView = view;
    if (location.hash !== `#${view}`) history.replaceState(null, "", `#${view}`);
    document.querySelectorAll(".tab").forEach((button) => {
      button.classList.toggle("active", button.dataset.view === view);
    });
    document.querySelectorAll(".view").forEach((section) => {
      section.classList.toggle("active", section.id === `view-${view}`);
    });
    if (view === "interfaces") loadInterfaces();
    if (view === "archive") loadArchive();
  }

  async function createRun(event) {
    event.preventDefault();
    if (!state.permissions.includes("runs:write")) {
      showToast("当前角色没有创建权限。", true);
      return;
    }
    const failures = collectFailures();
    const body = {
      answer: dom.answerInput.value.trim(),
      variants: splitComma(dom.variantsInput.value),
      modelVersion: dom.modelInput.value,
      protected: splitComma(dom.protectedInput.value),
      failureDefinitions: failures,
    };
    if (!body.answer) {
      showToast("请填写模型答案。", true);
      dom.answerInput.focus();
      return;
    }
    const original = dom.createButton.innerHTML;
    dom.createButton.disabled = true;
    dom.createButton.innerHTML = `<span>生成并校验中</span><span class="spin">⟳</span>`;
    try {
      const run = await api("/api/v2/runs", {
        method: "POST",
        body: JSON.stringify(body),
      });
      upsertRun(run, true);
      dom.answerInput.value = "";
      showToast(`改写组已生成：${run.status}`);
    } catch (error) {
      showToast(`创建失败：${error.message}`, true);
    } finally {
      dom.createButton.innerHTML = original;
      dom.createButton.disabled = !state.permissions.includes("runs:write");
    }
  }

  async function createDemo() {
    if (!state.permissions.includes("runs:write")) {
      showToast("当前角色没有创建权限。", true);
      return;
    }
    dom.demoButton.disabled = true;
    try {
      const run = await api("/api/demo", { method: "POST" });
      upsertRun(run, true);
      showToast("示例已载入：自然变体触发故障，可单独绕过重跑。");
    } catch (error) {
      showToast(`示例载入失败：${error.message}`, true);
    } finally {
      dom.demoButton.disabled = !state.permissions.includes("runs:write");
    }
  }

  function addFailureRow(value = {}) {
    const row = document.createElement("div");
    row.className = "failure-row";
    row.innerHTML =
      `<input class="failure-variant" placeholder="变体，例如 natural" value="${escapeHTML(value.variant || "")}">` +
      `<input class="failure-match" placeholder="匹配词，例如 Friday" value="${escapeHTML(value.match || "")}">` +
      `<button type="button" data-remove-failure aria-label="移除故障定义">×</button>` +
      `<input class="failure-reason" placeholder="失败原因，例如 mock timeout" value="${escapeHTML(value.reason || "mock provider timeout")}">`;
    dom.failureRows.appendChild(row);
  }

  function collectFailures() {
    return Array.from(dom.failureRows.querySelectorAll(".failure-row"))
      .map((row) => ({
        variant: row.querySelector(".failure-variant").value.trim(),
        match: row.querySelector(".failure-match").value.trim(),
        reason: row.querySelector(".failure-reason").value.trim(),
      }))
      .filter((item) => item.variant || item.match);
  }

  function splitComma(value) {
    return value.split(/[,，]/).map((part) => part.trim()).filter(Boolean);
  }

  function escapeHTML(value) {
    return String(value ?? "")
      .replaceAll("&", "&amp;")
      .replaceAll("<", "&lt;")
      .replaceAll(">", "&gt;")
      .replaceAll('"', "&quot;")
      .replaceAll("'", "&#039;");
  }

  function showToast(message, error = false) {
    dom.toast.textContent = message;
    dom.toast.classList.toggle("error", error);
    dom.toast.classList.add("show");
    clearTimeout(toastTimer);
    toastTimer = setTimeout(() => dom.toast.classList.remove("show"), 3800);
  }

  function setServiceState(online) {
    dom.serviceState.textContent = online ? "service online · v2" : "service offline";
  }

  async function loadRuns(selectId = null) {
    try {
      const data = await api("/api/v2/runs");
      state.runs = data.runs || [];
      dom.runCount.textContent = String(state.runs.length);
      const desired = selectId || state.selectedRunId;
      if (desired && state.runs.some((run) => run.id === desired)) {
        state.selectedRunId = desired;
      } else {
        state.selectedRunId = state.runs[0]?.id || null;
      }
      renderRunList();
      renderDetail();
    } catch (error) {
      showToast(`改写组加载失败：${error.message}`, true);
    }
  }

  function upsertRun(run, select = false) {
    state.runs = [run, ...state.runs.filter((item) => item.id !== run.id)];
    if (select) state.selectedRunId = run.id;
    dom.runCount.textContent = String(state.runs.length);
    renderRunList();
    renderDetail();
  }

  function renderRunList() {
    if (!state.runs.length) {
      dom.runList.innerHTML = `<p class="empty-copy">还没有改写组。载入示例或创建第一组。</p>`;
      return;
    }
    dom.runList.innerHTML = state.runs.map((run) => {
      const protectedCount = run.baseline?.protected?.length || 0;
      return `<button type="button" class="run-list-item${run.id === state.selectedRunId ? " active" : ""}" data-run-id="${escapeHTML(run.id)}">` +
        `<span class="run-list-top"><span class="run-list-title">${escapeHTML(run.title || "Untitled group")}</span>` +
        `<span class="mini-status ${escapeHTML(run.status)}" title="${escapeHTML(statusLabel(run.status))}"></span></span>` +
        `<span class="run-list-meta"><span>${run.branches.length} branches · ${protectedCount} protected</span>` +
        `<span>${escapeHTML(formatTime(run.createdAt))}</span></span></button>`;
    }).join("");
  }

  function selectRun(runId) {
    if (!state.runs.some((run) => run.id === runId)) return;
    state.selectedRunId = runId;
    renderRunList();
    renderDetail();
  }

  function renderDetail() {
    const run = state.runs.find((item) => item.id === state.selectedRunId);
    if (!run) {
      dom.runDetail.innerHTML = `<div class="empty-state panel"><span class="empty-glyph">⌁</span>` +
        `<p class="eyebrow">Awaiting selection</p><h2>选择一个改写组</h2>` +
        `<p>基线、受保护片段、分支结果与历史快照会并列展示在这里。</p></div>`;
      return;
    }
    const canRetry = state.permissions.includes("runs:retry");
    const protectedCount = run.baseline.protected?.length || 0;
    const branches = run.branches.map((branch) => renderBranchCard(run, branch, canRetry)).join("");
    const fragments = renderFragmentGroups(run.baseline.protected || []);
    dom.runDetail.innerHTML = `<article class="run-sheet panel">` +
      `<div class="run-topline"><div><div class="run-kicker">` +
      `<span class="status-pill ${escapeHTML(run.status)}">${escapeHTML(statusLabel(run.status))}</span>` +
      `<span class="run-id">${escapeHTML(run.id)}</span></div>` +
      `<h2 class="run-title">${escapeHTML(run.title || "Untitled group")}</h2></div>` +
      `<button class="secondary-button" type="button" data-action="copy-baseline">复制基线</button></div>` +
      `<div class="run-meta-grid">` +
      `<div class="run-meta"><label>Baseline</label><strong title="${escapeHTML(run.baseline.id)}">${escapeHTML(shortID(run.baseline.id))}</strong></div>` +
      `<div class="run-meta"><label>Model</label><strong>${escapeHTML(run.baseline.modelVersion)}</strong></div>` +
      `<div class="run-meta"><label>Snapshots</label><strong>${run.snapshots.length} append-only</strong></div>` +
      `<div class="run-meta"><label>Created</label><strong>${escapeHTML(formatTime(run.createdAt))}</strong></div>` +
      `</div>` +
      `<section class="baseline-block"><div class="baseline-label"><span>Immutable source</span><span>·</span><span>${protectedCount} protected fragments</span></div>` +
      `<p class="baseline-answer">${escapeHTML(run.baseline.answer)}</p>` +
      `<div class="fragment-groups">${fragments}</div>` +
      `<div class="baseline-foot"><span>${run.baseline.variants.length} input variants</span>` +
      `<span>${run.baseline.failureDefinitions.length} failure definitions</span>` +
      `<span>retries append, never replace</span></div></section>` +
      `<div class="section-divider"><h3>分支改写</h3><span class="legend">每个变体独立校验，独立重跑</span></div>` +
      `<div class="branch-grid">${branches}</div>` +
      `<div class="history-toggle"><div class="section-divider"><h3>历史快照</h3>` +
      `<span class="legend">baseline ${escapeHTML(shortID(run.baseline.id))} · append-only</span></div>` +
      renderHistory(run) + `</div></article>`;
  }

  function renderFragmentGroups(fragments) {
    if (!fragments.length) {
      return `<div class="fragment-group"><span class="fragment-kind-label">Protected</span>` +
        `<div class="fragment-chips"><span class="fragment-chip custom">未识别到显式保护片段</span></div></div>`;
    }
    const groups = ["number", "entity", "commitment", "custom"].map((kind) => {
      const values = fragments.filter((fragment) => fragment.kind === kind);
      if (!values.length) return "";
      return `<div class="fragment-group"><span class="fragment-kind-label">${kindLabels[kind] || kind}</span>` +
        `<div class="fragment-chips">${values.map((fragment) => (
          `<span class="fragment-chip ${escapeHTML(kind)}" title="${escapeHTML(fragment.count)} occurrence(s)">` +
          `${escapeHTML(fragment.text)}${fragment.count > 1 ? ` ×${fragment.count}` : ""}</span>`
        )).join("")}</div></div>`;
    }).join("");
    return groups;
  }

  function renderBranchCard(run, branch, canRetry) {
    const attempt = currentAttempt(branch);
    if (!attempt) {
      return `<article class="branch-card"><div class="branch-head"><span class="variant-tag">${escapeHTML(branch.label)}</span></div>` +
        `<p class="branch-output branch-empty">尚无可展示的尝试。</p></article>`;
    }
    const checks = attempt.validation?.checks || [];
    const missing = attempt.validation?.missing || [];
    const added = attempt.validation?.added || [];
    const okCount = checks.filter((check) => check.ok).length;
    const validationClass = checks.length ? (attempt.validation.ok ? "good" : "bad") : "";
    const applicableFailures = branch.status === "failed" ? applicableFailureIDs(run, branch) : [];
    const retryControls = canRetry && branch.status === "failed"
      ? `<button class="secondary-button accent" type="button" data-action="retry-branch" data-run-id="${escapeHTML(run.id)}" data-branch-id="${escapeHTML(branch.id)}">重跑此分支</button>` +
        (applicableFailures.length
          ? `<button class="secondary-button" type="button" data-action="retry-branch" data-run-id="${escapeHTML(run.id)}" data-branch-id="${escapeHTML(branch.id)}" data-failures="${escapeHTML(applicableFailures.join(","))}">绕过 ${applicableFailures.length} 条故障</button>`
          : "")
      : "";
    const checkDetails = checks.length
      ? `<div class="check-details" data-check-details="${escapeHTML(branch.id)}">` +
        checks.map((check) => `<div class="check-line${check.ok ? "" : " missing"}">` +
          `<span>${escapeHTML(kindLabels[check.kind] || check.kind)} · ${escapeHTML(check.text)}</span>` +
          `<span>${check.found}/${check.expected} ${check.ok ? "ok" : "changed"}</span></div>`).join("") +
        (missing.length ? `<div class="check-line missing"><span>缺失</span><span>${escapeHTML(missing.join(" / "))}</span></div>` : "") +
        (added.length ? `<div class="check-line missing"><span>新增</span><span>${escapeHTML(added.join(" / "))}</span></div>` : "") +
        `</div>`
      : "";
    const output = attempt.output
      ? `<p class="branch-output">${escapeHTML(attempt.output)}</p>`
      : `<p class="branch-output branch-empty">本次尝试没有可用输出。</p>`;
    const error = attempt.error
      ? `<p class="branch-error">${escapeHTML(attempt.error)}</p>`
      : "";
    return `<article class="branch-card">` +
      `<div class="branch-head"><span class="variant-tag">${escapeHTML(branch.label)}</span>` +
      `<span class="status-pill ${escapeHTML(branch.status)}">${escapeHTML(statusLabel(branch.status))}</span></div>` +
      output + error +
      (checks.length ? `<div class="validation-strip ${validationClass}">` +
        `<span>${attempt.validation.ok ? "受保护片段保持完整" : "受保护片段校验失败"}</span>` +
        `<span class="check-dots">${checks.slice(0, 12).map((check) => `<span class="check-dot${check.ok ? " ok" : ""}"></span>`).join("")}</span>` +
        `<span>${okCount}/${checks.length} validated</span></div>` : "") +
      checkDetails +
      `<div class="attempt-meta"><span>attempt ${attempt.number} · ${escapeHTML(statusLabel(attempt.status))}</span>` +
      `<span>${escapeHTML(attempt.processingState)} · ${escapeHTML(formatTime(attempt.finishedAt))}</span></div>` +
      `<div class="branch-actions"><button class="ghost-button" type="button" data-action="toggle-checks" data-branch-id="${escapeHTML(branch.id)}">校验明细</button>` +
      `<span class="ghost-button" aria-disabled="true">${branch.attempts.length} attempt${branch.attempts.length === 1 ? "" : "s"}</span>` +
      retryControls + `</div></article>`;
  }

  function renderHistory(run) {
    const branchMap = new Map(run.branches.map((branch) => [branch.id, branch]));
    const snapshots = [...run.snapshots].sort((a, b) => new Date(a.at) - new Date(b.at));
    const rows = snapshots.map((snapshot) => {
      const branch = branchMap.get(snapshot.branchId);
      const attempt = branch?.attempts.find((item) => item.id === snapshot.attemptId);
      const checks = snapshot.validation?.checks || [];
      const validCount = checks.filter((check) => check.ok).length;
      return `<div class="history-row"><span class="attempt-number">${attempt?.number || "·"}</span>` +
        `<span><strong>${escapeHTML(branch?.label || snapshot.branchId)}</strong><br>` +
        `<span class="history-state ${escapeHTML(snapshot.status)}">${escapeHTML(statusLabel(snapshot.status))}</span>` +
        ` · ${checks.length ? `${validCount}/${checks.length} protected` : "no validation"}</span>` +
        `<span class="history-when">${escapeHTML(formatTime(snapshot.at))}</span>` +
        `<span class="history-when">${escapeHTML(shortID(snapshot.id))}</span></div>`;
    }).join("");
    return `<div class="history-list">` +
      `<div class="history-row"><span class="attempt-number">B</span>` +
      `<span><strong>Immutable baseline</strong><br><span class="history-state succeeded">${escapeHTML(shortID(run.baseline.id))}</span> · ${escapeHTML(run.baseline.protected.length)} protected</span>` +
      `<span class="history-when">${escapeHTML(formatTime(run.baseline.createdAt))}</span>` +
      `<span class="history-when">baseline</span></div>` + rows + `</div>`;
  }

  function currentAttempt(branch) {
    if (!branch?.attempts?.length) return null;
    return branch.attempts.find((attempt) => attempt.id === branch.currentAttemptId) ||
      branch.attempts[branch.attempts.length - 1];
  }

  function applicableFailureIDs(run, branch) {
    return (run.baseline.failureDefinitions || []).filter((failure) => {
      if (failure.variant && failure.variant.toLowerCase() === branch.variant.toLowerCase()) {
        return true;
      }
      const needle = (failure.match || "").toLowerCase();
      return Boolean(needle) && (
        run.baseline.answer.toLowerCase().includes(needle) ||
        branch.variant.toLowerCase().includes(needle)
      );
    }).map((failure) => failure.id);
  }

  async function handleDetailAction(event) {
    const button = event.target.closest("[data-action]");
    if (!button) return;
    const action = button.dataset.action;
    if (action === "toggle-checks") {
      const details = document.querySelector(`[data-check-details="${cssEscape(button.dataset.branchId)}"]`);
      if (details) details.classList.toggle("open");
      return;
    }
    if (action === "copy-baseline") {
      const run = state.runs.find((item) => item.id === state.selectedRunId);
      if (run) {
        await navigator.clipboard.writeText(run.baseline.answer);
        showToast("基线答案已复制。");
      }
      return;
    }
    if (action === "retry-branch") {
      const ignoreFailures = (button.dataset.failures || "").split(",").filter(Boolean);
      await retryBranch(button.dataset.runId, button.dataset.branchId, ignoreFailures, button);
    }
  }

  async function retryBranch(runId, branchId, ignoreFailures, button) {
    if (!state.permissions.includes("runs:retry")) {
      showToast("当前角色没有重跑权限。", true);
      return;
    }
    const label = button.innerHTML;
    button.disabled = true;
    button.textContent = "重跑中…";
    try {
      const run = await api(`/api/v2/runs/${encodeURIComponent(runId)}/branches/${encodeURIComponent(branchId)}/retry`, {
        method: "POST",
        body: JSON.stringify({ ignoreFailures }),
      });
      upsertRun(run, true);
      showToast(`分支已追加新尝试：${run.status}`);
    } catch (error) {
      showToast(`重跑失败：${error.message}`, true);
      button.disabled = false;
      button.innerHTML = label;
    }
  }

  function statusLabel(status) {
    return statusLabels[status] || status;
  }

  function shortID(id) {
    if (!id) return "—";
    const parts = String(id).split("_");
    return parts.length > 1 ? `${parts[0]}_${parts[1].slice(0, 6)}` : String(id).slice(0, 10);
  }

  function formatTime(value) {
    if (!value) return "—";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "—";
    return new Intl.DateTimeFormat("zh-CN", {
      month: "2-digit", day: "2-digit", hour: "2-digit", minute: "2-digit",
      second: "2-digit", hour12: false,
    }).format(date);
  }

  function cssEscape(value) {
    if (window.CSS && CSS.escape) return CSS.escape(value);
    return String(value).replace(/["\\]/g, "\\$&");
  }

  async function loadInterfaces() {
    try {
      state.interfaces = await api("/api/interfaces");
      renderInterfaces(state.interfaces);
    } catch (error) {
      dom.interfacePanel.innerHTML = `<div class="archive-locked"><h3>接口信息不可用</h3><p>${escapeHTML(error.message)}</p></div>`;
    }
  }

  function renderInterfaces(data) {
    const versions = data.versions || [];
    const added = (data.diff || []).filter((row) => row.state === "added").length;
    const changed = (data.diff || []).filter((row) => row.state === "changed").length;
    const cards = versions.map((version) => renderVersionCard(version, version.version === data.current)).join("");
    const diffRows = (data.diff || []).map((row) => (
      `<div class="diff-row ${escapeHTML(row.state)}">` +
      `<span class="diff-cell"><strong>${escapeHTML(row.key)}</strong><br><span class="diff-state">${escapeHTML(row.state)}</span></span>` +
      `<span class="diff-cell v1">${escapeHTML(row.v1)}</span>` +
      `<span class="diff-cell">${escapeHTML(row.v2)}</span></div>`
    )).join("");
    dom.interfacePanel.innerHTML =
      `<div class="interface-summary">` +
      `<div class="interface-stat"><span>Versions</span><strong>${versions.length}</strong></div>` +
      `<div class="interface-stat"><span>Added in current</span><strong>${added}</strong></div>` +
      `<div class="interface-stat"><span>Changed contracts</span><strong>${changed}</strong></div></div>` +
      `<div class="interface-grid">${cards}</div>` +
      `<section class="diff-panel"><div class="diff-panel-head"><h3>v1 ↔ v2 差异</h3>` +
      `<span class="diff-key">baseline immutability is shared</span></div>` +
      `<div class="diff-grid"><div class="diff-head"><span>Contract</span><span>v1</span><span>v2</span></div>` +
      diffRows + `</div></section>`;
  }

  function renderVersionCard(version, current) {
    const endpoints = (version.endpoints || []).map((endpoint) => (
      `<div class="endpoint-row"><span class="method ${endpoint.method.toLowerCase()}">${escapeHTML(endpoint.method)}</span>` +
      `<span class="endpoint-path">${escapeHTML(endpoint.path)}</span>` +
      `<span class="endpoint-summary">${escapeHTML(endpoint.summary)}</span></div>`
    )).join("");
    const fields = (version.responseFields || []).map((field) => (
      `<div class="endpoint-row"><span class="method get">JSON</span>` +
      `<span class="endpoint-path">${escapeHTML(field.name)}</span>` +
      `<span class="endpoint-summary">${escapeHTML(field.summary)}</span></div>`
    )).join("");
    const guarantees = (version.guarantees || []).map((item) => `<li>${escapeHTML(item)}</li>`).join("");
    return `<article class="version-card${current ? " current" : ""}">` +
      `<div class="version-head"><div class="run-kicker"><span class="status-pill ${current ? "validated" : "completed"}">${escapeHTML(version.status)}</span>` +
      `<span class="run-id">${escapeHTML(version.prefix)}</span></div>` +
      `<h3>${escapeHTML(version.version)} · ${escapeHTML(version.title)}</h3>` +
      `<p>${escapeHTML(version.summary)}</p></div>` +
      `<div class="endpoint-list">${endpoints}</div>` +
      `<div class="section-divider"><h3 style="font-size:18px">响应字段</h3></div>` +
      `<div class="endpoint-list">${fields}</div>` +
      `<div class="version-guarantees"><ul>${guarantees}</ul></div></article>`;
  }

  async function loadArchive() {
    if (!state.permissions.includes("archive:read")) {
      dom.archiveCount.textContent = "—";
      dom.archivePanel.innerHTML = `<div class="archive-locked"><span class="empty-glyph">⌂</span>` +
        `<h3>当前角色不可读取留档</h3><p>${escapeHTML(state.role)} 仅有改写组只读权限。切换到 Editor 或 Admin 查看输入变体、模型版本与失败定义。</p></div>`;
      return;
    }
    try {
      const data = await api("/api/v2/archive");
      state.archiveRecords = data.records || [];
      dom.archiveCount.textContent = String(state.archiveRecords.length);
      if (!state.archiveRecords.length) {
        dom.archivePanel.innerHTML = `<div class="archive-locked"><h3>还没有留档记录</h3>` +
          `<p>创建或重跑分支后，变体、模型版本与故障定义会写入 data/archive.json。</p></div>`;
        return;
      }
      dom.archivePanel.innerHTML = `<div class="archive-panel">` +
        state.archiveRecords.map((record, index) => renderArchiveRecord(record, index)).join("") + `</div>`;
    } catch (error) {
      dom.archiveCount.textContent = "—";
      dom.archivePanel.innerHTML = `<div class="archive-locked"><h3>留档读取失败</h3><p>${escapeHTML(error.message)}</p></div>`;
    }
  }

  function renderArchiveRecord(record, index) {
    const variants = (record.inputVariants || []).map((variant) => (
      `<span class="archive-chip">${escapeHTML(variant)}</span>`
    )).join("");
    const failures = (record.failureDefinitions || []).map((failure) => {
      const target = failure.variant ? `variant ${failure.variant}` : `match ${failure.match}`;
      return `${target} → ${failure.reason || "failed"}`;
    }).join(" · ");
    const permissions = (record.permissions || []).map((permission) => (
      `<span class="permission-tag">${escapeHTML(permission)}</span>`
    )).join("");
    const ignored = (record.ignoredFailures || []).length
      ? ` · ignored ${record.ignoredFailures.length} failure(s)` : "";
    return `<article class="archive-record"><div class="archive-main">` +
      `<div class="archive-top"><span class="archive-action">${escapeHTML(record.action)}</span>` +
      `<span class="archive-model">${escapeHTML(record.modelVersion)}</span>` +
      `<span class="archive-chip">${escapeHTML(record.actor?.role || "unknown")}</span>` +
      `<span class="archive-time">${escapeHTML(formatTime(record.createdAt))}</span></div>` +
      `<div class="archive-variants">${variants}</div>` +
      (failures ? `<div class="archive-failures">${escapeHTML(failures)}${escapeHTML(ignored)}</div>` : "") +
      `<div class="archive-variants"><span class="archive-chip">${escapeHTML(shortID(record.runId))}</span>` +
      `<span class="archive-chip">${escapeHTML(shortID(record.baselineId))}</span>` +
      `<span class="archive-chip">${(record.branchIds || []).length} branches</span></div></div>` +
      `<div class="archive-side"><div class="permission-tags">${permissions}</div>` +
      `<button class="secondary-button" type="button" data-archive-index="${index}">查看 JSON</button></div></article>`;
  }

  function handleArchiveAction(event) {
    const button = event.target.closest("[data-archive-index]");
    if (!button) return;
    const record = state.archiveRecords?.[Number(button.dataset.archiveIndex)];
    if (!record) return;
    dom.jsonPreview.textContent = JSON.stringify(record, null, 2);
    dom.jsonDialog.showModal();
  }

  async function downloadArchive() {
    if (!state.permissions.includes("archive:read")) {
      showToast("当前角色不可下载留档。", true);
      return;
    }
    const original = dom.downloadArchive.textContent;
    dom.downloadArchive.disabled = true;
    dom.downloadArchive.textContent = "准备 JSON…";
    try {
      const response = await fetch("/api/v2/archive/download", {
        headers: {
          "X-Actor-Name": state.actorName || "operator",
          "X-Actor-Role": state.role,
        },
      });
      if (!response.ok) throw new Error(`HTTP ${response.status}`);
      const blob = await response.blob();
      const url = URL.createObjectURL(blob);
      const anchor = document.createElement("a");
      anchor.href = url;
      anchor.download = `paraphrase-archive-${state.role}.json`;
      anchor.click();
      URL.revokeObjectURL(url);
      showToast("权限范围内的 JSON 留档已下载。");
    } catch (error) {
      showToast(`下载失败：${error.message}`, true);
    } finally {
      dom.downloadArchive.disabled = false;
      dom.downloadArchive.textContent = original;
    }
  }
})();
