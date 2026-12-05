package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"strings"
	"time"
)

type API struct {
	service *Service
	web     fs.FS
}

func NewAPI(service *Service, web fs.FS) http.Handler {
	api := &API{service: service, web: web}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", api.health)
	mux.HandleFunc("GET /api/interfaces", api.interfaces)
	mux.HandleFunc("GET /api/models", api.models)
	mux.HandleFunc("GET /api/permissions", api.permissions)
	mux.HandleFunc("POST /api/demo", api.demo)

	mux.HandleFunc("GET /api/v1/runs", api.listRuns)
	mux.HandleFunc("POST /api/v1/runs", api.createRun)
	mux.HandleFunc("GET /api/v1/runs/{runId}", api.getRun)
	mux.HandleFunc("POST /api/v1/runs/{runId}/retry", api.retryRun)
	mux.HandleFunc("GET /api/v1/archive", api.archive)

	mux.HandleFunc("GET /api/v2/runs", api.listRuns)
	mux.HandleFunc("POST /api/v2/runs", api.createRun)
	mux.HandleFunc("GET /api/v2/runs/{runId}", api.getRun)
	mux.HandleFunc("POST /api/v2/runs/{runId}/retry", api.retryRun)
	mux.HandleFunc("POST /api/v2/runs/{runId}/branches/{branchId}/retry", api.retryBranch)
	mux.HandleFunc("GET /api/v2/runs/{runId}/snapshots", api.snapshots)
	mux.HandleFunc("GET /api/v2/archive/download", api.archiveDownload)
	mux.HandleFunc("GET /api/v2/archive", api.archive)

	mux.HandleFunc("/", api.static)
	return api.middleware(mux)
}

func (api *API) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		started := time.Now()
		writer.Header().Set("X-Content-Type-Options", "nosniff")
		writer.Header().Set("Referrer-Policy", "no-referrer")
		writer.Header().Set("Cache-Control", "no-store")
		defer func() {
			if recovered := recover(); recovered != nil {
				log.Printf("panic serving %s %s: %v", request.Method, request.URL.Path, recovered)
				writeError(writer, http.StatusInternalServerError, errors.New("internal server error"))
				return
			}
			log.Printf("%s %s %s", request.Method, request.URL.Path, time.Since(started).Round(time.Millisecond))
		}()
		next.ServeHTTP(writer, request)
	})
}

func (api *API) health(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{
		"status":  "ok",
		"service": "paraphrase-guard",
		"version": "v2",
	})
}

func (api *API) interfaces(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, InterfaceVersions())
}

func (api *API) models(writer http.ResponseWriter, _ *http.Request) {
	writeJSON(writer, http.StatusOK, map[string]any{
		"models":   AvailableModels(),
		"selected": "mock-1.2",
	})
}

func (api *API) permissions(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	writeJSON(writer, http.StatusOK, map[string]any{
		"actor":       actor,
		"permissions": PermissionsFor(actor.Role),
		"roles": map[Role][]string{
			RoleAdmin:  PermissionsFor(RoleAdmin),
			RoleEditor: PermissionsFor(RoleEditor),
			RoleViewer: PermissionsFor(RoleViewer),
		},
	})
}

func (api *API) listRuns(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	runs, err := api.service.ListRuns(actor)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{"runs": runs, "count": len(runs)})
}

func (api *API) createRun(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	var body CreateRunRequest
	if err := decodeJSON(request, &body); err != nil {
		writeError(writer, http.StatusBadRequest, err)
		return
	}
	run, err := api.service.CreateRun(actor, body)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusCreated, run)
}

func (api *API) getRun(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	run, err := api.service.GetRun(actor, request.PathValue("runId"))
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, run)
}

func (api *API) retryRun(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	var body RetryRequest
	if request.ContentLength != 0 {
		if err := decodeJSON(request, &body); err != nil {
			writeError(writer, http.StatusBadRequest, err)
			return
		}
	}
	run, err := api.service.Retry(actor, request.PathValue("runId"), body)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, run)
}

func (api *API) retryBranch(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	var body RetryRequest
	if request.ContentLength != 0 {
		if err := decodeJSON(request, &body); err != nil {
			writeError(writer, http.StatusBadRequest, err)
			return
		}
	}
	run, err := api.service.RetryBranch(actor, request.PathValue("runId"), request.PathValue("branchId"), body)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, run)
}

func (api *API) snapshots(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	run, err := api.service.GetRun(actor, request.PathValue("runId"))
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"baseline":  run.Baseline,
		"snapshots": run.Snapshots,
		"count":     len(run.Snapshots),
	})
}

func (api *API) archive(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	records, err := api.service.Archive(actor)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusOK, map[string]any{
		"actor":   actor,
		"records": records,
		"count":   len(records),
	})
}

func (api *API) archiveDownload(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	records, err := api.service.Archive(actor)
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Content-Disposition", `attachment; filename="paraphrase-archive.json"`)
	writer.WriteHeader(http.StatusOK)
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(map[string]any{
		"exportedAt": time.Now().UTC(),
		"actor":      actor,
		"records":    records,
	})
}

func (api *API) demo(writer http.ResponseWriter, request *http.Request) {
	actor := actorFrom(request)
	run, err := api.service.CreateRun(actor, CreateRunRequest{
		Title:        "Acme delivery commitment",
		Answer:       "本团队承诺在 2026-12-20 前，为 Acme 交付 2 个 API 模块，并提供 30 天免费保修。",
		Variants:     []string{"formal", "concise", "natural"},
		ModelVersion: "mock-1.2",
		FailureDefinitions: []FailureDefinition{{
			Variant: "natural", Reason: "mock provider timeout (demo failure)",
		}},
	})
	if err != nil {
		writeServiceError(writer, err)
		return
	}
	writeJSON(writer, http.StatusCreated, run)
}

func (api *API) static(writer http.ResponseWriter, request *http.Request) {
	if api.web == nil {
		http.NotFound(writer, request)
		return
	}
	path := strings.TrimPrefix(request.URL.Path, "/")
	if path == "" {
		path = "index.html"
	}
	if _, err := fs.Stat(api.web, path); err != nil {
		http.NotFound(writer, request)
		return
	}
	http.FileServer(http.FS(api.web)).ServeHTTP(writer, request)
}

func decodeJSON(request *http.Request, target any) error {
	defer request.Body.Close()
	decoder := json.NewDecoder(io.LimitReader(request.Body, 1<<20))
	if err := decoder.Decode(target); err != nil {
		return fmt.Errorf("invalid JSON body: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain one JSON object")
	}
	return nil
}

func actorFrom(request *http.Request) Actor {
	return NormalizeActor(request.Header.Get("X-Actor-Name"), request.Header.Get("X-Actor-Role"))
}

func writeJSON(writer http.ResponseWriter, status int, value any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	encoder := json.NewEncoder(writer)
	encoder.SetIndent("", "  ")
	_ = encoder.Encode(value)
}

func writeError(writer http.ResponseWriter, status int, err error) {
	writeJSON(writer, status, map[string]any{"error": err.Error()})
}

func writeServiceError(writer http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrForbidden):
		writeError(writer, http.StatusForbidden, err)
	case errors.Is(err, ErrNotFound):
		writeError(writer, http.StatusNotFound, err)
	case errors.Is(err, ErrInvalid):
		writeError(writer, http.StatusBadRequest, err)
	case errors.Is(err, ErrNoRetryable):
		writeError(writer, http.StatusConflict, err)
	default:
		writeError(writer, http.StatusInternalServerError, err)
	}
}
