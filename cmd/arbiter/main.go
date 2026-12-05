package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"arbiter/internal/httpapi"
	"arbiter/internal/service"
	"arbiter/internal/store"
)

func main() {
	defaultDir := filepath.Join("data", "arbiter")
	if v := os.Getenv("ARBITER_DATA_DIR"); v != "" {
		defaultDir = v
	}
	addr := flag.String("addr", envOr("ARBITER_ADDR", ":8080"), "HTTP listen address")
	dataDir := flag.String("data-dir", defaultDir, "directory for state.json and outbox.json")
	flag.Parse()

	st, err := store.New(*dataDir)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	svc := service.New(st)
	handler := httpapi.New(svc)

	log.Printf("arbiter listening on %s, data dir %s", *addr, *dataDir)
	server := &http.Server{Addr: *addr, Handler: handler}
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server: %v", err)
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
