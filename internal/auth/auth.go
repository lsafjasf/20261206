// Package auth defines roles and the permission matrix controlling which
// pipeline data each caller may receive in an export or API response.
package auth

import "errors"

type Role string

const (
	RoleAuditor  Role = "auditor"
	RoleOperator Role = "operator"
	RoleReviewer Role = "reviewer"
	RoleViewer   Role = "viewer"
)

// Permission enumerates every gated capability in the service.
type Permission string

const (
	PermIngest          Permission = "sample:ingest"
	PermClusterRead     Permission = "cluster:read"
	PermEvidenceRead    Permission = "evidence:read"
	PermLeakRead        Permission = "leak:read"
	PermWithdraw        Permission = "sample:withdraw"
	PermModelRead       Permission = "model:read"
	PermModelWrite      Permission = "model:write"
	PermExportSensitive Permission = "export:sensitive"
	PermMockGenerate    Permission = "mock:generate"
	PermBenchmarkRead   Permission = "benchmark:read"
)

var rolePermissions = map[Role]map[Permission]bool{
	RoleAuditor: {
		PermClusterRead: true, PermEvidenceRead: true, PermLeakRead: true,
		PermModelRead: true, PermExportSensitive: true, PermBenchmarkRead: true,
	},
	RoleOperator: {
		PermIngest: true, PermClusterRead: true, PermEvidenceRead: true,
		PermLeakRead: true, PermWithdraw: true, PermModelRead: true, PermModelWrite: true,
		PermMockGenerate: true, PermBenchmarkRead: true,
	},
	RoleReviewer: {
		PermClusterRead: true, PermEvidenceRead: true, PermModelRead: true,
		PermBenchmarkRead: true,
	},
	RoleViewer: {
		PermClusterRead: true, PermModelRead: true,
	},
}

// ParseRole validates a role string.
func ParseRole(s string) (Role, error) {
	r := Role(s)
	if _, ok := rolePermissions[r]; !ok {
		return "", errors.New("unknown role: " + s)
	}
	return r, nil
}

// Can reports whether a role holds a permission.
func Can(role Role, p Permission) bool {
	return rolePermissions[role][p]
}

// Permissions returns the full granted set, useful for export manifests.
func Permissions(role Role) []Permission {
	out := make([]Permission, 0, len(rolePermissions[role]))
	for p, ok := range rolePermissions[role] {
		if ok {
			out = append(out, p)
		}
	}
	return out
}
