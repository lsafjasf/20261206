package selector

import (
	"testing"
	"time"

	"regressionselector/internal/domain"
)

func testNow() time.Time {
	return time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC)
}

func testGraph() *domain.Graph {
	return &domain.Graph{Components: []domain.Component{
		{ID: "gateway", DependsOn: nil},
		{ID: "prompt", DependsOn: []string{"gateway"}},
		{ID: "model", DependsOn: []string{"prompt", "gateway"}},
		{ID: "billing", DependsOn: []string{"gateway"}},
		{ID: "notification", DependsOn: []string{"billing"}},
	}}
}

func testSamples() []domain.Sample {
	return []domain.Sample{
		{ID: "SEC-1", Component: "auth", Fields: []string{"system_prompt"}, Security: true, Category: "security"},
		{ID: "FUN-A", Component: "prompt", Fields: []string{"system_prompt"}, Security: false, Category: "functional"},
		{ID: "FUN-B", Component: "notification", Fields: []string{"locale"}, Security: false, Category: "functional"},
		{ID: "FUN-C", Component: "billing", Fields: []string{"currency"}, Security: false, Category: "billing"},
	}
}

func TestGraphImpactPropagation(t *testing.T) {
	index := NewGraphIndex(testGraph())
	impact := index.Impact([]string{"gateway"})

	if _, ok := impact["notification"]; !ok {
		t.Fatalf("期望 gateway 变更沿反向边传播到 notification，实际=%v", impact)
	}
	got := impact["notification"]
	want := []string{"gateway", "billing", "notification"}
	if len(got) != len(want) {
		t.Fatalf("传播路径长度不符 got=%v want=%v", got, want)
	}
	for index := range want {
		if got[index] != want[index] {
			t.Fatalf("传播路径不符 got=%v want=%v", got, want)
		}
	}
}

func TestSelectChangedFieldAndGraph(t *testing.T) {
	sel := New(testSamples(), testGraph(), nil, testNow())
	result := sel.Select(domain.ChangeRequest{
		ChangeID:      "C1",
		Components:    []string{"prompt"},
		ChangedFields: []string{"system_prompt"},
	})

	if !contains(result.SelectedIDs, "FUN-A") {
		t.Fatalf("字段+依赖命中的 FUN-A 应入选，selected=%v", result.SelectedIDs)
	}
	if contains(result.SelectedIDs, "FUN-B") {
		t.Fatalf("无任何信号的 FUN-B 不应入选")
	}
	if !contains(result.SelectedIDs, "SEC-1") {
		t.Fatalf("安全样本必须无条件入选")
	}
}

func TestSecurityExclusionRejected(t *testing.T) {
	sel := New(testSamples(), testGraph(), nil, testNow())
	result := sel.Select(domain.ChangeRequest{
		ChangeID:         "C2",
		Components:       []string{"billing"},
		ExcludeSampleIDs: []string{"SEC-1", "FUN-C"},
	})

	if !contains(result.RejectedSecurityExclusions, "SEC-1") {
		t.Fatalf("安全样本的跳过请求必须被拒绝：%v", result.RejectedSecurityExclusions)
	}
	if !contains(result.SelectedIDs, "SEC-1") {
		t.Fatalf("被请求跳过的安全样本仍须入选")
	}
	if contains(result.SelectedIDs, "FUN-C") {
		t.Fatalf("普通样本 FUN-C 的跳过请求应生效")
	}
	for _, exclusion := range result.Exclusions {
		if exclusion.Security {
			t.Fatalf("排除清单里不允许出现安全样本：%v", exclusion)
		}
	}
}

func TestHistoryWindowRespected(t *testing.T) {
	history := []domain.HistoryFailure{
		{SampleID: "FUN-B", At: testNow().Add(-10 * 24 * time.Hour), Detail: "近期失败"},
		{SampleID: "FUN-C", At: testNow().Add(-40 * 24 * time.Hour), Detail: "过旧失败"},
	}
	sel := New(testSamples(), testGraph(), history, testNow())
	result := sel.Select(domain.ChangeRequest{ChangeID: "C3"})

	if !contains(result.SelectedIDs, "FUN-B") {
		t.Fatalf("近期历史失败的 FUN-B 应强制入选")
	}
	if contains(result.SelectedIDs, "FUN-C") {
		t.Fatalf("超出 30 天窗口的历史失败不应触发入选")
	}
}

func contains(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}
