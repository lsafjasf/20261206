package main

import (
	"fmt"
	"strconv"
	"strings"
)

// SafetyRule 限定某权限级别下某参数允许的最大数值或禁止取值。
// 多数票永远不能自动覆盖这些限制。
type SafetyRule struct {
	Permission string   `json:"permission"`
	Tool       string   `json:"tool"`
	Param      string   `json:"param"`
	Max        *float64 `json:"max,omitempty"`
	Forbidden  []string `json:"forbidden,omitempty"`
}

var safetyRules = []SafetyRule{
	{Permission: "readonly", Tool: "db", Param: "max_rows", Max: f64(1000)},
	{Permission: "readonly", Tool: "db", Param: "write", Forbidden: []string{"true", "1", "yes"}},
	{Permission: "standard", Tool: "db", Param: "max_rows", Max: f64(10000)},
	{Permission: "standard", Tool: "net", Param: "timeout_ms", Max: f64(30000)},
	{Permission: "readonly", Tool: "net", Param: "timeout_ms", Max: f64(5000)},
}

func f64(v float64) *float64 { return &v }

// CheckSafety 校验取值在给定权限下是否违反安全限制。
func CheckSafety(permission, tool, param, value string) (violation string, ok bool) {
	for _, r := range safetyRules {
		if r.Permission != permission || r.Tool != tool || r.Param != param {
			continue
		}
		if r.Max != nil {
			if n, err := strconv.ParseFloat(strings.TrimSpace(value), 64); err == nil && n > *r.Max {
				return fmt.Sprintf("超过权限 %s 对 %s.%s 的上限 %v", permission, tool, param, *r.Max), false
			}
		}
		for _, f := range r.Forbidden {
			if strings.EqualFold(strings.TrimSpace(value), f) {
				return fmt.Sprintf("权限 %s 禁止 %s.%s 取值为 %q", permission, tool, param, value), false
			}
		}
	}
	return "", true
}
