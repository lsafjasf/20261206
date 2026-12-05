package service

import (
	"encoding/json"
	"io"
	"net/http"
	"sort"
	"strings"

	"spreadsheetaudit/internal/archive"
	"spreadsheetaudit/internal/model"
)

const maxRequestBody = 32 << 20

func (s *Service) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /api/workbooks", s.handleListWorkbooks)
	mux.HandleFunc("POST /api/workbooks", s.handleCreateWorkbook)
	mux.HandleFunc("GET /api/workbooks/{id}", s.handleGetWorkbook)
	mux.HandleFunc("GET /api/workbooks/{id}/versions", s.handleListVersions)
	mux.HandleFunc("GET /api/workbooks/{id}/versions/{version}", s.handleGetVersion)
	mux.HandleFunc("POST /api/workbooks/{id}/updates", s.handleUpdate)
	mux.HandleFunc("POST /api/workbooks/{id}/overrides", s.handleOverride)
	mux.HandleFunc("POST /api/workbooks/{id}/queries", s.handleQuery)
	mux.HandleFunc("POST /api/leases", s.handleCreateLease)
	mux.HandleFunc("GET /api/replay", s.handleReplayGet)
	mux.HandleFunc("POST /api/replay", s.handleReplayPost)
	mux.HandleFunc("GET /api/archive", s.handleArchiveList)
	mux.HandleFunc("GET /api/archive/{queryId}", s.handleArchiveGet)
	return recoveryMiddleware(mux)
}

func recoveryMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if recovered := recover(); recovered != nil {
				writeError(w, internalError("panic: %v", recovered))
			}
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		next.ServeHTTP(w, r)
	})
}

func (s *Service) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "archiveVersion": archive.ArchiveVersion})
}

func (s *Service) handleIndex(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"service": "spreadsheet-query-audit",
		"endpoints": []string{
			"POST /api/workbooks", "GET /api/workbooks/{id}",
			"POST /api/workbooks/{id}/updates",
			"POST /api/workbooks/{id}/overrides",
			"POST /api/workbooks/{id}/queries",
			"POST /api/leases", "GET|POST /api/replay",
			"GET /api/archive",
		},
	})
}

func (s *Service) handleListWorkbooks(w http.ResponseWriter, _ *http.Request) {
	list := s.ListWorkbooks()
	sort.Slice(list, func(i, j int) bool { return list[i].CreatedAt.Before(list[j].CreatedAt) })
	writeJSON(w, http.StatusOK, list)
}

func (s *Service) handleCreateWorkbook(w http.ResponseWriter, r *http.Request) {
	var req CreateWorkbookRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, apiErr := s.CreateWorkbook(req)
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

type WorkbookDetail struct {
	WorkbookSummary
	Versions    []VersionSummary `json:"versions"`
	CurrentData model.Data       `json:"currentData"`
	Sources     []model.Source   `json:"sources"`
}

func (s *Service) handleGetWorkbook(w http.ResponseWriter, r *http.Request) {
	workbook, apiErr := s.GetWorkbook(r.PathValue("id"))
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	current := workbook.Versions[workbook.Current]
	detail := WorkbookDetail{WorkbookSummary: summarizeWorkbook(workbook), Versions: versionSummaries(workbook)}
	if current != nil {
		detail.CurrentData = current.Data
		detail.Sources = current.Sources
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Service) handleListVersions(w http.ResponseWriter, r *http.Request) {
	workbook, apiErr := s.GetWorkbook(r.PathValue("id"))
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusOK, versionSummaries(workbook))
}

func versionSummaries(workbook *model.Workbook) []VersionSummary {
	out := make([]VersionSummary, 0, len(workbook.Versions))
	for _, version := range workbook.Versions {
		out = append(out, summarizeVersion(version))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Sequence < out[j].Sequence })
	return out
}

func (s *Service) handleGetVersion(w http.ResponseWriter, r *http.Request) {
	version, apiErr := s.GetVersion(r.PathValue("id"), r.PathValue("version"))
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusOK, version)
}

func (s *Service) handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req UpdateRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, apiErr := s.UpdateWorkbook(r.PathValue("id"), req)
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Service) handleOverride(w http.ResponseWriter, r *http.Request) {
	var req OverrideRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, apiErr := s.SetOverride(r.PathValue("id"), req)
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Service) handleQuery(w http.ResponseWriter, r *http.Request) {
	var req QueryRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	resp, apiErr := s.Query(r.PathValue("id"), req)
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusCreated, resp)
}

func (s *Service) handleCreateLease(w http.ResponseWriter, r *http.Request) {
	var req LeaseRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	lease, apiErr := s.CreateLease(req)
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"lease": lease, "check": archive.ValidAt(*lease, s.now().UTC())})
}

type ReplayRequest struct {
	QueryID string               `json:"queryId,omitempty"`
	Record  *archive.QueryRecord `json:"record,omitempty"`
}

func (s *Service) handleReplayGet(w http.ResponseWriter, r *http.Request) {
	queryID := r.URL.Query().Get("queryId")
	s.replayAndWrite(w, queryID, nil)
}

func (s *Service) handleReplayPost(w http.ResponseWriter, r *http.Request) {
	var req ReplayRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, err)
		return
	}
	s.replayAndWrite(w, req.QueryID, req.Record)
}

func (s *Service) replayAndWrite(w http.ResponseWriter, queryID string, record *archive.QueryRecord) {
	if record != nil {
		result, apiErr := s.ReplayRecord(record)
		if apiErr != nil && result == nil {
			writeError(w, apiErr)
			return
		}
		status := http.StatusOK
		if apiErr != nil {
			status = apiErr.Status
		}
		writeJSON(w, status, result)
		return
	}
	if strings.TrimSpace(queryID) == "" {
		writeError(w, badRequest("queryId or record is required"))
		return
	}
	result, apiErr := s.ReplayByID(queryID)
	if apiErr != nil && result == nil {
		writeError(w, apiErr)
		return
	}
	status := http.StatusOK
	if apiErr != nil {
		status = apiErr.Status
	}
	writeJSON(w, status, result)
}

func (s *Service) handleArchiveList(w http.ResponseWriter, _ *http.Request) {
	list, apiErr := s.ListArchive()
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *Service) handleArchiveGet(w http.ResponseWriter, r *http.Request) {
	record, apiErr := s.LoadArchive(r.PathValue("queryId"))
	if apiErr != nil {
		writeError(w, apiErr)
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) *Error {
	if r.Body == nil {
		return badRequest("request body is required")
	}
	defer r.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(r.Body, maxRequestBody))
	decoder.UseNumber()
	if err := decoder.Decode(dst); err != nil {
		return badRequest("invalid JSON body: %v", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		return badRequest("request body must contain one JSON object")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	encoder := json.NewEncoder(w)
	encoder.SetEscapeHTML(false)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

func writeError(w http.ResponseWriter, apiErr *Error) {
	if apiErr == nil {
		apiErr = internalError("unknown error")
	}
	writeJSON(w, apiErr.Status, map[string]any{"error": apiErr})
}
