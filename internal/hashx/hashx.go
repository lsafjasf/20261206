// Package hashx provides deterministic SHA-256 helpers used for snapshot and
// batch checksums so migration data is independently reviewable.
package hashx

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// SHA256Hex returns the lowercase hex SHA-256 digest of data.
func SHA256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// JSONHash marshals v with encoding/json (callers must use deterministic
// field order / sorted slices) and returns its SHA-256 hex digest.
func JSONHash(v any) string {
	data, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return SHA256Hex(data)
}
