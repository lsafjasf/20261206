// Package domain defines the design-spec retrieval vocabulary: components,
// versions, applicability scope, evidence excerpts, design-draft references
// and version snapshots.
package domain

import (
	"errors"
	"time"
)

// DateLayout is the canonical calendar-date format used by all mock evidence.
const DateLayout = "2006-01-02"

// Platforms supported by the local mock. Scope is always explicit; a rule
// never inherits platform applicability from a similar component.
const (
	PlatformMobile  = "mobile"
	PlatformDesktop = "desktop"
)

// Evidence lifecycle status.
const (
	StatusActive     = "active"
	StatusSuperseded = "superseded"
	StatusDraft      = "draft"
)

// ErrUnknownComponent is returned when a query names a component id that is
// not registered. Similar ids are never treated as the same component.
var ErrUnknownComponent = errors.New("unknown component_id")

// Component is a stable design-system component identity. Component ids are
// the only key used for rule lookup; SimilarTo is informational metadata and
// must never drive rule sharing.
type Component struct {
	ComponentID    string   `json:"component_id"`
	Name           string   `json:"name"`
	Category       string   `json:"category"`
	CurrentVersion string   `json:"current_version"`
	Platforms      []string `json:"platforms"`
	SimilarTo      []string `json:"similar_to,omitempty"`
	Description    string   `json:"description"`
}

// Source is the traceable provenance of an excerpt.
type Source struct {
	DocID   string `json:"doc_id"`
	Path    string `json:"path"`
	Section string `json:"section"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
}

// Evidence is one versioned, scoped specification excerpt with a release
// date and an optional expiration (set when a newer revision supersedes it).
type Evidence struct {
	EvidenceID    string         `json:"evidence_id"`
	ComponentID   string         `json:"component_id"`
	Version       string         `json:"version"`
	ReleasedAt    string         `json:"released_at"`
	EffectiveFrom string         `json:"effective_from"`
	ExpiresAt     string         `json:"expires_at,omitempty"`
	SupersededBy  string         `json:"superseded_by,omitempty"`
	Status        string         `json:"status"`
	Platforms     []string       `json:"platforms"`
	Pages         []string       `json:"pages"`
	RuleKey       string         `json:"rule_key"`
	RuleName      string         `json:"rule_name"`
	Category      string         `json:"category"`
	Excerpt       string         `json:"excerpt"`
	Values        map[string]any `json:"values,omitempty"`
	ChangeNote    string         `json:"change_note,omitempty"`
	Source        Source         `json:"source"`
}

// ReleasedTime parses ReleasedAt.
func (e Evidence) ReleasedTime() (time.Time, error) {
	return time.ParseInLocation(DateLayout, e.ReleasedAt, time.Local)
}

// ExpiresTime parses ExpiresAt when present.
func (e Evidence) ExpiresTime() (time.Time, bool, error) {
	if e.ExpiresAt == "" {
		return time.Time{}, false, nil
	}
	t, err := time.ParseInLocation(DateLayout, e.ExpiresAt, time.Local)
	return t, true, err
}

// AppliesToPlatform reports whether the evidence explicitly covers platform.
func (e Evidence) AppliesToPlatform(platform string) bool {
	if platform == "" {
		return true
	}
	for _, p := range e.Platforms {
		if p == platform {
			return true
		}
	}
	return false
}

// AppliesToPage reports whether the evidence covers a page id ("*" = all).
func (e Evidence) AppliesToPage(pageID string) bool {
	for _, p := range e.Pages {
		if p == "*" || p == pageID {
			return true
		}
	}
	return false
}

// DraftRef is a design-draft reference to one component version plus a local
// asset whose checksum must be verified.
type DraftRef struct {
	RefID       string `json:"ref_id"`
	ComponentID string `json:"component_id"`
	Version     string `json:"version"`
	AssetPath   string `json:"asset_path"`
	SHA256      string `json:"sha256"`
	Role        string `json:"role,omitempty"`
}

// DesignDraft groups references found in one design file.
type DesignDraft struct {
	DraftID    string     `json:"draft_id"`
	Title      string     `json:"title"`
	Designer   string     `json:"designer,omitempty"`
	UpdatedAt  string     `json:"updated_at"`
	References []DraftRef `json:"references"`
}

// VersionSnapshot is an immutable frozen manifest of a component version's
// rule evidence. Digests are recomputed during validation.
type VersionSnapshot struct {
	SnapshotID     string   `json:"snapshot_id"`
	ComponentID    string   `json:"component_id"`
	Version        string   `json:"version"`
	ReleasedAt     string   `json:"released_at"`
	CreatedAt      string   `json:"created_at"`
	EvidenceIDs    []string `json:"evidence_ids"`
	RuleDigest     string   `json:"rule_digest"`
	SnapshotDigest string   `json:"snapshot_digest"`
}

// PageBinding pins a component version on an applicable page.
type PageBinding struct {
	ComponentID string `json:"component_id"`
	Version     string `json:"version"`
	Role        string `json:"role,omitempty"`
}

// Page is an applicable surface that consumes component rules.
type Page struct {
	PageID    string        `json:"page_id"`
	Name      string        `json:"name"`
	Platforms []string      `json:"platforms"`
	Path      string        `json:"path"`
	Bindings  []PageBinding `json:"bindings"`
}

// Dataset is the full local mock corpus.
type Dataset struct {
	Schema           string            `json:"schema"`
	GeneratedAt      string            `json:"generated_at"`
	Components       []Component       `json:"components"`
	Evidence         []Evidence        `json:"evidence"`
	Drafts           []DesignDraft     `json:"drafts"`
	VersionSnapshots []VersionSnapshot `json:"version_snapshots"`
	Pages            []Page            `json:"pages"`
}

// ParseDate parses an as-of date flag. Empty means "today" in local time.
func ParseDate(s string) (time.Time, error) {
	if s == "" {
		now := time.Now()
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()), nil
	}
	return time.ParseInLocation(DateLayout, s, time.Local)
}
