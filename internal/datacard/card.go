package datacard

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"
)

func ratio(part, total int) float64 {
	if total <= 0 {
		return 0
	}
	return math.Round(float64(part)/float64(total)*10000) / 10000
}

func appendUniqueSources(dst []SourceRef, sources ...SourceRef) []SourceRef {
	seen := make(map[string]struct{}, len(dst))
	for _, source := range dst {
		seen[source.Type+"|"+source.ID+"|"+source.URI] = struct{}{}
	}
	for _, source := range sources {
		key := source.Type + "|" + source.ID + "|" + source.URI
		if _, ok := seen[key]; ok {
			continue
		}
		seen[key] = struct{}{}
		dst = append(dst, source)
	}
	return dst
}

func segmentSource(base SourceRef, field, segment string) SourceRef {
	clone := base
	clone.ID = base.ID + "#" + field + "#" + segment
	return clone
}

func BuildCard(dataset DatasetSeed, version SchemaVersion, generation int64, active bool,
	reason, status string, seed *Seed, now time.Time, overrides map[string]Provenance) DataCard {
	card := DataCard{
		CardID:              CardKey(dataset.Dataset, version.Version),
		Dataset:             dataset.Dataset,
		SchemaVersion:       version.Version,
		ParentVersion:       version.ParentVersion,
		Generation:          generation,
		Status:              status,
		Active:              active,
		RecomputeReason:     reason,
		SchemaHash:          SchemaHash(version),
		ChangeSummary:       version.ChangeSummary,
		GeneratedAt:         now,
		Sources:             []SourceRef{},
		AnomalyDistribution: []AnomalyBucket{},
		Fields:              []FieldCard{},
	}

	if version.ParentVersion != "" {
		for _, parent := range dataset.Versions {
			if parent.Version == version.ParentVersion {
				diff := CompareSchemas(parent, version, now)
				card.Diff = &diff
				break
			}
		}
	}
	unitChanges := UnitChangeMap(card.Diff)
	mockVersion := seed.Mock.Versions[version.Version]
	mockSource := seed.Mock.Source
	mockSource.ID = seed.Mock.Source.ID + "#" + version.Version
	card.Sources = appendUniqueSources(card.Sources, version.ChangeSource, mockSource)

	severityCounts := map[string]int{}
	missingTotal := 0
	anomalyTotal := 0
	aggregate := map[string]*AnomalyBucket{}

	for _, field := range version.Fields {
		fieldCard := buildFieldCard(field, version, mockVersion, mockSource,
			unitChanges[field.Name], overrides, now, seed.Mock.AnomalyCatalog)
		card.Fields = append(card.Fields, fieldCard)
		missingTotal += fieldCard.MissingStats.Missing
		for _, issue := range fieldCard.QualityIssues {
			severityCounts[issue.Severity]++
		}
		for _, bucket := range fieldCard.AnomalyDistribution {
			anomalyTotal += bucket.Count
			current, ok := aggregate[bucket.Code]
			if !ok {
				bucket.Share = 0
				aggregate[bucket.Code] = &bucket
				continue
			}
			current.Count += bucket.Count
		}
	}

	for _, bucket := range aggregate {
		bucket.Share = ratio(bucket.Count, anomalyTotal)
		card.AnomalyDistribution = append(card.AnomalyDistribution, *bucket)
	}
	sort.Slice(card.AnomalyDistribution, func(i, j int) bool {
		if card.AnomalyDistribution[i].Count != card.AnomalyDistribution[j].Count {
			return card.AnomalyDistribution[i].Count > card.AnomalyDistribution[j].Count
		}
		return card.AnomalyDistribution[i].Code < card.AnomalyDistribution[j].Code
	})

	card.QualitySummary = QualitySummary{
		SampleSize:           mockVersion.SampleSize,
		MissingTotal:         missingTotal,
		AnomalyTotal:         anomalyTotal,
		IssueCountBySeverity: severityCounts,
	}
	return card
}

