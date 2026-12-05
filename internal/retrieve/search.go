package retrieve

import (
	"math"
	"sort"
	"strings"
	"unicode"

	"regionpolicy/internal/domain"
)

var excludedClauseStatuses = map[string]bool{
	domain.StatusRetracted:       true,
	domain.StatusRejected:        true,
	domain.StatusQuarantined:     true,
	domain.RecordStatusWithdrawn: true,
}

func Tokenize(text string) []string {
	text = strings.ToLower(strings.TrimSpace(text))
	var tokens []string
	var latin strings.Builder
	var cjk []rune
	flushLatin := func() {
		if latin.Len() > 0 {
			tokens = append(tokens, latin.String())
			latin.Reset()
		}
	}
	flushCJK := func() {
		if len(cjk) == 0 {
			return
		}
		word := string(cjk)
		if len([]rune(word)) <= 8 {
			tokens = append(tokens, word)
		}
		runes := cjk
		for _, r := range runes {
			tokens = append(tokens, string(r))
		}
		for i := 0; i+1 < len(runes); i++ {
			tokens = append(tokens, string(runes[i:i+2]))
		}
		cjk = nil
	}
	for _, r := range text {
		switch {
		case unicode.Is(unicode.Han, r):
			flushLatin()
			cjk = append(cjk, r)
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			flushCJK()
			latin.WriteRune(r)
		default:
			flushLatin()
			flushCJK()
		}
	}
	flushLatin()
	flushCJK()
	return dedupStrings(tokens)
}

func containsAny(text string, terms ...string) bool {
	text = strings.ToLower(text)
	for _, term := range terms {
		if term != "" && strings.Contains(text, strings.ToLower(term)) {
			return true
		}
	}
	return false
}

func ScoreClause(question string, clause domain.Clause) float64 {
	query := strings.ToLower(question)
	metricLabel := ""
	if clause.Metric != nil {
		metricLabel = clause.Metric.Label
	}
	searchable := strings.ToLower(strings.Join([]string{
		clause.Title, clause.Text, clause.Key, clause.Article,
		metricLabel, strings.Join(clause.Tags, " "),
	}, " "))

	score := 0.0
	for _, token := range Tokenize(question) {
		if len([]rune(token)) == 1 && unicode.Is(unicode.Han, []rune(token)[0]) {
			if strings.Contains(searchable, token) {
				score += 0.35
			}
			continue
		}
		if strings.Contains(clause.Title, token) {
			score += 10
		}
		if containsAny(strings.Join(clause.Tags, " "), token) {
			score += 9
		}
		if clause.Metric != nil && (strings.Contains(strings.ToLower(clause.Metric.Label), token) ||
			strings.Contains(strings.ToLower(clause.Metric.Key), token)) {
			score += 12
		}
		if strings.Contains(strings.ToLower(clause.Text), token) {
			if len(token) >= 2 {
				score += 3.5
			} else {
				score += 1
			}
		}
	}

	intentBonuses := map[string]float64{
		"base.lower": 0, "base.upper": 0, "rate.min": 0, "rate.max": 0,
	}
	if containsAny(query, "基数下限", "下限") && containsAny(query, "基数", "缴存基数") {
		intentBonuses["base.lower"] += 18
	}
	if containsAny(query, "基数上限", "上限") && containsAny(query, "基数", "缴存基数") {
		intentBonuses["base.upper"] += 18
	}
	if containsAny(query, "比例下限", "最低比例", "最低缴存比例") || (containsAny(query, "比例") && containsAny(query, "下限", "最低")) {
		intentBonuses["rate.min"] += 16
	}
	if containsAny(query, "比例上限", "最高比例", "最高缴存比例") || (containsAny(query, "比例") && containsAny(query, "上限", "最高")) {
		intentBonuses["rate.max"] += 16
	}
	if clause.Metric != nil {
		score += intentBonuses[clause.Metric.Key]
		if clause.Metric.Value != "" && strings.Contains(query, strings.ToLower(clause.Metric.Value)) {
			score += 22
		}
		if clause.Metric.Unit == "%" && containsAny(query, clause.Metric.Value+"%", clause.Metric.Value+"％") {
			score += 18
		}
	}
	if containsAny(query, "生效期", "有效期", "执行期间", "替代", "废止") && clause.Key == "rule.period" {
		score += 12
	}
	if clause.ProcessingStatus == domain.StatusPendingReview {
		score -= 2
	}
	return math.Round(score*10) / 10
}

func EnrichSource(version domain.Version, clause domain.Clause) domain.Source {
	source := clause.Source
	if source.Name == "" {
		source.Name = version.Source.Name
	}
	if source.Issuer == "" {
		source.Issuer = version.Source.Issuer
	}
	if source.DocNo == "" {
		source.DocNo = version.Source.DocNo
	}
	if source.Article == "" {
		source.Article = clause.Article
	}
	if source.URL == "" {
		source.URL = version.Source.URL
	}
	if source.PublishedAt == "" {
		source.PublishedAt = version.Source.PublishedAt
	}
	if source.RetrievedAt == "" {
		source.RetrievedAt = version.Source.RetrievedAt
	}
	return source
}

