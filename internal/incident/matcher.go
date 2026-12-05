package incident

import (
	"sort"
	"strings"
	"time"
)

// 三维评分权重：症状主导，版本次之，时间窗辅助。
const (
	weightSymptom    = 0.5
	weightVersion    = 0.3
	weightTime       = 0.2
	matchThreshold   = 0.35
	defaultTimeScore = 0.5 // 关闭时间窗时的中性分
)

// jaccard 计算两个字符串集合的 Jaccard 相似度。
func jaccard(a, b []string) float64 {
	if len(a) == 0 || len(b) == 0 {
		return 0
	}
	set := make(map[string]struct{}, len(a))
	for _, x := range a {
		set[x] = struct{}{}
	}
	intersection := 0
	bset := make(map[string]struct{}, len(b))
	for _, x := range b {
		bset[x] = struct{}{}
		if _, ok := set[x]; ok {
			intersection++
		}
	}
	union := len(set) + len(bset) - intersection
	if union == 0 {
		return 0
	}
	return float64(intersection) / float64(union)
}

func toSet(xs []string) map[string]struct{} {
	m := make(map[string]struct{}, len(xs))
	for _, x := range xs {
		m[x] = struct{}{}
	}
	return m
}

func minus(a, b map[string]struct{}) []string {
	var out []string
	for x := range a {
		if _, ok := b[x]; !ok {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

// timeScore 判定案例是否落在事件时间窗内。
func timeScore(req SearchRequest, c IncidentCase) (float64, bool) {
	if req.TimeWindowDays <= 0 {
		return defaultTimeScore, false
	}
	delta := req.OccurredAt.Sub(c.OccurredAt)
	if delta < 0 {
		delta = -delta
	}
	within := delta <= time.Duration(req.TimeWindowDays)*24*time.Hour
	if within {
		return 1, true
	}
	return 0, false
}

// checkLease 核对案例的资源租约与失败记录。
func checkLease(req SearchRequest, c IncidentCase) *LeaseCheck {
	if c.Lease == nil {
		return nil
	}
	lc := &LeaseCheck{ResourceID: c.Lease.ResourceID}
	// 以案例自身的发生时刻判断租约是否有效。
	lc.ExpiredAtEventTime = c.OccurredAt.After(c.Lease.ExpiresAt)
	lc.LeaseConsistent = !lc.ExpiredAtEventTime &&
		strings.EqualFold(c.Lease.Status, "active")
	for _, f := range c.Failures {
		lc.FailureRecords = append(lc.FailureRecords, f.ID)
	}
	switch {
	case req.ResourceID != "" && req.ResourceID != c.Lease.ResourceID:
		lc.Notes = "事件资源 " + req.ResourceID + " 与案例资源 " + c.Lease.ResourceID + " 不一致"
		lc.LeaseConsistent = false
	case lc.ExpiredAtEventTime:
		lc.Notes = "案例发生时租约已过期，根因可能源于租约失效而非代码缺陷"
	case len(lc.FailureRecords) > 0:
		lc.Notes = "存在资源失败记录，需先排除基础设施因素"
	}
	return lc
}
