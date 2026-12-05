// Command indexd runs the vector index expansion migration service.
//
// It loads the local multi-dimension mock, builds the old v1 and new v2
// indexes, prepares a default migration plan (delivering plan, shard-state
// and rollback-point JSON artifacts), and serves the HTTP API.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"vectormigrate/internal/api"
	"vectormigrate/internal/migrate"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	mockPath := flag.String("mock", "mock/vectors.json", "local vector mock path")
	dataDir := flag.String("data", "data", "JSON artifact directory")
	seed := flag.Int64("seed", 40052, "deterministic simulation seed")
	batchSize := flag.Int("batch-size", 2, "shards per migration batch")
	windowSeconds := flag.Int("rollback-window", 1800, "rollback window in seconds")
	flag.Parse()

	orch, err := migrate.New(migrate.Config{
		MockPath:      *mockPath,
		DataDir:       *dataDir,
		Seed:          *seed,
		BatchSize:     *batchSize,
		WindowSeconds: *windowSeconds,
	})
	if err != nil {
		log.Fatalf("init orchestrator: %v", err)
	}

	if _, err := orch.Plan(migrate.PlanRequest{
		BatchSize:     *batchSize,
		WindowSeconds: *windowSeconds,
		Seed:          *seed,
	}); err != nil {
		log.Fatalf("prepare default plan: %v", err)
	}
	log.Printf("default migration plan written to %s", *dataDir)

	server := &http.Server{
		Addr:              *addr,
		Handler:           api.New(orch).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()

	log.Printf("vector migration service listening on http://%s (mock=%s data=%s)", *addr, *mockPath, *dataDir)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatalf("server: %v", err)
	}
}
