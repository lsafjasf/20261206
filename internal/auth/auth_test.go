package auth

import (
	"testing"

	"github.com/lsafjasf/20261206/internal/mock"
	"github.com/lsafjasf/20261206/internal/model"
)

func TestAuthorize(t *testing.T) {
	dir := NewDirectory(mock.NewDocument())

	cases := []struct {
		name    string
		user    string
		action  Action
		kind    model.DocumentKind
		wantErr bool
	}{
		{"reviewer views digital", "alice", ActionView, model.KindDigital, false},
		{"reviewer views reflow", "alice", ActionView, model.KindReflow, false},
		{"reviewer blocked from scanned", "alice", ActionView, model.KindScanned, true},
		{"coordinator views scanned", "carol", ActionView, model.KindScanned, false},
		{"reviewer cannot relocate", "bob", ActionRelocate, model.KindDigital, true},
		{"coordinator can relocate", "carol", ActionRelocate, model.KindReflow, false},
		{"coordinator cannot relocate scanned for reviewer", "bob", ActionRelocate, model.KindScanned, true},
		{"unknown user", "mallory", ActionView, model.KindDigital, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := dir.Authorize(tc.user, tc.action, tc.kind)
			if (err != nil) != tc.wantErr {
				t.Fatalf("err=%v, wantErr=%v", err, tc.wantErr)
			}
		})
	}
}