func buildFieldCard(field FieldSchema, version SchemaVersion, mockVersion MockVersion,
	mockSource SourceRef, unitChange UnitChange, overrides map[string]Provenance,
	now time.Time, catalog map[string]AnomalyCatalogItem) FieldCard {
	quality := mockVersion.Fields[field.Name]
	total := quality.Total
	if total <= 0 {
		total = mockVersion.SampleSize
	}
	missing := quality.Missing
	present := total - missing
	if present < 0 {
		present = 0
	}
	missingRate := ratio(missing, total)

	meaningSource := segmentSource(version.ChangeSource, field.Name, "meaning")
	meaning := Provenance{Value: field.Meaning, Source: meaningSource, UpdatedAt: version.PublishedAt}
	if override, ok := overrides[OverrideKey(version.Dataset, version.Version, field.Name, string(SegmentMeaning))]; ok {
		meaning = override
		meaning.Manual = true
	}

	sensitivitySource := segmentSource(version.ChangeSource, field.Name, "sensitivity")
	sensitivity := Provenance{Value: string(field.Sensitivity), Source: sensitivitySource, UpdatedAt: version.PublishedAt}
	if override, ok := overrides[OverrideKey(version.Dataset, version.Version, field.Name, string(SegmentSensitive))]; ok {
		sensitivity = override
		sensitivity.Manual = true
	}

	ownerSource := segmentSource(version.ChangeSource, field.Name, "owner")
	owner := Provenance{Value: field.Owner, Source: ownerSource, UpdatedAt: version.PublishedAt}
	if override, ok := overrides[OverrideKey(version.Dataset, version.Version, field.Name, string(SegmentOwner))]; ok {
		owner = override
		owner.Manual = true
	}

	var manualNote *Provenance
	if override, ok := overrides[OverrideKey(version.Dataset, version.Version, field.Name, string(SegmentManualNote))]; ok {
		note := override
		note.Manual = true
		manualNote = &note
	}

	statsSource := mockSource
	statsSource.ID = mockSource.ID + "#field:" + field.Name + "#missing"
	card := FieldCard{
		Name:        field.Name,
		DataType:    field.DataType,
		Unit:        field.Unit,
		Required:    field.Required,
		Deprecated:  field.Deprecated,
		Meaning:     meaning,
		Sensitivity: sensitivity,
		Owner:       owner,
		ManualNote:  manualNote,
		MissingStats: MissingStats{
			Total:       total,
			Present:     present,
			Missing:     missing,
			MissingRate: missingRate,
			ComputedAt:  now,
			Source:      statsSource,
		},
		AnomalyDistribution: []AnomalyBucket{},
		QualityIssues:       []QualityIssue{},
		Sources:             []SourceRef{},
		FieldHash:           FieldHash(field),
	}

	if unitChange.Field == field.Name {
		card.PreviousUnit = unitChange.FromUnit
		card.UnitChanged = true
	}
	card.Sources = appendUniqueSources(card.Sources, meaning.Source, sensitivity.Source, owner.Source, statsSource)
	if manualNote != nil {
		card.Sources = appendUniqueSources(card.Sources, manualNote.Source)
	}

	fieldAnomalyTotal := 0
	for _, anomaly := range quality.Anomalies {
		fieldAnomalyTotal += anomaly.Count
	}
	for _, anomaly := range quality.Anomalies {
		item := catalog[anomaly.Code]
		title := item.Title
		if title == "" {
			title = anomaly.Code
		}
		severity := item.Severity
		if severity == "" {
			severity = "medium"
		}
		recommendation := item.Recommendation
		bucket := AnomalyBucket{
			Code:           anomaly.Code,
			Title:          title,
			Severity:       severity,
			Recommendation: recommendation,
			Count:          anomaly.Count,
			Rate:           ratio(anomaly.Count, total),
			Share:          ratio(anomaly.Count, fieldAnomalyTotal),
		}
		card.AnomalyDistribution = append(card.AnomalyDistribution, bucket)
		card.QualityIssues = append(card.QualityIssues, QualityIssue{
			ID:       "issue:" + field.Name + ":" + anomaly.Code,
			Field:    field.Name,
			Code:     anomaly.Code,
			Severity: severity,
			Title:    title,
			Detail:   fmt.Sprintf("本地 mock 观测到 %d 次 %s；占样本 %.2f%%", anomaly.Count, title, bucket.Rate*100),
			Count:    anomaly.Count,
			Auto:     true,
			Source:   statsSource,
		})
	}
	sort.Slice(card.AnomalyDistribution, func(i, j int) bool {
		if card.AnomalyDistribution[i].Count != card.AnomalyDistribution[j].Count {
			return card.AnomalyDistribution[i].Count > card.AnomalyDistribution[j].Count
		}
		return card.AnomalyDistribution[i].Code < card.AnomalyDistribution[j].Code
	})

	card.QualityIssues = appendMissingIssues(card.QualityIssues, field, missing, total, missingRate, statsSource)
	if card.UnitChanged {
		card.QualityIssues = append(card.QualityIssues, QualityIssue{
			ID:       "issue:" + field.Name + ":UNIT_CHANGED",
			Field:    field.Name,
			Code:     "UNIT_CHANGED",
			Severity: "high",
			Title:    "字段单位发生变化",
			Detail: fmt.Sprintf("单位由 %q 变为 %q；数据卡已按新表结构重算，旧单位统计不得直接比较",
				card.PreviousUnit, field.Unit),
			Auto:   true,
			Source: version.ChangeSource,
		})
	}
	if field.Deprecated {
		card.QualityIssues = append(card.QualityIssues, QualityIssue{
			ID:       "issue:" + field.Name + ":DEPRECATED_FIELD",
			Field:    field.Name,
			Code:     "DEPRECATED_FIELD",
			Severity: "low",
			Title:    "字段已标记废弃",
			Detail:   "该字段仍在历史版本中保留；新版本删除后，回滚版本会重新生成对应数据卡。",
			Auto:     true,
			Source:   version.ChangeSource,
		})
	}
	if strings.TrimSpace(field.Owner) == "" {
		card.QualityIssues = append(card.QualityIssues, QualityIssue{
			ID: "issue:" + field.Name + ":OWNER_MISSING", Field: field.Name, Code: "OWNER_MISSING",
			Severity: "high", Title: "责任人缺失", Detail: "字段没有责任人，质量问题无法闭环。", Auto: true, Source: version.ChangeSource,
		})
	}
	if strings.TrimSpace(field.Meaning) == "" {
		card.QualityIssues = append(card.QualityIssues, QualityIssue{
			ID: "issue:" + field.Name + ":MEANING_MISSING", Field: field.Name, Code: "MEANING_MISSING",
			Severity: "medium", Title: "字段含义缺失", Detail: "数据说明文档缺少字段含义。", Auto: true, Source: version.ChangeSource,
		})
	}
	return card
}

