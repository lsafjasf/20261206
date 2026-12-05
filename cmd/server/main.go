// Command server runs the idempotent reconciliation service.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"idemprecon/internal/api"
	"idemprecon/internal/downstream"
	"idemprecon/internal/service"
	"idemprecon/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	stateFile := flag.String("state", "data/state.json", "path to the JSON state file")
	flag.Parse()

	st, err := store.New(*stateFile)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	ds := downstream.New()
	svc := service.New(st, ds)
	server := api.NewServer(svc, ds)

	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           server.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("idempotent reconciliation service listening on %s (state=%s, status page /status)",
		*addr, *stateFile)
	if err := httpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server: %v", err)
	}
}
