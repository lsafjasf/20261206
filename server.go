package main

import (
	"encoding/json"
	"net/http"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	_ = enc.Encode(v)
}

func loadPairs(store *Store) ([]Pair, []Source, error) {
	var pairs []Pair
	var sources []Source
	if err := store.Load("pairs", &pairs); err != nil {
		return nil, nil, err
	}
	if err := store.Load("sources", &sources); err != nil {
		return nil, nil, err
	}
	return pairs, sources, nil
}

func NewServer(store *Store) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
	})
	mux.HandleFunc("GET /api/pairs", func(w http.ResponseWriter, r *http.Request) {
		pairs, _, err := loadPairs(store)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		type summary struct {
			PairID   string `json:"pairId"`
			Question string `json:"question"`
		}
		out := []summary{}
		for _, p := range pairs {
			out = append(out, summary{PairID: p.ID, Question: p.Question})
		}
		writeJSON(w, http.StatusOK, out)
	})
	mux.HandleFunc("GET /api/pairs/{id}", func(w http.ResponseWriter, r *http.Request) {
		pairs, sources, err := loadPairs(store)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		id := r.PathValue("id")
		for _, p := range pairs {
			if p.ID == id {
				writeJSON(w, http.StatusOK, BlindQuery(p, sources))
				return
			}
		}
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "pair not found"})
	})
	mux.HandleFunc("GET /api/consistency", func(w http.ResponseWriter, r *http.Request) {
		var records []ConsistencyRecord
		if err := store.Load("consistency", &records); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, records)
	})
	mux.HandleFunc("GET /api/reviews", func(w http.ResponseWriter, r *http.Request) {
		var reviews []ManualReview
		if err := store.Load("manual-reviews", &reviews); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, reviews)
	})
	return mux
}
