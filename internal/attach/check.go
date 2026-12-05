package attach

import (
	"fmt"
	"path/filepath"
	"strings"
)

func CheckDiskState(dataDir string) error {
	store, err := OpenStore(dataDir)
	if err != nil {
		return err
	}

	var uploads []*Copy
	if fileExists(filepath.Join(dataDir, "uploads.json")) {
		if err := readJSON(filepath.Join(dataDir, "uploads.json"), &uploads); err != nil {
			return err
		}
	}
	var taskEnvelope RecordEnvelope[*Task]
	if fileExists(filepath.Join(dataDir, "tasks.json")) {
		if err := readJSON(filepath.Join(dataDir, "tasks.json"), &taskEnvelope); err != nil {
			return err
		}
	}
	if len(uploads) != len(store.copies) {
		return fmt.Errorf("uploads.json has %d records but state has %d copies", len(uploads), len(store.copies))
	}
	if len(taskEnvelope.Items) != len(store.tasks) {
		return fmt.Errorf("tasks.json has %d records but state has %d tasks", len(taskEnvelope.Items), len(store.tasks))
	}

	actualRefs := map[string]int{}
	for copyID, copyRecord := range store.copies {
		if copyRecord.Status != StatusDeleted {
			actualRefs[copyRecord.ContentHash]++
			content, err := store.ReadBlob(copyRecord.ContentHash)
			if err != nil {
				return fmt.Errorf("copy %s: read blob: %w", copyID, err)
			}
			if ContentHash(content) != copyRecord.ContentHash {
				return fmt.Errorf("copy %s: blob content hash mismatch", copyID)
			}
		}
		if copyRecord.AttachmentID != copyRecord.StableID {
			return fmt.Errorf("copy %s: stable id mismatch", copyID)
		}
	}
	for contentHash, count := range actualRefs {
		if store.blobRefs[contentHash] != count {
			return fmt.Errorf("blob %s reference count state=%d actual=%d", contentHash, store.blobRefs[contentHash], count)
		}
	}
	for contentHash, count := range store.blobRefs {
		if actualRefs[contentHash] != count {
			return fmt.Errorf("blob %s stale reference count state=%d actual=%d", contentHash, count, actualRefs[contentHash])
		}
	}

	for attachmentID, attachment := range store.attachments {
		if attachment.ID != attachmentID {
			return fmt.Errorf("attachment map key %s != id %s", attachmentID, attachment.ID)
		}
		parts := strings.Split(attachment.StableKey, "|")
		if len(parts) != 3 || StableKey(parts[0], parts[1], parts[2]) != attachment.StableKey {
			return fmt.Errorf("attachment %s has invalid stable key %q", attachmentID, attachment.StableKey)
		}
		if StableAttachmentID(attachment.StableKey) != attachmentID {
			return fmt.Errorf("attachment %s does not match deterministic id for %q", attachmentID, attachment.StableKey)
		}
		canonical := store.copies[attachment.CanonicalCopyID]
		if canonical == nil || canonical.Status == StatusDeleted {
			return fmt.Errorf("attachment %s has missing/deleted canonical copy %s", attachmentID, attachment.CanonicalCopyID)
		}
	}

	fmt.Printf("check ok: tasks=%d attachments=%d copies=%d callbacks=%d cleanups=%d blobs=%d\n",
		len(store.tasks), len(store.attachments), len(store.copies), len(store.callbacks), len(store.cleanups), len(actualRefs))
	return nil
}
