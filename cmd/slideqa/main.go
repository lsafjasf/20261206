// Command slideqa serves the versioned slide question-answering API.
package main

import (
	"flag"
	"log"
	"net/http"

	"slideqa/internal/deck"
	"slideqa/internal/httpapi"
	"slideqa/internal/index"
	"slideqa/internal/qa"
	"slideqa/internal/relocate"
	"slideqa/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	deckDir := flag.String("decks", "mockdata", "directory of versioned deck JSON files")
	snapshotDir := flag.String("snapshots", "snapshots", "directory for answer snapshot JSON files")
	flag.Parse()

	registry, err := deck.LoadDir(*deckDir)
	if err != nil {
		log.Fatalf("load decks: %v", err)
	}
	evidenceIndex := index.Build(registry)
	snapshots, err := store.New(*snapshotDir)
	if err != nil {
		log.Fatalf("open snapshot store: %v", err)
	}

	server := httpapi.NewServer(
		registry,
		evidenceIndex,
		qa.NewEngine(evidenceIndex, registry),
		relocate.New(registry),
		snapshots,
	)

	mux := http.NewServeMux()
	server.Register(mux)

	log.Printf("slideqa listening on %s (decks=%s snapshots=%s)", *addr, *deckDir, *snapshotDir)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatal(err)
	}
}
