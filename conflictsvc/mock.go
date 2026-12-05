package main

import (
	"fmt"
	"time"
)

// SeedMock 写入本地冲突样例：
// 1) 常规分歧（timeout_ms 两个取值）；
// 2) 多数票取值违反安全限制（readonly 下 db.write=true 占 3 票）；
// 3) 人工合并后旧代理的迟到回写（base_epoch 落后于当前纪元，被标记过期）。
func SeedMock(s *Store) error {
	now := time.Now()
	add := func(agent, tool, param, value, version, perm, source string, epoch int) error {
		_, err := s.AddProposal(Proposal{
			AgentID: agent, Tool: tool, Param: param, Value: value,
			PlannedVersion: version, Permission: perm, DataSource: source,
			BaseEpoch: epoch, CreatedAt: now,
		})
		return err
	}
	v := "v1.3.0"
	// 常规分歧：两个代理对 timeout_ms 取值不同。
	for _, p := range [][2]string{
		{"agent-a", "3000"}, {"agent-b", "8000"}, {"agent-c", "3000"},
	} {
		if err := add(p[0], "net", "timeout_ms", p[1], v, "standard", "metrics", 0); err != nil {
			return err
		}
	}
	// 多数票违反安全限制：3 票 write=true，1 票 false；readonly 禁止写。
	for _, p := range [][2]string{
		{"agent-a", "true"}, {"agent-b", "true"}, {"agent-d", "true"}, {"agent-c", "false"},
	} {
		if err := add(p[0], "db", "write", p[1], v, "readonly", "audit", 0); err != nil {
			return err
		}
	}
	// 数值上限分歧：max_rows 500 vs 50000（readonly 上限 1000）。
	for _, p := range [][2]string{
		{"agent-a", "500"}, {"agent-b", "50000"},
	} {
		if err := add(p[0], "db", "max_rows", p[1], v, "readonly", "audit", 0); err != nil {
			return err
		}
	}
	// 模拟人工合并：对 timeout_ms 做一次决策并合并，纪元升到 1。
	key := ConflictKey{PlannedVersion: v, Permission: "standard", DataSource: "metrics", Tool: "net", Param: "timeout_ms"}
	d, err := s.AddDecision(
		Decision{Key: key, Chosen: "3000", Rationale: "mock：与上游网关超时一致", DecidedBy: "human", DecidedAt: now},
		Evidence{Key: key, Proposals: s.Proposals(key), CapturedAt: now},
	)
	if err != nil {
		return err
	}
	if _, err := s.Merge(v, []string{d.ID}); err != nil {
		return err
	}
	// 迟到回写：旧代理仍按纪元 0 的视图写入，应被标记过期。
	if err := add("agent-a", "net", "timeout_ms", "9999", v, "standard", "metrics", 0); err != nil {
		return err
	}
	fmt.Println("mock 样例已写入：3 组冲突 + 1 条迟到过期提案")
	return nil
}
