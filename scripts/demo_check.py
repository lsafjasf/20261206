#!/usr/bin/env python3
import json
import pathlib
import sys
import urllib.error
import urllib.request


BASE = sys.argv[1].rstrip("/")
DATA = pathlib.Path(sys.argv[2]).resolve()
ROOT = pathlib.Path(__file__).resolve().parents[1]
POLICY = "housing-fund-base"


def call(method, path, body=None):
    data = None if body is None else json.dumps(body, ensure_ascii=False).encode("utf-8")
    request = urllib.request.Request(
        BASE + path,
        data=data,
        method=method,
        headers={"Content-Type": "application/json"},
    )
    try:
        with urllib.request.urlopen(request, timeout=10) as response:
            raw = response.read()
            return response.status, json.loads(raw.decode("utf-8") or "{}")
    except urllib.error.HTTPError as exc:
        print("HTTP", method, path, exc.code, exc.read().decode("utf-8", "replace"))
        raise


def section(number, title):
    print(f"\n== {number}. {title} ==")


def assert_true(condition, message):
    if not condition:
        raise AssertionError(message)
    print("PASS:", message)


def main():
    status, health = call("GET", "/healthz")
    assert_true(status == 200 and health["status"] == "ok", "健康检查返回 ok")
    print(json.dumps(health, ensure_ascii=False))

    section(1, "按版本并列显示适用范围（date=2026-12-06）")
    status, scope_response = call("GET", f"/api/v1/policies/{POLICY}/scopes?date=2026-12-06")
    assert_true(status == 200 and len(scope_response["scopes"]) == 10, "10 个地区版本全部并列返回")
    scopes = scope_response["scopes"]
    by_id = {item["versionId"]: item for item in scopes}
    print("region\tversionId\tversion\tstate\tapplicable\tsupersededBy")
    for item in scopes:
        successor = item.get("supersededBy") or {}
        print("\t".join([
            item["region"], item["versionId"], item["version"], item["state"],
            str(item["applicable"]).lower(), successor.get("id", "-"),
        ]))
    assert_true(by_id["sh-hpf-2026"]["applicable"], "上海 2026 版为当前适用版本")
    assert_true(by_id["sz-hpf-2025"]["applicable"], "深圳 2025 版在换版前为当前适用版本")
    assert_true(by_id["gz-hpf-2026-a"]["applicable"] and by_id["gz-hpf-2026-b"]["applicable"],
                "广州两个无替代链接的重叠版本同时并列，不静默择一")

    section(2, "单区检索：上海 2026（撤回条款被过滤，来源完整）")
    query_sh = {"policyId": POLICY, "date": "2026-12-06", "regions": ["CN-SH"],
                "question": "上海 2026 住房公积金 缴存基数 下限 上限 缴存比例"}
    status, sh = call("POST", "/api/v1/retrieve", query_sh)
    assert_true(status == 200 and sh["matchedVersionIds"] == ["sh-hpf-2026"], "上海检索只命中 sh-hpf-2026")
    assert_true(all(e["versionId"] == "sh-hpf-2026" for e in sh["evidence"]), "证据没有跨版本混用")
    assert_true(not any(e["processingStatus"] == "retracted" for e in sh["evidence"]), "retracted 条款不进入有效证据")
    for value in ("2890", "40120", "7%"):
        assert_true(value in sh["answer"], f"上海答案包含政策值 {value}")
    print("snapshot=", sh["id"], "status=", sh["status"])
    print(sh["answer"])

    section(3, "深圳当前答案快照（稍后换版使其失效）")
    query_sz = {"policyId": POLICY, "date": "2026-12-06", "regions": ["CN-SZ"],
                "question": "深圳 住房公积金 缴存基数 下限 上限 缴存比例"}
    status, sz = call("POST", "/api/v1/retrieve", query_sz)
    assert_true(status == 200 and sz["matchedVersionIds"] == ["sz-hpf-2025"], "深圳快照基于 sz-hpf-2025")
    assert_true(any("sz-2025-art5" in warning for warning in sz.get("warnings", [])), "pending_review 条款保留待复核警告")
    print("snapshot=", sz["id"])
    print(sz["answer"])

    section(4, "跨区问题：上海 vs 深圳 -> 强制不可直接比较")
    query_cmp = {"policyId": POLICY, "date": "2026-12-06", "regions": ["CN-SH", "CN-SZ"],
                 "question": "上海和深圳 住房公积金 缴存基数 比例 差异"}
    status, cmp_snapshot = call("POST", "/api/v1/compare", query_cmp)
    comparison = cmp_snapshot["comparison"]
    assert_true(status == 200 and comparison["crossRegion"] and not comparison["comparable"], "跨区结果 marked comparable=false")
    assert_true("不可直接比较" in comparison["marker"], "返回强制不可直接比较标记")
    print("comparable=", comparison["comparable"])
    print("marker:", comparison["marker"])
    print("reason:", comparison["reason"])
    for dimension in comparison["dimensions"]:
        values = " / ".join(f"{v['region']}={v['value']}{v.get('unit', '')}" for v in dimension["values"])
        print(f"{dimension['key']}\t{values}\tdifferent={dimension['different']}")
    rate_max = next(d for d in comparison["dimensions"] if d["key"] == "rate.max")
    assert_true([v["value"] for v in rate_max["values"]] == ["7", "12"], "上海 7% 与深圳 12% 并列且不换算")
    compare_snapshot_id = cmp_snapshot["id"]

    section(5, "历史时点查询：2024-08-01 上海")
    query_hist = {"policyId": POLICY, "date": "2024-08-01", "regions": ["CN-SH"],
                  "question": "上海 2024 住房公积金 缴存基数 下限 上限 比例"}
    status, hist = call("POST", "/api/v1/retrieve", query_hist)
    assert_true(hist["matchedVersionIds"] == ["sh-hpf-2024"], "历史日期只选择当时有效的 2024 版")
    assert_true("2690" in hist["answer"] and "36549" in hist["answer"], "历史答案包含 2024 参数")
    assert_true(any("如今已被" in w and "sh-hpf-2025" in w for w in hist["warnings"]), "提示历史版本如今已被替代")
    print("snapshot=", hist["id"], "validity=", hist["validity"])
    for warning in hist["warnings"]:
        print("warning:", warning)

    section(6, "冲突来源归档：广州重叠与同键分歧")
    status, conflicts_response = call("GET", "/api/v1/conflicts")
    conflicts = conflicts_response["conflicts"]
    assert_true(status == 200 and len(conflicts) == 3, "检测并归档 3 个广州冲突")
    for conflict in conflicts:
        print(conflict["id"], conflict["type"], conflict["status"], "sources=", len(conflict["sources"]))
        assert_true(len(conflict["sources"]) == 2, f"{conflict['id']} 保留双侧来源")

    section(7, "JSON 归档文件清单")
    archived = sorted(path.relative_to(DATA) for path in DATA.rglob("*.json"))
    for path in archived:
        print(path)
    assert_true((DATA / "archive" / "conflicts" / "index.json").exists(), "冲突索引已写入 JSON")
    assert_true((DATA / "archive" / "snapshots" / "index.json").exists(), "快照索引已写入 JSON")

    section(8, "登记深圳新版本并替代旧版本")
    new_version = json.loads((ROOT / "mockdata" / "sz-hpf-2026-adjust.json").read_text(encoding="utf-8"))
    status, added = call("POST", f"/api/v1/policies/{POLICY}/versions", new_version)
    assert_true(status == 201 and added["supersededVersionId"] == "sz-hpf-2025", "新版本创建并建立替代关系")
    expected_invalid = {sz["id"], compare_snapshot_id}
    assert_true(set(added["invalidatedSnapshotIds"]) == expected_invalid,
                f"相关旧快照失效：{added['invalidatedSnapshotIds']}")
    print("newVersion=", added["version"]["id"], "invalidated=", added["invalidatedSnapshotIds"])

    section(9, "旧快照复核与全部快照状态")
    status, old_sz = call("GET", f"/api/v1/snapshots/{sz['id']}")
    assert_true(status == 200 and old_sz["validity"] == "invalidated", "深圳旧快照复核为 invalidated")
    assert_true(old_sz["recheck"]["invalidatedBy"][0]["id"] == "sz-hpf-2026-adjust", "失效记录指向新版本")
    status, snapshots_response = call("GET", "/api/v1/snapshots")
    for meta in snapshots_response["snapshots"]:
        print(meta["id"], meta["kind"], meta["date"], meta["validity"], bool(meta.get("recheck")))
    invalidations = json.loads((DATA / "archive" / "invalidations.json").read_text(encoding="utf-8"))
    assert_true(len(invalidations) == 2, "invalidations.json 归档两条失效事件")

    section(10, "换版后重新检索深圳")
    query_new_sz = {"policyId": POLICY, "date": "2026-12-06", "regions": ["CN-SZ"],
                    "question": "深圳 2026 补充通知 缴存基数 下限 上限 比例"}
    status, new_sz = call("POST", "/api/v1/retrieve", query_new_sz)
    assert_true(new_sz["matchedVersionIds"] == ["sz-hpf-2026-adjust"], "换版后只命中新 2026.2 版")
    assert_true("2680" in new_sz["answer"] and "41200" in new_sz["answer"], "新答案使用新参数且不沿用旧值")
    print(new_sz["answer"])

    section(11, "处理广州重叠冲突并保留处理状态")
    overlap_id = "CF-housing-fund-base-OVERLAP-gz-hpf-2026-a__gz-hpf-2026-b"
    resolution = "演示处理：经广州住房公积金管理中心确认，2026 年下半年以 B 版（穗公积金规〔2026〕9号）为准，A 版年初口径停止执行。"
    status, resolved = call("POST", f"/api/v1/conflicts/{overlap_id}/resolve", {"resolution": resolution})
    assert_true(status == 200 and resolved["status"] == "resolved" and resolved["resolvedAt"], "冲突状态更新为 resolved 并记录时间")
    archived_conflict = json.loads((DATA / "archive" / "conflicts" / (overlap_id + ".json")).read_text(encoding="utf-8"))
    assert_true(archived_conflict["status"] == "resolved" and archived_conflict["resolution"] == resolution,
                "冲突处理结果同步归档到 JSON")

    print("\n演示全部断言通过。归档根目录：", DATA)
    print("DEMO_OK")


if __name__ == "__main__":
    main()
