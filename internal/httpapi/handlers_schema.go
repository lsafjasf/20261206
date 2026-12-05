package httpapi

import (
	"net/http"

	"datacard/internal/datacard"
)

type publishSchemaRequest struct {
	datacard.SchemaVersion
	Actor string `json:"actor"`
}

func (s *Server) handleListDatasets(w http.ResponseWriter, _ *http.Request) {
	datasets := s.service.Datasets()
	writeJSON(w, http.StatusOK, map[string]any{"datasets": datasets, "count": len(datasets)})
}

func (s *Server) handleGetDataset(w http.ResponseWriter, r *http.Request) {
	dataset, err := s.service.Dataset(pathValue(r, "dataset"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, dataset)
}

func (s *Server) handleListSchemas(w http.ResponseWriter, r *http.Request) {
	datasetName := pathValue(r, "dataset")
	dataset, err := s.service.Dataset(datasetName)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"dataset":        dataset.Dataset,
		"display_name":   dataset.DisplayName,
		"active_version": dataset.ActiveVersion,
		"versions":       dataset.Versions,
		"version_count":  len(dataset.Versions),
	})
}

func (s *Server) handleGetSchema(w http.ResponseWriter, r *http.Request) {
	schema, err := s.service.Schema(pathValue(r, "dataset"), pathValue(r, "version"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, schema)
}

func (s *Server) handlePublishSchema(w http.ResponseWriter, r *http.Request) {
	var request publishSchemaRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeAPIError(w, err)
		return
	}
	request.SchemaVersion.Dataset = pathValue(r, "dataset")
	schema, card, err := s.service.PublishSchema(request.SchemaVersion, request.Actor)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"schema": schema, "card": card})
}

func (s *Server) handleSchemaDiff(w http.ResponseWriter, r *http.Request) {
	from := r.URL.Query().Get("from")
	to := r.URL.Query().Get("to")
	if from == "" || to == "" {
		writeAPIError(w, datacard.NewAPIError(http.StatusBadRequest, "MISSING_VERSION",
			"query parameters from and to are required"))
		return
	}
	diff, err := s.service.Diff(pathValue(r, "dataset"), from, to)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, diff)
}

func (s *Server) handleActivate(w http.ResponseWriter, r *http.Request) {
	var request datacard.ControlRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeAPIError(w, err)
		return
	}
	card, event, err := s.service.ActivateVersion(pathValue(r, "dataset"), request.Version, request)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"card": card, "event": event})
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	var request datacard.ControlRequest
	if err := decodeJSON(w, r, &request); err != nil {
		writeAPIError(w, err)
		return
	}
	card, event, err := s.service.RollbackVersion(pathValue(r, "dataset"), request.Version, request)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"card": card, "event": event})
}

func (s *Server) handleMockDistribution(w http.ResponseWriter, r *http.Request) {
	datasetName := pathValue(r, "dataset")
	if _, err := s.service.Dataset(datasetName); err != nil {
		writeAPIError(w, err)
		return
	}
	version := r.URL.Query().Get("version")
	if version == "" {
		writeAPIError(w, datacard.NewAPIError(http.StatusBadRequest, "MISSING_VERSION",
			"query parameter version is required"))
		return
	}
	mockVersion, distribution := s.service.MockDistribution(version)
	writeJSON(w, http.StatusOK, map[string]any{
		"dataset":              datasetName,
		"version":              version,
		"mock_version":         mockVersion,
		"anomaly_distribution": distribution,
	})
}

func (s *Server) handleListEvents(w http.ResponseWriter, r *http.Request) {
	datasetName := pathValue(r, "dataset")
	events := s.service.Events(datasetName)
	writeJSON(w, http.StatusOK, map[string]any{"dataset": datasetName, "events": events, "count": len(events)})
}
