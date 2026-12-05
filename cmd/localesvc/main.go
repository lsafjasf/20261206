package main

import (
	"flag"
	"log"
	"net/http"

	"localesvc/internal/locale"
	"localesvc/internal/replay"
	"localesvc/internal/service"
	"localesvc/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	rulesPath := flag.String("rules", "testdata/rules/rules.json", "rule catalog JSON")
	storePath := flag.String("store", "data/entries.json", "versioned entry store JSON")
	replayPath := flag.String("replay", "testdata/replay/samples.json", "replay suite JSON")
	flag.Parse()

	catalog, err := locale.LoadCatalog(*rulesPath)
	if err != nil {
		log.Fatalf("load rules: %v", err)
	}
	engine := locale.NewEngine(catalog)
	st, err := store.Open(*storePath)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	svc := service.New(engine, st)

	suite, err := replay.LoadSuite(*replayPath)
	if err != nil {
		log.Fatalf("load replay suite: %v", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/check", handleCheck(svc))
	mux.HandleFunc("POST /v1/entries/{id}/revise", handleRevise(svc))
	mux.HandleFunc("POST /v1/recompute", handleRecompute(svc))
	mux.HandleFunc("GET /v1/entries/{id}/history", handleHistory(svc))
	mux.HandleFunc("POST /v1/replay", handleReplay(replay.NewRunner(engine), suite))

	log.Printf("localesvc listening on %s (store=%s)", *addr, *storePath)
	if err := http.ListenAndServe(*addr, mux); err != nil {
		log.Fatal(err)
	}
}
