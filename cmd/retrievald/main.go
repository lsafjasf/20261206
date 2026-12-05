// Command retrievald runs the versioned retrieval-plan control service.
// It uses only the Go 1.24 standard library.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"retrievalplan/internal/httpapi"
	"retrievalplan/internal/mock"
	"retrievalplan/internal/plan"
	"retrievalplan/internal/store"
)

func main() {
	addr := flag.String("addr", envOr("RETRIEVAL_ADDR", ":8080"), "HTTP listen address")
	dataDir := flag.String("data", envOr("RETRIEVAL_DATA", "./data"), "JSON data directory")
	mockSize := flag.Int("mock-size", envIntOr("RETRIEVAL_MOCK_SIZE", 2500), "local mock record count")
	flag.Parse()

	logger := log.New(os.Stdout, "retrievald ", log.LstdFlags|log.Lmsgprefix)
	st := store.New(*dataDir)
	if err := st.Init(); err != nil {
		logger.Fatalf("initialize storage: %v", err)
	}
	provider := mock.New(*mockSize)
	service := plan.New(st, provider)
	handler := httpapi.New(service, provider, logger)

	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		logger.Printf("listening on %s (data=%s, dataset=%s)", *addr, *dataDir, provider.DatasetVersion())
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Fatalf("http server: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		logger.Printf("graceful shutdown failed: %v", err)
	}
	logger.Print("stopped")
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envIntOr(key string, fallback int) int {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.Atoi(value)
	if err != nil {
		return fallback
	}
	return parsed
}
