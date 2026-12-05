// Command termsvc runs the versioned terminology mapping service.
// It depends only on the Go 1.24 standard library.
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

	"termsvc/internal/api"
	"termsvc/internal/dictionary"
	"termsvc/internal/recall"
	"termsvc/internal/regional"
	"termsvc/internal/seed"
	"termsvc/internal/store"
)

func main() {
	addr := flag.String("addr", envOr("TERMSVC_ADDR", ":8080"), "HTTP listen address")
	dataDir := flag.String("data", envOr("TERMSVC_DATA", "./data"), "JSON data directory")
	flag.Parse()

	logger := log.New(os.Stdout, "termsvc ", log.LstdFlags|log.Lmsgprefix)

	st := store.New(*dataDir)
	regions, err := regional.LoadProvider(*dataDir)
	if err != nil {
		logger.Printf("regional provider not ready yet: %v", err)
		regions = nil
	}
	engine := recall.NewEngine(regions)
	registry := recall.NewRegistry(st, engine)
	dict := dictionary.NewService(st, registry)

	if err := seed.Load(st, dict); err != nil {
		logger.Fatalf("seed failed: %v", err)
	}

	// Reload regional provider now that the mock file is guaranteed to exist.
	if regions == nil {
		regions, err = regional.LoadProvider(*dataDir)
		if err != nil {
			logger.Fatalf("load regional mock: %v", err)
		}
		engine = recall.NewEngine(regions)
		registry = recall.NewRegistry(st, engine)
		dict = dictionary.NewService(st, registry)
	}

	server := api.NewServer(st, dict, registry, engine, regions, logger)
	httpServer := &http.Server{
		Addr:              *addr,
		Handler:           server.Mux,
		ReadHeaderTimeout: 5 * time.Second,
	}

	go func() {
		logger.Printf("listening on %s (data=%s)", *addr, *dataDir)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatalf("http server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(ctx); err != nil {
		logger.Printf("graceful shutdown failed: %v", err)
	}
	logger.Print("stopped")
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
