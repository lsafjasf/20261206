// Command lbserver serves the leaderboard comparability API and the
// local mock replay API, backed by JSON files in a data directory.
package main

import (
	"encoding/json"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"leaderboard/internal/board"
	"leaderboard/internal/mock"
)

func main() {
	dataDir := flag.String("data", "data", "directory with samples.json, scores.json, auth.json")
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	flag.Parse()

	store := board.NewStore()
	must(loadJSON(filepath.Join(*dataDir, "samples.json"), &store.Samples))
	var recs []board.ScoreRecord
	must(loadJSON(filepath.Join(*dataDir, "scores.json"), &recs))
	for _, r := range recs {
		store.AddRecord(r)
	}

	fs := &board.FileStore{Dir: *dataDir}
	mockSrv, err := mock.NewServer(
		filepath.Join(*dataDir, "auth.json"),
		filepath.Join(*dataDir, "receipts.jsonl"),
	)
	must(err)

	mux := http.NewServeMux()
	mux.Handle("POST /replay/scores", mockSrv.Handler())
	mux.Handle("POST /replay/disputes", mockSrv.Handler())
	mux.Handle("GET /receipts", mockSrv.Handler())

	mux.HandleFunc("GET /compare", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		cmp := store.Compare(q.Get("a"), q.Get("b"), q.Get("eval"), board.RefusalPolicy(q.Get("policy")))
		writeJSON(w, http.StatusOK, cmp)
	})
	mux.HandleFunc("GET /rank", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		writeJSON(w, http.StatusOK, store.Rank(q.Get("eval"), board.RefusalPolicy(q.Get("policy"))))
	})
	mux.HandleFunc("POST /withdraw", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			SampleID string `json:"sample_id"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
			return
		}
		res, err := store.WithdrawSample(fs, req.SampleID, time.Now())
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	mux.HandleFunc("POST /exceptions", func(w http.ResponseWriter, r *http.Request) {
		var ex board.Exception
		if err := json.NewDecoder(r.Body).Decode(&ex); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid body"})
			return
		}
		ex.CreatedAt = time.Now()
		if err := fs.SaveException(ex); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, ex)
	})

	log.Printf("lbserver listening on %s, data dir %s", *addr, *dataDir)
	log.Fatal(http.ListenAndServe(*addr, mux))
}

func loadJSON(path string, v any) error {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(data, v)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func must(err error) {
	if err != nil {
		log.Fatal(err)
	}
}
