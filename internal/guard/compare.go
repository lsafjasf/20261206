package guard

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"

	"runtimeguard/internal/domain"
)

// compareSnapshots produces deterministic capability differences between the
// immutable startup baseline and the current provider view.
func compareSnapshots(before domain.Snapshot, current []domain.Capability, now time.Time) []domain.Change {
	after := make(map[string]domain.Capability, len(current))
	for _, cap := range current {
		after[cap.ID] = cap.Clone()
	}

	ids := make([]string, 0, len(before.Capabilities)+len(after))
	seen := map[string]bool{}
	for id := range before.Capabilities {
		seen[id] = true
		ids = append(ids, id)
	}
	for id := range after {
		if !seen[id] {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)

	changes := make([]domain.Change, 0, len(ids))
	for _, id := range ids {
		old, hadOld := before.Capabilities[id]
		cur, hasNew := after[id]
		var oldPtr, newPtr *domain.Capability
		if hadOld {
			cap := old.Clone()
			oldPtr = &cap
		}
		if hasNew {
			cap := cur.Clone()
			newPtr = &cap
		}
		// Availability is evaluated at snapshot time, not at scan time, so a
		// delayed launch that becomes online later is still an anomaly.
		beforeAvailable := hadOld && old.Available(before.CapturedAt)
		afterAvailable := hasNew && cur.Available(now)

		switch {
		case !hadOld && hasNew:
			changes = append(changes, makeChange(domain.ChangeAdded, id, oldPtr, newPtr,
				false, afterAvailable, "capability added after startup snapshot", now))
		case hadOld && !hasNew:
			changes = append(changes, makeChange(domain.ChangeRemoved, id, oldPtr, newPtr,
				beforeAvailable, false, "capability removed after startup snapshot", now))
		case old.Digest() != cur.Digest():
			changes = append(changes, makeChange(domain.ChangeModified, id, oldPtr, newPtr,
				beforeAvailable, afterAvailable, "capability content changed after startup snapshot", now))
		case beforeAvailable != afterAvailable:
			kind := domain.ChangeDelayed
			reason := fmt.Sprintf("capability availability changed from %t to %t", beforeAvailable, afterAvailable)
			if !beforeAvailable && afterAvailable {
				kind = domain.ChangeModified
				reason = "delayed capability came online after startup snapshot"
			}
			changes = append(changes, makeChange(kind, id, oldPtr, newPtr,
				beforeAvailable, afterAvailable, reason, now))
		case !beforeAvailable && !afterAvailable &&
			availabilityToken(oldPtr) != availabilityToken(newPtr):
			changes = append(changes, makeChange(domain.ChangeDelayed, id, oldPtr, newPtr,
				false, false, "delayed launch schedule changed after startup snapshot", now))
		}
	}
	return changes
}

func makeChange(kind domain.ChangeKind, id string, before, after *domain.Capability,
	beforeAvailable, afterAvailable bool, reason string, now time.Time) domain.Change {
	change := domain.Change{
		Kind: kind, CapabilityID: id, Before: before, After: after,
		BeforeAvailable: beforeAvailable, AfterAvailable: afterAvailable,
		Reason: reason, DetectedAt: now.UTC(), LastSeenAt: now.UTC(),
	}
	change.Fingerprint = changeFingerprint(change)
	return change
}

func changeFingerprint(change domain.Change) string {
	before, after := "-", "-"
	if change.Before != nil {
		before = change.Before.Digest()
	}
	if change.After != nil {
		after = change.After.Digest()
	}
	raw := fmt.Sprintf("%s|%s|%s|%s|%t|%t|%s|%s", change.Kind, change.CapabilityID,
		before, after, change.BeforeAvailable, change.AfterAvailable,
		availabilityToken(change.Before), availabilityToken(change.After))
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func availabilityToken(cap *domain.Capability) string {
	if cap == nil {
		return "-"
	}
	if cap.AvailableAt == nil {
		return "immediate"
	}
	return cap.AvailableAt.UTC().Format(time.RFC3339Nano)
}
