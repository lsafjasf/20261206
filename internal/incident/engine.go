package incident

import (
	"fmt"
	"sort"
	"strings"
)

// Engine 对案例库执行三维匹配并做证据门控。
type Engine struct {
	flagged map[string]bool
}

func NewEngine() *Engine {
	return &Engine{flagged: make(map[string]bool)}
}

// MarkMismatch 标记某案例为误匹配，后续结果会带标记并降权。
func (e *Engine) MarkMismatch(caseID string) {
	e.flagged[caseID] = true
}

// Match 对全部候选案例执行检索。
func (e *Engine) Match(req SearchRequest, cases []IncidentCase) (SearchResult, []CaseMatch) {
	eventVer, err := ParseVersion(req.ServiceVersion)
	if err != nil {
		eventVer = Version{}
	}
	reqSymptoms := symptomCodes(req.Symptoms)
	reqSet := toSet(reqSymptoms)

	var matches, counters []CaseMatch
	for _, c := range cases {
		if c.Deprecated || !strings.EqualFold(c.Service, req.Service) {
			continue
		}
		// 按服务接口隔离：指定接口时，其他接口案例只作反例，不混入匹配分组。
		crossInterface := req.Interface != "" && c.Interface != req.Interface
		caseSet := toSet(c.SymptomCodes())
		symScore := jaccard(reqSymptoms, c.SymptomCodes())
		if symScore == 0 {
			continue // 无共同症状不进入相似候选
		}
		ts, withinWindow := timeScore(req, c)
		relation, verScore := VersionIncompatible, 0.0
		if candVer, perr := ParseVersion(c.ServiceVersion); perr == nil && err == nil {
			relation, verScore = Relate(eventVer, candVer)
		}
		total := symScore*weightSymptom + verScore*weightVersion + ts*weightTime
		if e.flagged[c.ID] {
			total *= 0.5
		}

		shared := intersect(reqSet, caseSet)
		similar := buildSimilarPoints(c, shared, relation, verScore, withinWindow)
		counter := buildCounterPoints(req, c, reqSet, caseSet, relation, withinWindow, total)
		if crossInterface {
			counter = append(counter, "服务接口不同（案例 "+c.Interface+" vs 事件 "+req.Interface+"），接口语义与版本演进不可直接类比")
		}
		if e.flagged[c.ID] {
			counter = append(counter, "该案例已被人工标记为误匹配，结果已降权，禁止据此下根因结论")
		}

		match := CaseMatch{
			CaseID: c.ID, Title: c.Title, Service: c.Service,
			ServiceVersion: c.ServiceVersion, Interface: c.Interface,
			SimilarPoints: similar, CounterPoints: counter,
			Score: ScoreBreakdown{
				Symptom: round2(symScore), Version: round2(verScore),
				Time: round2(ts), Total: round2(total),
			},
			HistoricalRootCause:   c.RootCause,
			RootCauseTransferable: relation == VersionSame && verScore == 1,
			LeaseCheck:            checkLease(req, c),
			Source:                c.Source,
			MismatchFlagged:       e.flagged[c.ID],
		}
		// 同接口案例按阈值进入匹配；误匹配标记案例降权但保留可见；
		// 跨接口案例只进反例集合。
		if crossInterface {
			counters = append(counters, match)
		} else if total >= matchThreshold || e.flagged[c.ID] {
			matches = append(matches, match)
		}
	}

	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].Score.Total != matches[j].Score.Total {
			return matches[i].Score.Total > matches[j].Score.Total
		}
		return matches[i].CaseID < matches[j].CaseID
	})

	// 反例：同接口下根因不同于该接口最高分案例的案例、主版本不兼容案例，
	// 或案例发生时租约已过期的案例，显式提示"相同症状不等于相同根因"，
	// 防止旧事故根因被直接套用到新事件。
	primaryCauseByInterface := make(map[string]string)
	for _, m := range matches {
		if _, ok := primaryCauseByInterface[m.Interface]; !ok {
			primaryCauseByInterface[m.Interface] = m.HistoricalRootCause.Summary
		}
	}
	for _, m := range matches {
		primary := primaryCauseByInterface[m.Interface]
		differentCause := m.HistoricalRootCause.Summary != "" &&
			m.HistoricalRootCause.Summary != primary
		leaseExpired := m.LeaseCheck != nil && m.LeaseCheck.ExpiredAtEventTime
		if differentCause || hasIncompatiblePoint(m.CounterPoints) || leaseExpired {
			counters = append(counters, m)
		}
	}

	groups := groupByInterface(matches)
	result := SearchResult{
		EventID: req.EventID, Groups: groups,
		CounterExamples: dedupeCounters(counters),
		Evidence:        evaluateEvidence(req, matches),
	}
	result.RecommendedSteps = recommendSteps(req, result.Evidence, matches)
	return result, matches
}