func ToEvidence(policy *domain.Policy, view domain.ScopeView, version domain.Version, clause domain.Clause, score float64) domain.Evidence {
	return domain.Evidence{
		ClauseID:         clause.ID,
		ClauseKey:        clause.Key,
		Article:          clause.Article,
		Title:            clause.Title,
		Text:             clause.Text,
		Tags:             append([]string(nil), clause.Tags...),
		ProcessingStatus: clause.ProcessingStatus,
		Metric:           clause.Metric,
		Score:            score,
		Source:           EnrichSource(version, clause),
		PolicyID:         policy.ID,
		PolicyName:       policy.Name,
		Region:           version.Region,
		RegionName:       view.RegionName,
		VersionID:        version.ID,
		Version:          version.Version,
		VersionTitle:     version.Title,
		EffectiveFrom:    version.EffectiveFrom,
		ScopeState:       view.State,
	}
}

func Search(policy *domain.Policy, views []domain.ScopeView, question string, limit int) []domain.Evidence {
	byID := make(map[string]domain.Version, len(policy.Versions))
	for _, version := range policy.Versions {
		byID[version.ID] = version
	}
	evidences := make([]domain.Evidence, 0)
	query := strings.TrimSpace(question)
	for _, view := range views {
		if !view.Applicable {
			continue
		}
		version, ok := byID[view.VersionID]
		if !ok {
			continue
		}
		for _, clause := range version.Clauses {
			if excludedClauseStatuses[clause.ProcessingStatus] {
				continue
			}
			score := 1.0
			if query != "" {
				score = ScoreClause(query, clause)
				if score <= 0 {
					continue
				}
			}
			evidences = append(evidences, ToEvidence(policy, view, version, clause, score))
		}
	}
	sort.SliceStable(evidences, func(i, j int) bool {
		if evidences[i].Score != evidences[j].Score {
			return evidences[i].Score > evidences[j].Score
		}
		if evidences[i].VersionID != evidences[j].VersionID {
			return evidences[i].VersionID < evidences[j].VersionID
		}
		return evidences[i].ClauseID < evidences[j].ClauseID
	})
	if limit > 0 && len(evidences) > limit {
		evidences = evidences[:limit]
	}
	return evidences
}

func BuildDimensions(policy *domain.Policy, views []domain.ScopeView) []domain.Dimension {
	byID := make(map[string]domain.Version, len(policy.Versions))
	for _, version := range policy.Versions {
		byID[version.ID] = version
	}
	dimensions := make([]domain.Dimension, 0)
	for _, view := range views {
		if !view.Applicable {
			continue
		}
		version, ok := byID[view.VersionID]
		if !ok {
			continue
		}
		for _, clause := range version.Clauses {
			if clause.Metric == nil || excludedClauseStatuses[clause.ProcessingStatus] {
				continue
			}
			dimensions = append(dimensions, domain.Dimension{
				Key:        clause.Metric.Key,
				Label:      clause.Metric.Label,
				Value:      clause.Metric.Value,
				Unit:       clause.Metric.Unit,
				Region:     version.Region,
				RegionName: view.RegionName,
				VersionID:  version.ID,
				Version:    version.Version,
				ClauseID:   clause.ID,
				Source:     EnrichSource(version, clause),
			})
		}
	}
	sort.SliceStable(dimensions, func(i, j int) bool {
		if dimensions[i].Region != dimensions[j].Region {
			return dimensions[i].Region < dimensions[j].Region
		}
		if dimensions[i].Key != dimensions[j].Key {
			return dimensions[i].Key < dimensions[j].Key
		}
		if dimensions[i].VersionID != dimensions[j].VersionID {
			return dimensions[i].VersionID < dimensions[j].VersionID
		}
		return dimensions[i].ClauseID < dimensions[j].ClauseID
	})
	return dimensions
}

func PendingWarnings(evidences []domain.Evidence) []string {
	warnings := make([]string, 0)
	seen := make(map[string]struct{})
	for _, evidence := range evidences {
		if evidence.ProcessingStatus != domain.StatusPendingReview {
			continue
		}
		key := evidence.ClauseID
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		warnings = append(warnings, "证据 "+evidence.ClauseID+" 处理状态为 pending_review（待复核），来源："+
			evidence.Source.Name+" / "+evidence.Source.DocNo+"，引用前请核对。")
	}
	sort.Strings(warnings)
	return warnings
}

func CleanClauseText(text string) string {
	text = strings.TrimSpace(text)
	text = strings.TrimRight(text, "。！？；;.!?；")
	return text
}

func Citation(evidence domain.Evidence) string {
	parts := []string{evidence.Source.Issuer}
	if evidence.Source.DocNo != "" {
		parts = append(parts, evidence.Source.DocNo)
	}
	if evidence.Source.Article != "" {
		parts = append(parts, evidence.Source.Article)
	}
	return strings.Join(nonEmpty(parts), " ")
}

func nonEmpty(values []string) []string {
	result := make([]string, 0, len(values))
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			result = append(result, strings.TrimSpace(value))
		}
	}
	return result
}
