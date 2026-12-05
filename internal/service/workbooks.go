package service

import (
	"fmt"
	"sort"
	"strings"

	"spreadsheetaudit/internal/archive"
	"spreadsheetaudit/internal/engine"
	"spreadsheetaudit/internal/formula"
	"spreadsheetaudit/internal/model"
)

type SheetCellInput struct {
	Ref      string               `json:"ref"`
	Formula  string               `json:"formula,omitempty"`
	Value    model.Value          `json:"value,omitempty"`
	Override *model.Value         `json:"override,omitempty"`
	Source   *model.SourceBinding `json:"source,omitempty"`
}

type SheetInput struct {
	Name  string           `json:"name"`
	Cells []SheetCellInput `json:"cells"`
}

type CreateWorkbookRequest struct {
	Name         string              `json:"name"`
	Sheets       []SheetInput        `json:"sheets,omitempty"`
	Cells        []model.Cell        `json:"cells,omitempty"`
	Data         *model.Data         `json:"data,omitempty"`
	Aggregations []model.Aggregation `json:"aggregations,omitempty"`
	Sources      []model.Source      `json:"sources,omitempty"`
}

type CreateWorkbookResponse struct {
	Workbook     WorkbookSummary       `json:"workbook"`
	Version      VersionSummary        `json:"version"`
	Recalculated []string              `json:"recalculated"`
	Protected    []string              `json:"protectedOverrides"`
	Provenance   []archive.SourceCheck `json:"provenance"`
}

func (s *Service) CreateWorkbook(req CreateWorkbookRequest) (*CreateWorkbookResponse, *Error) {
	if strings.TrimSpace(req.Name) == "" {
		return nil, badRequest("workbook name is required")
	}
	data, err := buildCreateData(req)
	if err != nil {
		return nil, badRequest("%v", err)
	}
	data, err = engine.NormalizeData(data)
	if err != nil {
		return nil, badRequest("%v", err)
	}
	if err := model.ValidateSources(req.Sources); err != nil {
		return nil, badRequest("%v", err)
	}
	checks := archive.VerifySources(data, req.Sources)
	if !archive.SourcesOK(checks) {
		return nil, unprocessable("source provenance is incomplete: %+v", checks)
	}
	versionID := "v1"
	if err := validateAggregations(data, versionID); err != nil {
		return nil, badRequest("%v", err)
	}
	_, recalc, err := engine.CalculateAll(data, versionID)
	if err != nil {
		return nil, badRequest("%v", err)
	}
	now := s.now().UTC()
	workbookID := "wb-" + randomID(8)
	sources := append([]model.Source(nil), req.Sources...)
	sort.Slice(sources, func(i, j int) bool { return sources[i].ID < sources[j].ID })
	version := &model.Version{
		ID: versionID, WorkbookID: workbookID, Sequence: 1,
		CreatedAt: now, Reason: "initial import", Data: data,
		Sources: sources,
	}
	version.SnapshotHash = model.SnapshotHash(version.Data, version.Sources)
	workbook := &model.Workbook{
		ID: workbookID, Name: req.Name, Current: versionID,
		CreatedAt: now, Versions: map[string]*model.Version{versionID: version},
	}
	s.mu.Lock()
	s.workbooks[workbookID] = workbook
	s.mu.Unlock()
	return &CreateWorkbookResponse{
		Workbook: summarizeWorkbook(workbook), Version: summarizeVersion(version),
		Recalculated: recalc.Recalculated, Protected: recalc.Protected,
		Provenance: checks,
	}, nil
}

func buildCreateData(req CreateWorkbookRequest) (model.Data, error) {
	data := model.NewData()
	if req.Data != nil {
		data = req.Data.Clone()
		if data.Cells == nil {
			data.Cells = make(map[string]model.Cell)
		}
		if data.Aggregations == nil {
			data.Aggregations = make(map[string]model.Aggregation)
		}
	}
	for _, cell := range req.Cells {
		ref, err := model.ParseRef(cell.Ref, "")
		if err != nil {
			return model.Data{}, fmt.Errorf("cell %q: %w", cell.Ref, err)
		}
		cell.Ref = ref.String()
		data.Cells[cell.Ref] = cell
	}
	for _, sheet := range req.Sheets {
		if strings.TrimSpace(sheet.Name) == "" {
			return model.Data{}, fmt.Errorf("sheet name is required")
		}
		for _, input := range sheet.Cells {
			refText := input.Ref
			ref, err := model.ParseRef(refText, sheet.Name)
			if err != nil {
				return model.Data{}, fmt.Errorf("sheet %s cell %q: %w", sheet.Name, refText, err)
			}
			cell := model.Cell{
				Ref: ref.String(), Formula: input.Formula,
				Value: input.Value, Override: input.Override,
			}
			if input.Source != nil {
				cell.Source = *input.Source
			}
			data.Cells[cell.Ref] = cell
		}
	}
	for _, agg := range req.Aggregations {
		if strings.TrimSpace(agg.ID) == "" {
			return model.Data{}, fmt.Errorf("aggregation id is required")
		}
		if strings.TrimSpace(agg.Formula) == "" {
			return model.Data{}, fmt.Errorf("aggregation %q formula is required", agg.ID)
		}
		if _, exists := data.Aggregations[agg.ID]; exists {
			return model.Data{}, fmt.Errorf("duplicate aggregation id %q", agg.ID)
		}
		data.Aggregations[agg.ID] = agg
	}
	return data, nil
}

