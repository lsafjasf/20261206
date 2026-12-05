// Package auth provides a small local permission model used by the
// HTTP layer. Identity is taken from the X-User-ID header; roles come
// from a static mock directory.
package auth

import (
	"fmt"

	"github.com/lsafjasf/20261206/internal/model"
)

// Role identifies what a user may do.
type Role string

const (
	RoleReviewer    Role = "reviewer"
	RoleCoordinator Role = "coordinator"
)

// Action enumerates protected operations.
type Action string

const (
	ActionView      Action = "view"
	ActionRelocate  Action = "relocate"
	ActionConfirm   Action = "confirm"
	ActionViewBatch Action = "view_batch"
)

// Directory is the static mock user directory.
type Directory struct {
	roles map[string]Role
}

// NewDirectory builds the directory from mock document membership.
func NewDirectory(doc model.Document) *Directory {
	d := &Directory{roles: map[string]Role{}}
	for _, u := range doc.Reviewers {
		d.roles[u] = RoleReviewer
	}
	for _, u := range doc.Coordinators {
		d.roles[u] = RoleCoordinator
	}
	return d
}

// RoleOf returns the user's role.
func (d *Directory) RoleOf(userID string) (Role, bool) {
	r, ok := d.roles[userID]
	return r, ok
}

// Authorize checks whether userID may perform action against a version
// of the given kind. Scanned versions are restricted to coordinators.
func (d *Directory) Authorize(userID string, action Action, kind model.DocumentKind) error {
	role, ok := d.roles[userID]
	if !ok {
		return fmt.Errorf("未知用户 %q", userID)
	}
	if kind == model.KindScanned && role != RoleCoordinator {
		return fmt.Errorf("扫描版样本仅限协调人访问，当前角色 %s", role)
	}
	switch action {
	case ActionView, ActionViewBatch:
		return nil
	case ActionRelocate, ActionConfirm:
		if role != RoleCoordinator {
			return fmt.Errorf("操作 %s 需要协调人权限，当前角色 %s", action, role)
		}
		return nil
	default:
		return fmt.Errorf("未知操作 %q", action)
	}
}