func symptomCodes(ss []Symptom) []string {
	out := make([]string, 0, len(ss))
	for _, s := range ss {
		out = append(out, s.Code)
	}
	return out
}

func intersect(a, b map[string]struct{}) []string {
	var out []string
	for x := range a {
		if _, ok := b[x]; ok {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

func round2(v float64) float64 {
	return float64(int(v*100+0.5)) / 100
}

func hasIncompatiblePoint(points []string) bool {
	for _, p := range points {
		if strings.Contains(p, "破坏性变更") {
			return true
		}
	}
	return false
}

func buildSimilarPoints(c IncidentCase, shared []string, rel VersionRelation, verScore float64, withinWindow bool) []string {
	points := []string{"共同症状: " + strings.Join(shared, ", ")}
	points = append(points, fmt.Sprintf("版本关系: %s (案例 %s)", rel, c.ServiceVersion))
	if withinWindow {
		points = append(points, "案例发生时间落在配置时间窗内")
	}
	if c.Lease != nil {
		points = append(points, "可核对资源租约: "+c.Lease.ResourceID)
	}
	return points
}

func buildCounterPoints(req SearchRequest, c IncidentCase, reqSet, caseSet map[string]struct{}, rel VersionRelation, withinWindow bool, total float64) []string {
	var points []string
	if extra := minus(caseSet, reqSet); len(extra) > 0 {
		points = append(points, "案例独有症状: "+strings.Join(extra, ", "))
	}
	if missing := minus(reqSet, caseSet); len(missing) > 0 {
		points = append(points, "事件独有症状(案例未记录): "+strings.Join(missing, ", "))
	}
	if rel == VersionIncompatible {
		points = append(points, "主版本不同，服务接口可能存在破坏性变更，根因不可直接套用")
	}
	if req.TimeWindowDays > 0 && !withinWindow {
		points = append(points, "案例发生时间超出时间窗，环境差异需重新评估")
	}
	if total < matchThreshold {
		points = append(points, fmt.Sprintf("综合分 %.2f 低于阈值 %.2f，仅作弱参考", total, matchThreshold))
	}
	return points
}

func groupByInterface(matches []CaseMatch) []InterfaceGroup {
	order := make([]string, 0)
	bucket := make(map[string][]CaseMatch)
	for _, m := range matches {
		key := m.Interface
		if key == "" {
			key = "(unknown)"
		}
		if _, ok := bucket[key]; !ok {
			order = append(order, key)
		}
		bucket[key] = append(bucket[key], m)
	}
	groups := make([]InterfaceGroup, 0, len(order))
	for _, key := range order {
		groups = append(groups, InterfaceGroup{Interface: key, Matches: bucket[key]})
	}
	return groups
}

func dedupeCounters(cs []CaseMatch) []CaseMatch {
	seen := make(map[string]int)
	out := make([]CaseMatch, 0, len(cs))
	for _, c := range cs {
		if i, ok := seen[c.CaseID]; ok {
			if c.Score.Total > out[i].Score.Total {
				out[i] = c
			}
			continue
		}
		seen[c.CaseID] = len(out)
		out = append(out, c)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CaseID < out[j].CaseID })
	return out
}
