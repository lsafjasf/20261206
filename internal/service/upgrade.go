package service

import (
	"fmt"
	"sort"
	"time"

	"deprecatedapi/internal/model"
)

type UpgradeRequest struct {
	ToVersion string `json:"toVersion"`
	Actor     string `json:"actor"`
}

type UpgradeResult struct {
	CallerID              string   `json:"callerId"`
	FromVersion           string   `json:"fromVersion"`
	ToVersion             string   `json:"toVersion"`
	CallSnapshotID        string   `json:"callSnapshotId"`
	RevokedReminderIDs    []string `json:"revokedReminderIds"`
	RetainedReminderIDs   []string `json:"retainedReminderIds"`
	UnaffectedReminderIDs []string `json:"unaffectedReminderIds"`
	ActiveReminderCount   int      `json:"activeReminderCount"`
}

// UpgradeCaller rescans all current callers, then diffs reminders by stable
// call-site ID. Only the upgraded caller's vanished calls are revoked.
func (s *Service) UpgradeCaller(callerID string, request UpgradeRequest) (UpgradeResult, error) {
	if callerID == "" {
		return UpgradeResult{}, badRequest("missing_caller", "caller id is required")
	}
	if request.ToVersion == "" {
		return UpgradeResult{}, badRequest("missing_version", "toVersion is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.store.View()
	callerState, exists := state.Callers[callerID]
	if !exists {
		return UpgradeResult{}, notFound("caller_not_found", "caller not found: "+callerID)
	}
	if request.ToVersion == callerState.CurrentVersion {
		return UpgradeResult{}, conflict("already_at_version", "caller is already at "+request.ToVersion)
	}
	snapshotID, ok := s.loader.SnapshotID(callerID, request.ToVersion)
	if !ok {
		return UpgradeResult{}, notFound("version_not_found",
			fmt.Sprintf("caller %s has no snapshot for version %s", callerID, request.ToVersion))
	}
	validation, ok := s.loader.Validation(snapshotID)
	if !ok || !validation.Validated {
		return UpgradeResult{}, unprocessable("call_snapshot_not_validated",
			"target caller snapshot has not passed checksum validation")
	}
	versions := map[string]string{}
	for id, caller := range state.Callers {
		versions[id] = caller.CurrentVersion
	}
	versions[callerID] = request.ToVersion
	fresh, err := s.engine.Scan(versions)
	if err != nil {
		return UpgradeResult{}, err
	}
	actor := request.Actor
	if actor == "" {
		actor = "caller-upgrade"
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result := UpgradeResult{
		CallerID:       callerID,
		FromVersion:    callerState.CurrentVersion,
		ToVersion:      request.ToVersion,
		CallSnapshotID: snapshotID,
	}
	err = s.store.Update(func(working *model.State) error {
		for id, reminder := range working.Reminders {
			if reminder.CallerID != callerID {
				result.UnaffectedReminderIDs = append(result.UnaffectedReminderIDs, id)
				continue
			}
			if reminder.State == model.ReminderRevoked {
				result.UnaffectedReminderIDs = append(result.UnaffectedReminderIDs, id)
				continue
			}
			freshReminder, stillPresent := fresh.Reminders[id]
			if !stillPresent {
				reminder.State = model.ReminderRevoked
				reminder.RevokedAt = now
				reminder.RevokedReason = "caller_upgraded"
				reminder.RevokedBy = actor
				reminder.UpdatedAt = now
				working.Reminders[id] = reminder
				result.RevokedReminderIDs = append(result.RevokedReminderIDs, id)
				continue
			}
			if freshReminder.GroupID != reminder.GroupID {
				reminder.PreviousGroupID = reminder.GroupID
				reminder.GroupID = freshReminder.GroupID
			}
			reminder.Message = freshReminder.Message
			reminder.UpdatedAt = now
			working.Reminders[id] = reminder
			result.RetainedReminderIDs = append(result.RetainedReminderIDs, id)
		}
		for id, reminder := range fresh.Reminders {
			if _, exists := working.Reminders[id]; exists {
				continue
			}
			working.Reminders[id] = reminder
			if reminder.CallerID == callerID {
				result.RetainedReminderIDs = append(result.RetainedReminderIDs, id)
			}
		}
		working.CallSites = fresh.CallSites
		working.Groups = map[string]model.Group{}
		for id, freshGroup := range fresh.Groups {
			group := freshGroup
			if previous, exists := state.Groups[id]; exists {
				group.MigrationStatus = previous.MigrationStatus
				group.StatusHistory = append([]model.StatusEvent(nil), previous.StatusHistory...)
				group.CreatedAt = previous.CreatedAt
			}
			group.ActiveReminderIDs = activeReminderIDs(working.Reminders, group.ReminderIDs)
			working.Groups[id] = group
		}
		working.Callers[callerID] = model.CallerState{
			CurrentVersion: request.ToVersion,
			SnapshotID:     snapshotID,
		}
		return nil
	})
	if err != nil {
		return UpgradeResult{}, err
	}
	sort.Strings(result.RevokedReminderIDs)
	sort.Strings(result.RetainedReminderIDs)
	sort.Strings(result.UnaffectedReminderIDs)
	latest := s.store.View()
	for _, reminder := range latest.Reminders {
		if reminder.State == model.ReminderActive {
			result.ActiveReminderCount++
		}
	}
	return result, nil
}

func activeReminderIDs(reminders map[string]model.Reminder, ids []string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if reminder, exists := reminders[id]; exists && reminder.State == model.ReminderActive {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}
