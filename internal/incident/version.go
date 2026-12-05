package incident

import (
	"errors"
	"strconv"
	"strings"
)

// Version 是仅支持 major.minor.patch 与可选预发布标签的轻量语义版本。
type Version struct {
	Major int
	Minor int
	Patch int
	Pre   string
	Raw   string
}

// ParseVersion 解析形如 "1.24.3"、"v2.0.1-rc1" 的版本号。
func ParseVersion(s string) (Version, error) {
	raw := s
	s = strings.TrimPrefix(strings.TrimSpace(s), "v")
	if s == "" {
		return Version{}, errors.New("empty version")
	}
	pre := ""
	if idx := strings.IndexByte(s, '-'); idx >= 0 {
		pre = s[idx+1:]
		s = s[:idx]
	}
	parts := strings.Split(s, ".")
	if len(parts) == 0 || len(parts) > 3 {
		return Version{}, errors.New("invalid version: " + raw)
	}
	nums := []int{0, 0, 0}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return Version{}, errors.New("invalid version segment: " + raw)
		}
		nums[i] = n
	}
	return Version{Major: nums[0], Minor: nums[1], Patch: nums[2], Pre: pre, Raw: raw}, nil
}

// Compare 返回 -1/0/1。带预发布标签的版本低于同号正式版本。
func (v Version) Compare(o Version) int {
	for _, pair := range [][2]int{
		{v.Major, o.Major}, {v.Minor, o.Minor}, {v.Patch, o.Patch},
	} {
		if pair[0] != pair[1] {
			if pair[0] < pair[1] {
				return -1
			}
			return 1
		}
	}
	switch {
	case v.Pre == o.Pre:
		return 0
	case v.Pre == "":
		return 1
	case o.Pre == "":
		return -1
	default:
		if v.Pre < o.Pre {
			return -1
		}
		return 1
	}
}

// VersionRelation 描述候选版本相对事件版本的位置。
type VersionRelation string

const (
	VersionSame         VersionRelation = "same"
	VersionSameMinor    VersionRelation = "same_minor"
	VersionSameMajor    VersionRelation = "same_major"
	VersionDifferent    VersionRelation = "different"
	VersionIncompatible VersionRelation = "incompatible"
)

// Relate 判定两个版本的关系与匹配分。
// 完全一致 1.0；同 minor 的补丁差异 0.8；同 major 跨 minor 0.5；
// 不同 major 0.15（接口可能已破坏，作为反例候选）。
func Relate(event, candidate Version) (VersionRelation, float64) {
	switch {
	case event.Compare(candidate) == 0:
		return VersionSame, 1
	case event.Major == candidate.Major && event.Minor == candidate.Minor:
		return VersionSameMinor, 0.8
	case event.Major == candidate.Major:
		return VersionSameMajor, 0.5
	default:
		return VersionIncompatible, 0.15
	}
}
