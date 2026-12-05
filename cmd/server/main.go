package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"attackcorpus/internal/api"
	"attackcorpus/internal/corpus"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataPath := flag.String("data", "data/corpus.json", "JSON persistence file path")
	flag.Parse()

	clock := func() time.Time { return time.Now().UTC() }
	store := corpus.NewStore(*dataPath)
	if err := store.Load(); err != nil {
		log.Fatalf("load corpus: %v", err)
	}
	runner := corpus.NewMockRunner(nil, clock)
	svc := corpus.NewService(store, runner, clock)
	if err := seedSamples(svc); err != nil {
		log.Fatalf("seed corpus: %v", err)
	}

	handler := api.NewServer(svc)
	log.Printf("attack corpus service listening on %s (data=%s)", *addr, *dataPath)
	if err := http.ListenAndServe(*addr, handler); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}
