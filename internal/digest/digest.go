// Package digest computes stable content identifiers for tool results.
package digest

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Content returns a stable SHA-256 digest for v. Structured values are
// canonicalised through encoding/json so equal content always maps to the
// same digest, regardless of which source produced it.
func Content(v any) (string, error) {
	canonical, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(canonical)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}
