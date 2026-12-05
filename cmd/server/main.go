package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"example.com/subagent-handoff/internal/handoff"
)

func main() {
	addr := flag.String("addr", envOr("HANDOFF_ADDR", ":8080"), "HTTP listen address")
	dataPath := flag.String("data", envOr("HANDOFF_DATA", "data/handoffs.json"), "JSON persistence path")
	flag.Parse()

	store, err := handoff.NewStore(*dataPath)
	if err != nil {
		slog.Error("open handoff store", "path", *dataPath, "error", err)
		os.Exit(1)
	}
	service := handoff.NewService(store)
	server := &http.Server{
		Addr:              *addr,
		Handler:           handoff.NewHandler(service),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	slog.Info("handoff service listening", "addr", *addr, "data", *dataPath)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		slog.Error("serve handoff API", "error", err)
		os.Exit(1)
	}
}

func envOr(name, fallback string) string {
	if value := os.Getenv(name); value != "" {
		return value
	}
	return fallback
}