func validateAggregations(data model.Data, versionID string) error {
	defaultSheet := engine.DefaultSheet(data)
	for id, agg := range data.Aggregations {
		if _, err := formula.Parse(agg.Formula, defaultSheet); err != nil {
			return fmt.Errorf("aggregation %q in %s: %w", id, versionID, err)
		}
	}
	return nil
}

type UpdateRequest struct {
	Reason         string         `json:"reason,omitempty"`
	Edits          []engine.Edit  `json:"edits,omitempty"`
	Changes        []engine.Edit  `json:"changes,omitempty"`
	Sources        []model.Source `json:"sources,omitempty"`
	ReplaceSources bool           `json:"replaceSources,omitempty"`
}

type UpdateResponse struct {
	WorkbookID   string                `json:"workbookId"`
	FromVersion  string                `json:"fromVersion"`
	Version      VersionSummary        `json:"version"`
	Recalculated []string              `json:"recalculated"`
	Protected    []string              `json:"protectedOverrides"`
	Changed      []string              `json:"changed"`
	Diff         model.VersionDiff     `json:"diff"`
	FormulaDiff  []model.CellChange    `json:"formulaDiff"`
	Provenance   []archive.SourceCheck `json:"provenance"`
}

func (s *Service) UpdateWorkbook(workbookID string, req UpdateRequest) (*UpdateResponse, *Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.updateWorkbookLocked(workbookID, req)
}

func (s *Service) updateWorkbookLocked(workbookID string, req UpdateRequest) (*UpdateResponse, *Error) {
	workbook, ok := s.workbooks[workbookID]
	if !ok {
		return nil, notFound("workbook %s not found", workbookID)
	}
	parent := workbook.Versions[workbook.Current]
	if parent == nil {
		return nil, internalError("workbook %s has no current version", workbookID)
	}
	edits := append(append([]engine.Edit(nil), req.Edits...), req.Changes...)
	if len(edits) == 0 && len(req.Sources) == 0 {
		return nil, badRequest("update contains no cell edits or source changes")
	}
	versionID := fmt.Sprintf("v%d", parent.Sequence+1)
	sources, err := mergeSources(parent.Sources, req.Sources, req.ReplaceSources)
	if err != nil {
		return nil, badRequest("%v", err)
	}
	data, recalc, err := engine.ApplyEdits(parent.Data, edits, versionID)
	if err != nil {
		return nil, unprocessable("%v", err)
	}
	checks := archive.VerifySources(data, sources)
	if !archive.SourcesOK(checks) {
		return nil, unprocessable("source provenance is incomplete: %+v", checks)
	}
	now := s.now().UTC()
	version := &model.Version{
		ID: versionID, WorkbookID: workbookID, Sequence: parent.Sequence + 1,
		ParentID: parent.ID, CreatedAt: now, Reason: req.Reason,
		Data: data, Sources: sources,
	}
	version.SnapshotHash = model.SnapshotHash(version.Data, version.Sources)
	workbook.Versions[versionID] = version
	workbook.Current = versionID
	diff := model.DiffData(parent, version)
	return &UpdateResponse{
		WorkbookID: workbookID, FromVersion: parent.ID, Version: summarizeVersion(version),
		Recalculated: recalc.Recalculated, Protected: recalc.Protected,
		Changed: recalc.Changed, Diff: diff, FormulaDiff: diff.FormulaChanges(),
		Provenance: checks,
	}, nil
}

func mergeSources(old []model.Source, updates []model.Source, replace bool) ([]model.Source, error) {
	if replace {
		if err := model.ValidateSources(updates); err != nil {
			return nil, err
		}
		return append([]model.Source(nil), updates...), nil
	}
	byID := make(map[string]model.Source, len(old)+len(updates))
	for _, source := range old {
		byID[source.ID] = source
	}
	for _, source := range updates {
		byID[source.ID] = source
	}
	out := make([]model.Source, 0, len(byID))
	for _, source := range byID {
		out = append(out, source)
	}
	if err := model.ValidateSources(out); err != nil {
		return nil, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

type OverrideRequest struct {
	Ref    string       `json:"ref"`
	Value  *model.Value `json:"value,omitempty"`
	Actor  string       `json:"actor,omitempty"`
	Clear  bool         `json:"clear,omitempty"`
	Reason string       `json:"reason,omitempty"`
}

func (s *Service) SetOverride(workbookID string, req OverrideRequest) (*UpdateResponse, *Error) {
	if strings.TrimSpace(req.Ref) == "" {
		return nil, badRequest("override ref is required")
	}
	if req.Value == nil && !req.Clear {
		return nil, badRequest("override value is required unless clear is true")
	}
	if req.Value != nil && req.Clear {
		return nil, badRequest("override cannot set a value and clear it at the same time")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	workbook, ok := s.workbooks[workbookID]
	if !ok {
		return nil, notFound("workbook %s not found", workbookID)
	}
	current := workbook.Versions[workbook.Current]
	ref, err := model.ParseRef(req.Ref, "")
	if err != nil {
		return nil, badRequest("%v", err)
	}
	if _, exists := current.Data.Cells[ref.String()]; !exists {
		return nil, notFound("cell %s not found", ref.String())
	}
	edit := engine.Edit{Ref: ref.String(), Override: req.Value, ClearOverride: req.Clear}
	reason := req.Reason
	if reason == "" {
		reason = "manual override by " + defaultActor(req.Actor)
	}
	return s.updateWorkbookLocked(workbookID, UpdateRequest{Reason: reason, Edits: []engine.Edit{edit}})
}

func defaultActor(actor string) string {
	if strings.TrimSpace(actor) == "" {
		return "operator"
	}
	return actor
}
