package model

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// HashJSON hashes a JSON-marshalable value. encoding/json sorts map keys, so
// the result is stable across runs and map insertion order.
func HashJSON(v any) (string, error) {
	data, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return "sha256:" + hex.EncodeToString(sum[:]), nil
}

// HashVersion hashes the complete prompt-version payload.
func HashVersion(v PromptVersion) (string, error) {
	return HashJSON(v)
}
