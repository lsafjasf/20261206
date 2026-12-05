package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"time"

	"handoffsvc/internal/handoff"
	"handoffsvc/internal/handoffapi"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "./data", "snapshot directory")
	leaseTTL := flag.Duration("lease-ttl", 15*time.Minute, "receiver lease duration")
	flag.Parse()

	store, err := handoff.NewFileStore(*dataDir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	transport := handoff.NewMockTransport()
	svc := handoff.NewService(store,
		handoff.WithTransport(transport),
		handoff.WithLeaseTTL(*leaseTTL),
	)

	// Demo side effect: a notification dispatch with an idempotent result.
	svc.RegisterSideEffect("notify", func(ctx context.Context, key string) (string, error) {
		log.Printf("executing side effect notify:%s", key)
		return "notified:" + key, nil
	})

	srv := &http.Server{
		Addr:              *addr,
		Handler:           handoffapi.NewHandler(svc),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("handoff service listening on %s (data=%s)", *addr, *dataDir)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server: %v", err)
	}
}
