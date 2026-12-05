package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"factcheck/internal/engine"
	"factcheck/internal/httpapi"
	"factcheck/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "data", "directory containing mock.json")
	outDir := flag.String("out", "data/out", "directory for adjudication and candidate JSON files")
	flag.Parse()

	st, err := store.New(*dataDir, *outDir)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	eng := engine.New(st.Dataset())
	handler := httpapi.New(st, eng).Routes()
	srv := http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("factcheck service listening on %s (data=%s out=%s)", *addr, *dataDir, *outDir)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}
