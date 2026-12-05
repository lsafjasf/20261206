package docindex

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

// Server exposes the index over HTTP. Every response names its source.
type Server struct {
	Store  *Store
	Source Source
	mux    *http.ServeMux
}

func NewServer(store *Store, src Source) (*Server, error) {
	ix, err := store.LoadState()
	if err != nil {
		return nil, err
	}
	s := &Server{Store: store, Source: src, mux: http.NewServeMux()}
	s.routes(ix)
	return s, nil
}

func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mux.ServeHTTP(w, r)
}

type envelope struct {
	Source string `json:"source"`
	Data   any    `json:"data"`
}

func writeData(w http.ResponseWriter, status int, source string, data any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(envelope{Source: source, Data: data})
}

func writeErr(w http.ResponseWriter, status int, source, msg string) {
	writeData(w, status, source, map[string]string{"error": msg})
}

func (s *Server) routes(ix *Index) {
	now := func() time.Time { return time.Now().UTC() }
	persist := func() { _ = s.Store.SaveState(ix) }

	s.mux.HandleFunc("GET /api/index", func(w http.ResponseWriter, r *http.Request) {
		writeData(w, http.StatusOK, "state", ix)
	})

	s.mux.HandleFunc("GET /api/issues", func(w http.ResponseWriter, r *http.Request) {
		writeData(w, http.StatusOK, "state", ix.Issues)
	})

	s.mux.HandleFunc("POST /api/import", func(w http.ResponseWriter, r *http.Request) {
		im := NewImporter(ix, s.Source)
		rep := im.Import()
		persist()
		writeData(w, http.StatusOK, rep.Source, rep)
	})

	s.mux.HandleFunc("POST /api/import/resume", func(w http.ResponseWriter, r *http.Request) {
		im := NewImporter(ix, s.Source)
		rep := im.Resume()
		persist()
		writeData(w, http.StatusOK, rep.Source, rep)
	})

	s.mux.HandleFunc("POST /api/order", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Order []string `json:"order"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeErr(w, http.StatusBadRequest, "manual-order", "invalid JSON body")
			return
		}
		if err := ix.ApplyManualOrder(req.Order, now()); err != nil {
			writeErr(w, http.StatusConflict, "manual-order", err.Error())
			return
		}
		if err := s.Store.SaveManualOrder(req.Order); err != nil {
			writeErr(w, http.StatusInternalServerError, "manual-order", err.Error())
			return
		}
		persist()
		writeData(w, http.StatusOK, "manual-order", map[string]any{"order": ix.Order})
	})

	s.mux.HandleFunc("GET /api/snapshots", func(w http.ResponseWriter, r *http.Request) {
		names, err := s.Store.Snapshots()
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "snapshots", err.Error())
			return
		}
		writeData(w, http.StatusOK, "snapshots", names)
	})

	s.mux.HandleFunc("POST /api/snapshots", func(w http.ResponseWriter, r *http.Request) {
		name, err := s.Store.Snapshot(ix)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "snapshots", err.Error())
			return
		}
		writeData(w, http.StatusCreated, "snapshots", map[string]string{"snapshot": name})
	})

	s.mux.HandleFunc("POST /api/chapters/{id}/rechunk", func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		raw, err := s.Source.Fetch(id)
		if err != nil {
			writeErr(w, http.StatusNotFound, s.Source.Name(), err.Error())
			return
		}
		chunkFn := func(ch *Chapter) ([]Chunk, error) {
			return chunkText(ch.ID, raw.Body, 32)
		}
		if err := ix.Rechunk(id, chunkFn, now()); err != nil {
			persist() // keep the preserved original chunks and coordinates
			if strings.Contains(err.Error(), "original chunks kept") {
				writeErr(w, http.StatusConflict, s.Source.Name(), err.Error())
				return
			}
			writeErr(w, http.StatusNotFound, s.Source.Name(), err.Error())
			return
		}
		persist()
		writeData(w, http.StatusOK, s.Source.Name(), ix.Chapters[id])
	})
}
