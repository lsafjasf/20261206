package service

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"sort"
	"time"

	"deprecatedapi/internal/callsnapshot"
	"deprecatedapi/internal/model"
	"deprecatedapi/internal/scan"
)

type CreateSnapshotRequest struct {
	CallSnapshotID string   `json:"callSnapshotId"`
	GroupIDs       []string `json:"groupIds"`
	ConfirmedBy    string   `json:"confirmedBy"`
	Actor          string   `json:"actor"`
	Note           string   `json:"note"`
}

type MigrationSnapshot struct {
	SchemaVersion int                     `json:"schemaVersion"`
	ID            string                  `json:"id"`
	CreatedAt     string                  `json:"createdAt"`
	ConfirmedBy   string                  `json:"confirmedBy"`
	Note          string                  `json:"note"`
	CallSnapshot  callsnapshot.Validation `json:"callSnapshot"`
	Groups        []model.Group           `json:"groups"`
	CallSites     []model.CallSite        `json:"callSites"`
	Reminders     []model.Reminder        `json:"reminders"`
	ContentSHA256 string                  `json:"contentSha256"`
}

func (s *Service) CreateMigrationSnapshot(request CreateSnapshotRequest) (MigrationSnapshot, model.SnapshotRecord, error) {
	confirmingActor := request.ConfirmedBy
	if confirmingActor == "" {
		confirmingActor = request.Actor
	}
	if request.CallSnapshotID == "" {
		return MigrationSnapshot{}, model.SnapshotRecord{},
			badRequest("missing_call_snapshot", "callSnapshotId is required")
	}
	if trim(confirmingActor) == "" || trim(request.Note) == "" {
		return MigrationSnapshot{}, model.SnapshotRecord{},
			unprocessable("manual_confirmation_required", "confirmedBy and note are required")
	}
	validation, ok := s.loader.Validation(request.CallSnapshotID)
	if !ok || !validation.Validated {
		return MigrationSnapshot{}, model.SnapshotRecord{},
			unprocessable("call_snapshot_not_validated", "old call snapshot has not passed checksum validation")
	}
	callSnapshot, ok := s.loader.Snapshot(request.CallSnapshotID)
	if !ok {
		return MigrationSnapshot{}, model.SnapshotRecord{},
			notFound("call_snapshot_not_found", "call snapshot not found")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.store.View()
	groupIDs, err := snapshotGroupIDs(state, callSnapshot.SnapshotID, request.GroupIDs)
	if err != nil {
		return MigrationSnapshot{}, model.SnapshotRecord{}, err
	}
	if err := scan.ValidateCallSnapshotForGroups(callSnapshot, state.CallSites, groupIDs); err != nil {
		return MigrationSnapshot{}, model.SnapshotRecord{}, unprocessable("snapshot_group_mismatch", err.Error())
	}
	for _, groupID := range groupIDs {
		group := state.Groups[groupID]
		if group.MigrationStatus != model.StatusConfirmed {
			return MigrationSnapshot{}, model.SnapshotRecord{},
				conflict("group_not_confirmed", "group must be manually confirmed first: "+groupID)
		}
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	id, err := snapshotID(now)
	if err != nil {
		return MigrationSnapshot{}, model.SnapshotRecord{}, err
	}
	doc := MigrationSnapshot{
		SchemaVersion: 1,
		ID:            id,
		CreatedAt:     now,
		ConfirmedBy:   confirmingActor,
		Note:          request.Note,
		CallSnapshot:  validation,
	}
	for _, groupID := range groupIDs {
		group := state.Groups[groupID]
		doc.Groups = append(doc.Groups, group)
		for _, reminderID := range group.ReminderIDs {
			if reminder, exists := state.Reminders[reminderID]; exists {
				doc.Reminders = append(doc.Reminders, reminder)
			}
		}
		for _, callSiteID := range group.CallSiteIDs {
			if callSite, exists := state.CallSites[callSiteID]; exists {
				doc.CallSites = append(doc.CallSites, callSite)
			}
		}
	}
	sort.Slice(doc.Groups, func(i, j int) bool { return doc.Groups[i].ID < doc.Groups[j].ID })
	sort.Slice(doc.Reminders, func(i, j int) bool { return doc.Reminders[i].ID < doc.Reminders[j].ID })
	sort.Slice(doc.CallSites, func(i, j int) bool { return doc.CallSites[i].ID < doc.CallSites[j].ID })
	contentHash, err := documentHash(doc)
	if err != nil {
		return MigrationSnapshot{}, model.SnapshotRecord{}, err
	}
	doc.ContentSHA256 = contentHash
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return MigrationSnapshot{}, model.SnapshotRecord{}, err
	}
	path, err := s.store.WriteSnapshot(id, data)
	if err != nil {
		return MigrationSnapshot{}, model.SnapshotRecord{}, err
	}
	record := model.SnapshotRecord{
		ID:                 id,
		File:               path,
		ContentSHA256:      contentHash,
		CallSnapshotID:     request.CallSnapshotID,
		CallSnapshotSHA256: validation.SHA256,
		ConfirmedBy:        confirmingActor,
		CreatedAt:          now,
		GroupCount:         len(groupIDs),
	}
	if err := s.store.Update(func(state *model.State) error {
		if _, exists := state.Snapshots[id]; exists {
			return conflict("snapshot_exists", "snapshot id already exists")
		}
		state.Snapshots[id] = record
		return nil
	}); err != nil {
		_ = os.Remove(path)
		return MigrationSnapshot{}, model.SnapshotRecord{}, err
	}
	if err := s.store.WriteSnapshotIndex(s.store.View().Snapshots); err != nil {
		return MigrationSnapshot{}, model.SnapshotRecord{}, err
	}
	return doc, record, nil
}

func snapshotGroupIDs(state model.State, callSnapshotID string, requested []string) ([]string, error) {
	seen := map[string]bool{}
	groupIDs := make([]string, 0, len(requested))
	if len(requested) > 0 {
		for _, id := range requested {
			if id == "" || seen[id] {
				return nil, badRequest("invalid_group_ids", "groupIds must be non-empty and unique")
			}
			if _, exists := state.Groups[id]; !exists {
				return nil, notFound("group_not_found", "migration group not found: "+id)
			}
			seen[id] = true
			groupIDs = append(groupIDs, id)
		}
	} else {
		for _, callSite := range state.CallSites {
			if callSite.CallSnapshotID != callSnapshotID {
				continue
			}
			group := state.Groups[callSite.GroupID]
			if group.MigrationStatus == model.StatusConfirmed && !seen[group.ID] {
				seen[group.ID] = true
				groupIDs = append(groupIDs, group.ID)
			}
		}
	}
	if len(groupIDs) == 0 {
		return nil, unprocessable("no_confirmed_groups", "no confirmed groups belong to this call snapshot")
	}
	sort.Strings(groupIDs)
	return groupIDs, nil
}

func documentHash(doc MigrationSnapshot) (string, error) {
	doc.ContentSHA256 = ""
	data, err := json.Marshal(doc)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:]), nil
}

func snapshotID(now string) (string, error) {
	buf := make([]byte, 6)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return "snap-" + now[:10] + "-" + hex.EncodeToString(buf), nil
}

func (s *Service) SnapshotRecords() []model.SnapshotRecord {
	state := s.store.View()
	out := make([]model.SnapshotRecord, 0, len(state.Snapshots))
	for _, record := range state.Snapshots {
		out = append(out, record)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt > out[j].CreatedAt })
	return out
}

func (s *Service) ReadSnapshot(id string) ([]byte, model.SnapshotRecord, error) {
	record, ok := s.store.View().Snapshots[id]
	if !ok {
		return nil, model.SnapshotRecord{}, notFound("snapshot_not_found", "migration snapshot not found")
	}
	data, err := os.ReadFile(record.File)
	if err != nil {
		return nil, model.SnapshotRecord{}, err
	}
	return data, record, nil
}
