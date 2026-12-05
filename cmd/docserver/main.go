package main

import (
	"flag"
	"log"
	"net/http"

	"docindex/internal/docindex"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dataDir := flag.String("data", "data", "directory for state, manual order and snapshots")
	flag.Parse()
	srv, err := docindex.NewServer(docindex.NewStore(*dataDir), docindex.NewMockSource())
	if err != nil {
		log.Fatalf("init server: %v", err)
	}
	log.Printf("docindex listening on %s, data dir %s", *addr, *dataDir)
	log.Fatal(http.ListenAndServe(*addr, srv))
}
