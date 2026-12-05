package attach

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"
)

// ContentHash returns the canonical content-addressed digest.
func ContentHash(content []byte) string {
	sum := sha256.Sum256(content)
	return HashPrefix + hex.EncodeToString(sum[:])
}

// StableKey joins exactly the three identity dimensions required by the
// service: content hash, task version and uploader.
func StableKey(contentHash, taskVersion, uploader string) string {
	return strings.Join([]string{
		normalizeDigest(contentHash),
		strings.TrimSpace(taskVersion),
		strings.TrimSpace(uploader),
	}, "|")
}

// StableAttachmentID derives a short, collision-resistant logical ID from
// the stable tuple. Retries with the same tuple always converge here.
func StableAttachmentID(stableKey string) string {
	sum := sha256.Sum256([]byte("attachsvc:attachment-v1\x00" + stableKey))
	return "att_" + hex.EncodeToString(sum[:])[:24]
}

func StableAttachmentIDFromParts(contentHash, taskVersion, uploader string) string {
	return StableAttachmentID(StableKey(contentHash, taskVersion, uploader))
}

func normalizeDigest(value string) string {
	value = strings.TrimSpace(value)
	if strings.HasPrefix(value, HashPrefix) {
		return value
	}
	if _, err := hex.DecodeString(value); err == nil && len(value) == sha256.Size*2 {
		return HashPrefix + value
	}
	return value
}

func randomSuffix(length int) string {
	buffer := make([]byte, (length+1)/2)
	if _, err := rand.Read(buffer); err != nil {
		return strconv.FormatInt(timeNow().UnixNano(), 16)
	}
	return hex.EncodeToString(buffer)[:length]
}

func newPrefixedID(prefix string, sequence int) string {
	return fmt.Sprintf("%s-%06d", prefix, sequence)
}
