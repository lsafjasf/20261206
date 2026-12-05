package main

import (
	"testing"
	"time"
)

func mkProps() []Proposal {
	now := time.Now()
	mk := func(agent, value string, stale bool) Proposal {
		return Proposal{
			AgentID: agent, Tool: "db", Param: "write", Value: value,
			PlannedVersion: "v1", Permission: "readonly", DataSource: "audit",
			Stale: stale, CreatedAt: now,
		}
	}
	return []Proposal{
		mk("a", "true", false), mk("b", "true", false), mk("d", "true", false),
		mk("c", "false", false),
		mk("old", "true", true), // 过期迟到值不计票
	}
}

func TestConflictSetVotesAndSafety(t *testing.T) {
	sets := ConflictSets(mkProps(), func(ConflictKey) (Decision, bool) { return Decision{}, false })
	if len(sets) != 1 {
		t.Fatalf("期望 1 个冲突集，得到 %d", len(sets))
	}
	cs := sets[0]
	if len(cs.Candidates) != 2 {
		t.Fatalf("期望 2 个候选，得到 %d", len(cs.Candidates))
	}
	var trueCand, falseCand *Candidate
	for i := range cs.Candidates {
		switch cs.Candidates[i].Value {
		case "true":
			trueCand = &cs.Candidates[i]
		case "false":
			falseCand = &cs.Candidates[i]
		}
	}
	if trueCand.Votes != 3 {
		t.Errorf("true 应为 3 票（过期票不计），得到 %d", trueCand.Votes)
	}
	if trueCand.Safe {
		t.Errorf("多数票取值仍应被安全限制标记为不安全")
	}
	if !falseCand.Safe {
		t.Errorf("false 应通过安全校验")
	}
}

func TestStaleMarkingAfterMerge(t *testing.T) {
	dir := t.TempDir()
	s, err := OpenStore(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Merge("v1", nil); err != nil {
		t.Fatal(err)
	}
	p, err := s.AddProposal(Proposal{
		AgentID: "old-agent", Tool: "net", Param: "timeout_ms", Value: "9999",
		PlannedVersion: "v1", Permission: "standard", DataSource: "metrics",
		BaseEpoch: 0, CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !p.Stale {
		t.Errorf("合并后旧纪元写入应被标记为过期")
	}
	fresh, err := s.AddProposal(Proposal{
		AgentID: "new-agent", Tool: "net", Param: "timeout_ms", Value: "3000",
		PlannedVersion: "v1", Permission: "standard", DataSource: "metrics",
		BaseEpoch: 1, CreatedAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	if fresh.Stale {
		t.Errorf("基于当前纪元的写入不应被标记过期")
	}
}

func TestSafetyRules(t *testing.T) {
	if _, ok := CheckSafety("readonly", "db", "write", "true"); ok {
		t.Errorf("readonly 下 write=true 应被拒绝")
	}
	if _, ok := CheckSafety("readonly", "db", "max_rows", "50000"); ok {
		t.Errorf("超过上限的 max_rows 应被拒绝")
	}
	if _, ok := CheckSafety("readonly", "db", "max_rows", "500"); !ok {
		t.Errorf("上限内的 max_rows 应通过")
	}
	if _, ok := CheckSafety("admin", "db", "write", "true"); !ok {
		t.Errorf("无匹配规则时应放行")
	}
}
