// Package service coordinates catalog lookup, validated call snapshots,
// transactional migration status and atomic JSON snapshots.
package service

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"deprecatedapi/internal/callsnapshot"
	"deprecatedapi/internal/catalog"
	"deprecatedapi/internal/model"
	"deprecatedapi/internal/scan"
	"deprecatedapi/internal/store"
)

type Error struct {
	StatusCode int
	Code       string
	Message    string
}

func (e *Error) Error() string { return e.Message }

func badRequest(code, message string) error {
	return &Error{StatusCode: 400, Code: code, Message: message}
}

func notFound(code, message string) error {
	return &Error{StatusCode: 404, Code: code, Message: message}
}

func conflict(code, message string) error {
	return &Error{StatusCode: 409, Code: code, Message: message}
}

func unprocessable(code, message string) error {
	return &Error{StatusCode: 422, Code: code, Message: message}
}

type Service struct {
	catalog *catalog.Catalog
	loader  *callsnapshot.Loader
	store   *store.Store
	engine  *scan.Engine
	mu      sync.Mutex
}

func New(repositoryCatalog *catalog.Catalog, loader *callsnapshot.Loader, persistence *store.Store) *Service {
	return &Service{
		catalog: repositoryCatalog,
		loader:  loader,
		store:   persistence,
		engine:  scan.New(repositoryCatalog, loader),
	}
}

// Bootstrap loads persisted operations state. On first run it scans every
// caller at the version declared by the local mock.
func (s *Service) Bootstrap() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.Load(); err != nil {
		return err
	}
	state := s.store.View()
	if len(state.Callers) > 0 {
		return nil
	}
	versions := map[string]string{}
	for _, caller := range s.loader.Callers() {
		if caller.CurrentVersion == "" {
			return fmt.Errorf("caller %q has no current version", caller.ID)
		}
		versions[caller.ID] = caller.CurrentVersion
	}
	fresh, err := s.engine.Scan(versions)
	if err != nil {
		return err
	}
	state.Callers = map[string]model.CallerState{}
	for callerID, version := range versions {
		snapshotID, ok := s.loader.SnapshotID(callerID, version)
		if !ok {
			return fmt.Errorf("caller %q snapshot is missing", callerID)
		}
		state.Callers[callerID] = model.CallerState{
			CurrentVersion: version,
			SnapshotID:     snapshotID,
		}
	}
	state.CallSites = fresh.CallSites
	state.Groups = fresh.Groups
	state.Reminders = fresh.Reminders
	return s.store.Initialize(&state)
}

type StatusUpdate struct {
	GroupID string                `json:"groupId"`
	Status  model.MigrationStatus `json:"status"`
	Note    string                `json:"note,omitempty"`
}

type ConfirmationRequest struct {
	Updates     []StatusUpdate `json:"updates"`
	ConfirmedBy string         `json:"confirmedBy"`
	Actor       string         `json:"actor"`
	Note        string         `json:"note,omitempty"`
}

type ConfirmationResult struct {
	Groups []model.Group `json:"groups"`
}

// ConfirmGroups validates every requested transition before persisting any
// of them. A failure leaves all group statuses exactly as they were.
func (s *Service) ConfirmGroups(request ConfirmationRequest) (ConfirmationResult, error) {
	if len(request.Updates) == 0 {
		return ConfirmationResult{}, badRequest("missing_updates", "at least one group update is required")
	}
	actor := request.Actor
	if actor == "" {
		actor = request.ConfirmedBy
	}
	if actor == "" {
		return ConfirmationResult{}, badRequest("missing_actor", "confirmedBy or actor is required")
	}
	updatedIDs := map[string]bool{}
	for _, update := range request.Updates {
		if update.GroupID == "" || !update.Status.Valid() {
			return ConfirmationResult{}, badRequest("invalid_update", "each update requires a groupId and valid status")
		}
		if updatedIDs[update.GroupID] {
			return ConfirmationResult{}, badRequest("duplicate_group", "group appears more than once: "+update.GroupID)
		}
		updatedIDs[update.GroupID] = true
		if update.Status == model.StatusConfirmed && trim(update.Note) == "" && trim(request.Note) == "" {
			return ConfirmationResult{}, unprocessable("confirmation_note_required",
				"manual confirmation requires a note")
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var result ConfirmationResult
	err := s.store.Update(func(state *model.State) error {
		now := time.Now().UTC().Format(time.RFC3339Nano)
		for _, update := range request.Updates {
			group, exists := state.Groups[update.GroupID]
			if !exists {
				return notFound("group_not_found", "migration group not found: "+update.GroupID)
			}
			note := update.Note
			if trim(note) == "" {
				note = request.Note
			}
			group.MigrationStatus = update.Status
			group.StatusHistory = append(group.StatusHistory, model.StatusEvent{
				Status: update.Status,
				Actor:  actor,
				Note:   note,
				At:     now,
			})
			group.UpdatedAt = now
			state.Groups[group.ID] = group
			result.Groups = append(result.Groups, group)
		}
		sort.Slice(result.Groups, func(i, j int) bool { return result.Groups[i].ID < result.Groups[j].ID })
		return nil
	})
	if err != nil {
		return ConfirmationResult{}, err
	}
	return result, nil
}

func (s *Service) Groups() []model.Group {
	state := s.store.View()
	out := make([]model.Group, 0, len(state.Groups))
	for _, group := range state.Groups {
		out = append(out, group)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) Group(id string) (model.Group, bool) {
	group, ok := s.store.View().Groups[id]
	return group, ok
}

func (s *Service) Reminders() []model.Reminder {
	state := s.store.View()
	out := make([]model.Reminder, 0, len(state.Reminders))
	for _, reminder := range state.Reminders {
		out = append(out, reminder)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) CallSites() []model.CallSite {
	state := s.store.View()
	out := make([]model.CallSite, 0, len(state.CallSites))
	for _, callSite := range state.CallSites {
		out = append(out, callSite)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) Callers() []model.Caller {
	return s.loader.Callers()
}

func (s *Service) State() model.State {
	return s.store.View()
}

func (s *Service) Catalog() *catalog.Catalog {
	return s.catalog
}

func (s *Service) Loader() *callsnapshot.Loader {
	return s.loader
}

func trim(value string) string { return strings.TrimSpace(value) }

func asServiceError(err error) *Error {
	var serviceErr *Error
	if errors.As(err, &serviceErr) {
		return serviceErr
	}
	return nil
}
