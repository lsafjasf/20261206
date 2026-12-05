// Package domain contains the stable data model shared by the capability
// scanner, the write gate, the JSON store, and the HTTP API.
package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"
)

// CapabilityKind is the runtime resource category tracked by the service.
type CapabilityKind string

const (
	KindModel    CapabilityKind = "model"
	KindTool     CapabilityKind = "tool"
	KindMaterial CapabilityKind = "material"
)

// Capability is one model, tool, or material available to a plan step.
// AvailableAt is nil for an immediately available capability. A future
// AvailableAt models a delayed launch without removing the capability.
type Capability struct {
	ID          string            `json:"id"`
	Kind        CapabilityKind    `json:"kind"`
	Version     string            `json:"version,omitempty"`
	Attributes  map[string]string `json:"attributes,omitempty"`
	AvailableAt *time.Time        `json:"available_at,omitempty"`
}

// Validate checks the fields required for a capability identity.
func (c Capability) Validate() error {
	c.ID = strings.TrimSpace(c.ID)
	if c.ID == "" {
		return errors.New("capability id is required")
	}
	switch c.Kind {
	case KindModel, KindTool, KindMaterial:
	default:
		return fmt.Errorf("unsupported capability kind %q", c.Kind)
	}
	return nil
}

// Available reports whether the capability can serve calls at now.
func (c Capability) Available(now time.Time) bool {
	return c.AvailableAt == nil || !c.AvailableAt.After(now)
}

// Digest returns a deterministic hash of the capability content. Availability
// is intentionally excluded: delayed launch is represented as its own diff.
func (c Capability) Digest() string {
	attrs := make([]string, 0, len(c.Attributes))
	for key := range c.Attributes {
		attrs = append(attrs, key)
	}
	sort.Strings(attrs)
	canonical := struct {
		ID      string            `json:"id"`
		Kind    CapabilityKind    `json:"kind"`
		Version string            `json:"version,omitempty"`
		Attrs   map[string]string `json:"attributes,omitempty"`
	}{c.ID, c.Kind, c.Version, c.Attributes}
	raw, _ := json.Marshal(canonical)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// Clone returns a deep copy safe for snapshots and old-result retention.
func (c Capability) Clone() Capability {
	out := c
	if c.Attributes != nil {
		out.Attributes = make(map[string]string, len(c.Attributes))
		for key, value := range c.Attributes {
			out.Attributes[key] = value
		}
	}
	if c.AvailableAt != nil {
		at := *c.AvailableAt
		out.AvailableAt = &at
	}
	return out
}

// Snapshot is the immutable baseline captured at first startup and persisted
// so a restart cannot silently bless changes made while the service was down.
type Snapshot struct {
	ID           string                `json:"id"`
	CapturedAt   time.Time             `json:"captured_at"`
	Capabilities map[string]Capability `json:"capabilities"`
	Digest       string                `json:"digest"`
	Generation   int                   `json:"generation"`
}

// NewSnapshot builds a snapshot with a stable content digest.
func NewSnapshot(caps []Capability, now time.Time, generation int) Snapshot {
	set := make(map[string]Capability, len(caps))
	for _, cap := range caps {
		set[cap.ID] = cap.Clone()
	}
	return Snapshot{
		ID:           fmt.Sprintf("snapshot-%d", generation),
		CapturedAt:   now.UTC(),
		Capabilities: set,
		Digest:       snapshotDigest(set),
		Generation:   generation,
	}
}

func snapshotDigest(caps map[string]Capability) string {
	ids := make([]string, 0, len(caps))
	for id := range caps {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	h := sha256.New()
	for _, id := range ids {
		h.Write([]byte(id))
		h.Write([]byte{0})
		h.Write([]byte(caps[id].Digest()))
		h.Write([]byte{0})
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ChangeKind classifies a difference between the startup snapshot and now.
type ChangeKind string

const (
	ChangeAdded    ChangeKind = "added"
	ChangeRemoved  ChangeKind = "removed"
	ChangeModified ChangeKind = "modified"
	ChangeDelayed  ChangeKind = "delayed"
)

// Change is an anomalous capability difference. It remains queryable after
// approval so callers can audit what changed and who released the write gate.
type Change struct {
	ID               string      `json:"id"`
	Fingerprint      string      `json:"-"`
	Kind             ChangeKind  `json:"kind"`
	CapabilityID     string      `json:"capability_id"`
	Before           *Capability `json:"before,omitempty"`
	After            *Capability `json:"after,omitempty"`
	BeforeAvailable  bool        `json:"before_available"`
	AfterAvailable   bool        `json:"after_available"`
	Reason           string      `json:"reason"`
	DetectedAt       time.Time   `json:"detected_at"`
	LastSeenAt       time.Time   `json:"last_seen_at"`
	Confirmed        bool        `json:"confirmed"`
	ConfirmedBy      string      `json:"confirmed_by,omitempty"`
	ConfirmedAt      *time.Time  `json:"confirmed_at,omitempty"`
	ConfirmationNote string      `json:"confirmation_note,omitempty"`
}

// InvalidatesSteps reports whether the change can invalidate a plan step.
// Added capabilities do not invalidate existing assumptions; a plan may be
// able to use them later, but it does not lose a resource it already planned for.
func (c Change) InvalidatesSteps() bool {
	return c.Kind != ChangeAdded
}

// Clone returns a copy suitable for batch persistence.
func (c Change) Clone() Change {
	out := c
	if c.Before != nil {
		cap := c.Before.Clone()
		out.Before = &cap
	}
	if c.After != nil {
		cap := c.After.Clone()
		out.After = &cap
	}
	if c.ConfirmedAt != nil {
		at := *c.ConfirmedAt
		out.ConfirmedAt = &at
	}
	return out
}
