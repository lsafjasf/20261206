package main

// 对照页：每个冲突集独立成卡，仅允许逐项单选并填写理由，无批量操作。
const batchPageHTML = `<!DOCTYPE html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<title>批次 {{.Batch}} 冲突对照</title>
<style>
body{font-family:system-ui,sans-serif;margin:2rem;background:#f6f7f9;color:#222}
h1{font-size:1.2rem}
.card{background:#fff;border:1px solid #ddd;border-radius:8px;padding:1rem;margin:1rem 0}
.resolved{opacity:.65;border-color:#8bc48b}
.key{font-family:monospace;font-size:.85rem;color:#555}
table{border-collapse:collapse;width:100%;margin:.5rem 0}
td,th{border:1px solid #e2e2e2;padding:.35rem .6rem;font-size:.9rem;text-align:left}
.unsafe{color:#b00020;font-weight:600}
.safe{color:#1a7f37}
input[type=text]{width:100%;padding:.3rem;margin-top:.4rem;box-sizing:border-box}
button{margin-top:.5rem;padding:.35rem 1rem}
.banner{background:#fff8e1;border:1px solid #e0c060;padding:.5rem .8rem;border-radius:6px}
</style>
</head>
<body>
<h1>批次 {{.Batch}} 的冲突集对照（当前合并纪元：{{.Epoch}}）</h1>
<p class="banner">逐项选择：每个冲突集需单独选择取值并填写理由。多数票仅供参考，不能自动覆盖安全限制。</p>
{{range .Conflicts}}
<div class="card {{if .Resolved}}resolved{{end}}">
  <div class="key">{{.Key.PlannedVersion}} · {{.Key.Permission}} · {{.Key.DataSource}} · {{.Key.Tool}}.{{.Key.Param}}</div>
  {{if .Resolved}}<p>已决策（{{.DecisionID}}），如需改判请先回退或重新决策。</p>{{end}}
  <form onsubmit="return decide(this, '{{.Key.PlannedVersion}}','{{.Key.Permission}}','{{.Key.DataSource}}','{{.Key.Tool}}','{{.Key.Param}}')">
  <table>
    <tr><th>选择</th><th>取值</th><th>票数</th><th>代理</th><th>安全校验</th></tr>
    {{range .Candidates}}
    <tr>
      <td><input type="radio" name="chosen" value="{{.Value}}" {{if not .Safe}}disabled{{end}} required></td>
      <td>{{.Value}}</td>
      <td>{{.Votes}}</td>
      <td>{{range .Agents}}{{.}} {{end}}</td>
      <td>{{if .Safe}}<span class="safe">通过</span>{{else}}<span class="unsafe">违规：{{.Violation}}</span>{{end}}</td>
    </tr>
    {{end}}
  </table>
  <input type="text" name="rationale" placeholder="选择理由（必填）" required>
  <button type="submit">提交本项决策</button>
  </form>
</div>
{{else}}
<p>该批次暂无冲突集。</p>
{{end}}
<script>
async function decide(form, version, perm, source, tool, param) {
  const chosen = form.querySelector('input[name=chosen]:checked');
  const rationale = form.querySelector('input[name=rationale]').value.trim();
  if (!chosen || !rationale) { alert('必须选择取值并填写理由'); return false; }
  const res = await fetch('/decisions', {
    method: 'POST', headers: {'Content-Type': 'application/json'},
    body: JSON.stringify({
      key: {planned_version: version, permission: perm, data_source: source, tool: tool, param: param},
      chosen: chosen.value, rationale: rationale, decided_by: 'human'
    })
  });
  const body = await res.json();
  if (!res.ok) { alert('拒绝：' + (body.violation || body.error)); return false; }
  location.reload();
  return false;
}
</script>
</body>
</html>`
