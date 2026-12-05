// Command server runs the contract obligation relationship service.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"contractobligations/internal/engine"
	"contractobligations/internal/httpapi"
	"contractobligations/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "./data", "directory for JSON state files")
	flag.Parse()

	st, err := store.New(*dataDir)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	eng, err := engine.New(st)
	if err != nil {
		log.Fatalf("init engine: %v", err)
	}
	// Re-derive views on boot so snapshots restored on disk are respected.
	eng.FullRecompute()

	srv := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.New(eng).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("contract obligation service listening on %s, data dir %s", *addr, *dataDir)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server: %v", err)
	}
}
