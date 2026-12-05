package mock

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"regionpolicy/internal/domain"
)

func LoadPolicy(path string) (*domain.Policy, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取 mock 政策文件 %s: %w", path, err)
	}
	var policy domain.Policy
	if err := json.Unmarshal(data, &policy); err != nil {
		return nil, fmt.Errorf("解析 mock 政策 JSON: %w", err)
	}
	Normalize(&policy)
	if err := Validate(&policy); err != nil {
		return nil, err
	}
	return &policy, nil
}

func Normalize(policy *domain.Policy) {
	policy.ID = strings.TrimSpace(policy.ID)
	policy.Name = strings.TrimSpace(policy.Name)
	for i := range policy.Regions {
		policy.Regions[i].Code = strings.ToUpper(strings.TrimSpace(policy.Regions[i].Code))
		policy.Regions[i].Name = strings.TrimSpace(policy.Regions[i].Name)
	}
	for i := range policy.Versions {
		version := &policy.Versions[i]
		version.ID = strings.TrimSpace(version.ID)
		version.PolicyID = policy.ID
		version.Region = strings.ToUpper(strings.TrimSpace(version.Region))
		version.RegionName = strings.TrimSpace(version.RegionName)
		version.Title = strings.TrimSpace(version.Title)
		version.EffectiveFrom = strings.TrimSpace(version.EffectiveFrom)
		version.EffectiveTo = strings.TrimSpace(version.EffectiveTo)
		version.Supersedes = strings.TrimSpace(version.Supersedes)
		version.SupersededBy = strings.TrimSpace(version.SupersededBy)
		if version.RecordStatus == "" {
			version.RecordStatus = domain.RecordStatusActive
		}
		if version.ProcessingStatus == "" {
			version.ProcessingStatus = domain.StatusVerified
		}
		for j := range version.Clauses {
			clause := &version.Clauses[j]
			clause.ID = strings.TrimSpace(clause.ID)
			clause.Key = strings.TrimSpace(clause.Key)
			clause.Title = strings.TrimSpace(clause.Title)
			clause.Text = strings.TrimSpace(clause.Text)
			if clause.ProcessingStatus == "" {
				clause.ProcessingStatus = domain.StatusVerified
			}
			if clause.Source.Article == "" {
				clause.Source.Article = clause.Article
			}
		}
	}
}

func Validate(policy *domain.Policy) error {
	if policy.ID == "" {
		return domain.NewValidationError("mock 政策缺少 id")
	}
	if policy.Name == "" {
		return domain.NewValidationError("mock 政策 %s 缺少名称", policy.ID)
	}
	if len(policy.Regions) == 0 {
		return domain.NewValidationError("mock 政策 %s 缺少地区目录", policy.ID)
	}
	if len(policy.Versions) == 0 {
		return domain.NewValidationError("mock 政策 %s 缺少版本", policy.ID)
	}
	regions := make(map[string]bool, len(policy.Regions))
	for _, region := range policy.Regions {
		if region.Code == "" || region.Name == "" {
			return domain.NewValidationError("地区目录必须同时包含 code 和 name")
		}
		regions[region.Code] = true
	}
	versions := make(map[string]domain.Version, len(policy.Versions))
	clauseIDs := make(map[string]string)
	for _, version := range policy.Versions {
		if version.ID == "" {
			return domain.NewValidationError("存在缺少 id 的政策版本")
		}
		if _, exists := versions[version.ID]; exists {
			return domain.NewValidationError("政策版本 ID 重复: %s", version.ID)
		}
		versions[version.ID] = version
		if !regions[version.Region] {
			return domain.NewValidationError("版本 %s 使用未登记地区 %s", version.ID, version.Region)
		}
		if _, err := domain.ParseDate(version.EffectiveFrom); err != nil {
			return domain.NewValidationError("版本 %s 生效日期无效: %v", version.ID, err)
		}
		if version.EffectiveTo != "" {
			to, err := domain.ParseDate(version.EffectiveTo)
			if err != nil {
				return domain.NewValidationError("版本 %s 失效日期无效: %v", version.ID, err)
			}
			from, _ := domain.ParseDate(version.EffectiveFrom)
			if to.Before(from) {
				return domain.NewValidationError("版本 %s 生效区间倒置", version.ID)
			}
		}
		if len(version.Clauses) == 0 {
			return domain.NewValidationError("版本 %s 没有条款", version.ID)
		}
		for _, clause := range version.Clauses {
			if clause.ID == "" || clause.Key == "" || clause.Text == "" {
				return domain.NewValidationError("版本 %s 存在缺少 id/key/text 的条款", version.ID)
			}
			if previous, exists := clauseIDs[clause.ID]; exists {
				return domain.NewValidationError("条款 ID %s 在版本 %s 与 %s 重复", clause.ID, previous, version.ID)
			}
			clauseIDs[clause.ID] = version.ID
		}
	}
	for _, version := range policy.Versions {
		if version.Supersedes != "" {
			target, ok := versions[version.Supersedes]
			if !ok {
				return domain.NewValidationError("版本 %s 的 supersedes 指向不存在版本 %s", version.ID, version.Supersedes)
			}
			if target.Region != version.Region {
				return domain.NewValidationError("版本 %s 不能替代其他地区版本 %s", version.ID, version.Supersedes)
			}
		}
		if version.SupersededBy != "" {
			target, ok := versions[version.SupersededBy]
			if !ok {
				return domain.NewValidationError("版本 %s 的 supersededBy 指向不存在版本 %s", version.ID, version.SupersededBy)
			}
			if target.Region != version.Region {
				return domain.NewValidationError("版本 %s 的替代版本跨区: %s", version.ID, version.SupersededBy)
			}
		}
	}
	return nil
}
