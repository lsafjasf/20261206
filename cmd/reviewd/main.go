// Command reviewd runs the review-rule conflict service.
package main

import (
	"flag"
	"log"
	"net/http"

	"reviewd/internal/api"
	"reviewd/internal/engine"
	"reviewd/internal/lease"
	"reviewd/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dataDir := flag.String("data", "data", "directory for JSON batch files")
	flag.Parse()

	st, err := store.New(*dataDir)
	if err != nil {
		log.Fatalf("store: %v", err)
	}
	srv := api.New(engine.New(st), lease.NewManager(), st)
	log.Printf("reviewd listening on %s, batches in %s", *addr, *dataDir)
	log.Fatal(http.ListenAndServe(*addr, srv.Mux()))
}
