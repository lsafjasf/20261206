package httpapi

import (
	"net/http"
	"sort"

	"deprecatedapi/internal/model"
	"deprecatedapi/internal/service"
)

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	state := s.service.State()
	writeJSON(w, http.StatusOK, map[string]any{
		"status":          "ok",
		"callSites":       len(state.CallSites),
		"groups":          len(state.Groups),
		"activeReminders": countActive(state.Reminders),
		"snapshots":       len(state.Snapshots),
	})
}

func (s *Server) handleRepositories(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"repositories": s.service.Catalog().Repositories(),
	})
}

func (s *Server) handleSymbols(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	versionID := query.Get("repoVersion")
	if versionID == "" && query.Get("package") != "" && query.Get("version") != "" {
		if version, ok := s.service.Catalog().VersionByPackage(query.Get("package"), query.Get("version")); ok {
			versionID = version.ID
		}
	}
	if versionID != "" {
		version, ok := s.service.Catalog().Version(versionID)
		if !ok {
			writeJSON(w, http.StatusNotFound, map[string]any{
				"error": map[string]string{
					"code":    "repository_version_not_found",
					"message": "repository version not found: " + versionID,
				},
			})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"repositoryVersion": version,
			"symbols":           version.Symbols,
		})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"repositories": s.service.Catalog().Repositories(),
	})
}

func (s *Server) handleCallers(w http.ResponseWriter, r *http.Request) {
	state := s.service.State()
	callers := s.service.Callers()
	views := make([]map[string]any, 0, len(callers))
	for _, caller := range callers {
		runtimeState := state.Callers[caller.ID]
		validations := make([]any, 0, len(caller.Versions))
		for _, version := range caller.Versions {
			validation, ok := s.service.Loader().Validation(version.SnapshotID)
			if !ok {
				continue
			}
			validations = append(validations, map[string]any{
				"version":      version.Version,
				"releaseBatch": version.ReleaseBatch,
				"validation":   validation,
			})
		}
		views = append(views, map[string]any{
			"id":             caller.ID,
			"name":           caller.Name,
			"currentVersion": runtimeState.CurrentVersion,
			"snapshotId":     runtimeState.SnapshotID,
			"versions":       validations,
		})
	}
	if callerID := r.URL.Query().Get("callerId"); callerID != "" {
		filtered := views[:0]
		for _, view := range views {
			if view["id"] == callerID {
				filtered = append(filtered, view)
			}
		}
		views = filtered
	}
	writeJSON(w, http.StatusOK, map[string]any{"callers": views, "count": len(views)})
}

func (s *Server) handleCallSites(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	state := s.service.State()
	out := make([]model.CallSite, 0, len(state.CallSites))
	for _, callSite := range state.CallSites {
		if query.Get("callerId") != "" && callSite.CallerID != query.Get("callerId") {
			continue
		}
		if query.Get("groupId") != "" && callSite.GroupID != query.Get("groupId") {
			continue
		}
		if query.Get("language") != "" && callSite.Language != query.Get("language") {
			continue
		}
		if query.Get("packageVersion") != "" && callSite.PackageVersion != query.Get("packageVersion") {
			continue
		}
		if query.Get("releaseBatch") != "" && callSite.ReleaseBatch != query.Get("releaseBatch") {
			continue
		}
		out = append(out, callSite)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"callSites": out, "count": len(out)})
}

