package auth

import "testing"

func TestPermissionMatrix(t *testing.T) {
	if !Can(RoleOperator, PermWithdraw) || Can(RoleViewer, PermWithdraw) {
		t.Fatal("withdrawal must be operator-only")
	}
	if !Can(RoleAuditor, PermLeakRead) || Can(RoleReviewer, PermLeakRead) {
		t.Fatal("leak paths are auditor/operator-only")
	}
	if Can(RoleViewer, PermModelWrite) || !Can(RoleOperator, PermMockGenerate) {
		t.Fatal("model writes are forbidden; operators may generate mock copies")
	}
	if _, err := ParseRole("ghost"); err == nil {
		t.Fatal("unknown role must be rejected")
	}
	if _, err := ParseRole("auditor"); err != nil {
		t.Fatalf("auditor should parse: %v", err)
	}
}