func appendMissingIssues(issues []QualityIssue, field FieldSchema, missing, total int,
	rate float64, source SourceRef) []QualityIssue {
	if missing <= 0 {
		return issues
	}
	severity := "low"
	code := "MISSING_VALUES"
	title := "字段存在缺失值"
	if field.Required {
		severity = "medium"
		if rate >= 0.05 {
			severity = "high"
			code = "MISSING_RATE_HIGH"
			title = "必填字段缺失率过高"
		}
	}
	issues = append(issues, QualityIssue{
		ID:       "issue:" + field.Name + ":" + code,
		Field:    field.Name,
		Code:     code,
		Severity: severity,
		Title:    title,
		Detail:   fmt.Sprintf("缺失 %d/%d，缺失率 %.2f%%", missing, total, rate*100),
		Count:    missing,
		Auto:     true,
		Source:   source,
	})
	if field.Sensitivity == SensitivityPII || field.Sensitivity == SensitivityFinancial ||
		field.Sensitivity == SensitivityRestricted {
		issues = append(issues, QualityIssue{
			ID:       "issue:" + field.Name + ":SENSITIVE_MISSING",
			Field:    field.Name,
			Code:     "SENSITIVE_FIELD_MISSING",
			Severity: "high",
			Title:    "敏感字段存在缺失",
			Detail:   fmt.Sprintf("敏感等级为 %s 的字段缺失 %d 条，需核对采集与脱敏链路。", field.Sensitivity, missing),
			Count:    missing,
			Auto:     true,
			Source:   source,
		})
	}
	return issues
}
