// Package digestx provides deterministic SHA-256 fingerprints for rule
// evidence, version-snapshot manifests and output files.
package digestx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"designspec/internal/domain"
)

// SHA256Hex returns the lowercase hex SHA-256 of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// RuleFingerprint is the canonical content hashed for one evidence record.
type RuleFingerprint struct {
	EvidenceID  string         `json:"evidence_id"`
	ComponentID string         `json:"component_id"`
	Version     string         `json:"version"`
	RuleKey     string         `json:"rule_key"`
	Platforms   []string       `json:"platforms"`
	Excerpt     string         `json:"excerpt"`
	Values      map[string]any `json:"values"`
}

// RuleDigest computes the stable digest of the rule evidence referenced by a
// version snapshot. Evidence order is normalized by evidence id.
func RuleDigest(evs []domain.Evidence) string {
	ordered := append([]domain.Evidence(nil), evs...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].EvidenceID < ordered[j].EvidenceID })
	fps := make([]RuleFingerprint, 0, len(ordered))
	for _, e := range ordered {
		platforms := append([]string(nil), e.Platforms...)
		sort.Strings(platforms)
		fps = append(fps, RuleFingerprint{
			EvidenceID: e.EvidenceID, ComponentID: e.ComponentID, Version: e.Version,
			RuleKey: e.RuleKey, Platforms: platforms, Excerpt: e.Excerpt, Values: e.Values,
		})
	}
	raw, _ := json.Marshal(fps)
	return SHA256Hex(raw)
}

// SnapshotSealPayload is the canonical manifest sealed by SnapshotDigest.
type SnapshotSealPayload struct {
	SnapshotID  string   `json:"snapshot_id"`
	ComponentID string   `json:"component_id"`
	Version     string   `json:"version"`
	ReleasedAt  string   `json:"released_at"`
	EvidenceIDs []string `json:"evidence_ids"`
	RuleDigest  string   `json:"rule_digest"`
}

// SnapshotDigest seals a snapshot manifest. The snapshot's own digest field is
// excluded from the payload.
func SnapshotDigest(s domain.VersionSnapshot) string {
	ids := append([]string(nil), s.EvidenceIDs...)
	sort.Strings(ids)
	payload := SnapshotSealPayload{
		SnapshotID: s.SnapshotID, ComponentID: s.ComponentID, Version: s.Version,
		ReleasedAt: s.ReleasedAt, EvidenceIDs: ids, RuleDigest: s.RuleDigest,
	}
	raw, _ := json.Marshal(payload)
	return SHA256Hex(raw)
}

// CanonicalJSON marshals v with stable key ordering for maps (encoding/json
// already sorts map keys) and no trailing whitespace.
func CanonicalJSON(v any) ([]byte, error) {
	return json.Marshal(v)
}
