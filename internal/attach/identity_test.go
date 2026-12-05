package attach

import (
	"crypto/sha256"
	"encoding/hex"
	"testing"
)

func TestStableIdentityConvergesAndDistinguishesDimensions(t *testing.T) {
	content := []byte("agent generated attachment")
	sum := sha256.Sum256(content)
	hash := HashPrefix + hex.EncodeToString(sum[:])
	key := StableKey(hash, "task-v1", "uploader-a")
	id := StableAttachmentID(key)

	if ContentHash(content) != hash {
		t.Fatalf("unexpected content hash %s", ContentHash(content))
	}
	if key != hash+"|task-v1|uploader-a" {
		t.Fatalf("unexpected stable key %q", key)
	}
	if StableAttachmentIDFromParts(hash, "task-v1", "uploader-a") != id {
		t.Fatal("same tuple did not converge to same stable id")
	}
	changedContent := append(append([]byte{}, content...), 'x')
	if StableAttachmentIDFromParts(ContentHash(changedContent), "task-v1", "uploader-a") == id {
		t.Fatal("different content hash produced same stable id")
	}
	if StableAttachmentIDFromParts(hash, "task-v2", "uploader-a") == id {
		t.Fatal("different task version produced same stable id")
	}
	if StableAttachmentIDFromParts(hash, "task-v1", "uploader-b") == id {
		t.Fatal("different uploader produced same stable id")
	}
}
