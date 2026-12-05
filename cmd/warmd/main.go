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

	"cachewarmer/internal/warmup"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	mockPath := flag.String("mock", "mock/access.json", "local access mock path")
	dataDir := flag.String("data", "data", "JSON artifact directory")
	flag.Parse()

	store, err := warmup.NewStore(*dataDir)
	if err != nil {
		log.Fatal(err)
	}
	handler := warmup.NewHandler(store, *mockPath)
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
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

	log.Printf("cache warm-up service listening on %s (mock=%s data=%s)", *addr, *mockPath, *dataDir)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