func (s *Server) handleReminders(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	state := s.service.State()
	out := make([]model.Reminder, 0, len(state.Reminders))
	for _, reminder := range state.Reminders {
		if query.Get("state") != "" && string(reminder.State) != query.Get("state") {
			continue
		}
		if query.Get("callerId") != "" && reminder.CallerID != query.Get("callerId") {
			continue
		}
		if query.Get("groupId") != "" && reminder.GroupID != query.Get("groupId") {
			continue
		}
		out = append(out, reminder)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	writeJSON(w, http.StatusOK, map[string]any{"reminders": out, "count": len(out)})
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	groups := s.service.Groups()
	out := make([]model.Group, 0, len(groups))
	for _, group := range groups {
		if query.Get("migrationStatus") != "" && string(group.MigrationStatus) != query.Get("migrationStatus") {
			continue
		}
		if query.Get("language") != "" && group.Language != query.Get("language") {
			continue
		}
		if query.Get("packageVersion") != "" && group.PackageVersion != query.Get("packageVersion") {
			continue
		}
		if query.Get("releaseBatch") != "" && group.ReleaseBatch != query.Get("releaseBatch") {
			continue
		}
		out = append(out, group)
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": out, "count": len(out)})
}

func (s *Server) handleGroup(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	state := s.service.State()
	group, ok := state.Groups[id]
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]any{
			"error": map[string]string{"code": "group_not_found", "message": "migration group not found"},
		})
		return
	}
	callSites := make([]model.CallSite, 0, len(group.CallSiteIDs))
	for _, callSiteID := range group.CallSiteIDs {
		if callSite, exists := state.CallSites[callSiteID]; exists {
			callSites = append(callSites, callSite)
		}
	}
	reminders := make([]model.Reminder, 0, len(group.ReminderIDs))
	for _, reminderID := range group.ReminderIDs {
		if reminder, exists := state.Reminders[reminderID]; exists {
			reminders = append(reminders, reminder)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"group":     group,
		"callSites": callSites,
		"reminders": reminders,
	})
}

func (s *Server) handleCallSnapshots(w http.ResponseWriter, _ *http.Request) {
	validations := s.service.Loader().Validations()
	writeJSON(w, http.StatusOK, map[string]any{
		"callSnapshots": validations,
		"count":         len(validations),
	})
}

func (s *Server) handleSnapshots(w http.ResponseWriter, _ *http.Request) {
	records := s.service.SnapshotRecords()
	writeJSON(w, http.StatusOK, map[string]any{"snapshots": records, "count": len(records)})
}

func (s *Server) handleSnapshot(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	data, _, err := s.service.ReadSnapshot(id)
	if err != nil {
		writeError(w, err)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}

func countActive(reminders map[string]model.Reminder) int {
	count := 0
	for _, reminder := range reminders {
		if reminder.State == model.ReminderActive {
			count++
		}
	}
	return count
}

func (s *Server) handleConfirmGroups(w http.ResponseWriter, r *http.Request) {
	var request service.ConfirmationRequest
	if err := decodeJSON(r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": map[string]string{"code": "invalid_json", "message": err.Error()},
		})
		return
	}
	result, err := s.service.ConfirmGroups(request)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleGroupStatus(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Status      model.MigrationStatus `json:"status"`
		Actor       string                `json:"actor"`
		ConfirmedBy string                `json:"confirmedBy"`
		Note        string                `json:"note"`
	}
	if err := decodeJSON(r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": map[string]string{"code": "invalid_json", "message": err.Error()},
		})
		return
	}
	result, err := s.service.ConfirmGroups(service.ConfirmationRequest{
		Actor:       request.Actor,
		ConfirmedBy: request.ConfirmedBy,
		Note:        request.Note,
		Updates: []service.StatusUpdate{{
			GroupID: r.PathValue("id"),
			Status:  request.Status,
			Note:    request.Note,
		}},
	})
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleCreateSnapshot(w http.ResponseWriter, r *http.Request) {
	var request service.CreateSnapshotRequest
	if err := decodeJSON(r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": map[string]string{"code": "invalid_json", "message": err.Error()},
		})
		return
	}
	document, record, err := s.service.CreateMigrationSnapshot(request)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"snapshot": document,
		"record":   record,
	})
}

func (s *Server) handleUpgrade(w http.ResponseWriter, r *http.Request) {
	var request service.UpgradeRequest
	if err := decodeJSON(r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": map[string]string{"code": "invalid_json", "message": err.Error()},
		})
		return
	}
	result, err := s.service.UpgradeCaller(r.PathValue("id"), request)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) handleRelocate(w http.ResponseWriter, r *http.Request) {
	var request service.RelocateRequest
	if err := decodeJSON(r, &request); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": map[string]string{"code": "invalid_json", "message": err.Error()},
		})
		return
	}
	relocations, err := s.service.Relocate(request)
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"relocations": relocations,
		"count":       len(relocations),
	})
}
