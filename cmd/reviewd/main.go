package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"reviewqueue/internal/dispatch"
	"reviewqueue/internal/httpapi"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	mockDir := flag.String("mock-dir", "mock", "directory containing reviewers.json, tasks.json and workloads.json")
	dataDir := flag.String("data-dir", "data", "directory for atomic JSON audit archive")
	flag.Parse()

	if err := run(*addr, *mockDir, *dataDir); err != nil {
		slog.Error("reviewd stopped", "error", err)
		os.Exit(1)
	}
}

func run(addr, mockDir, dataDir string) error {
	seed, err := dispatch.LoadSeed(mockDir)
	if err != nil {
		return err
	}
	archive, err := dispatch.OpenArchive(filepath.Join(dataDir, "archive.json"))
	if err != nil {
		return err
	}
	service, err := dispatch.NewService(seed, archive)
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:              addr,
		Handler:           httpapi.New(service).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	errorsCh := make(chan error, 1)
	go func() {
		slog.Info("reviewd listening", "addr", addr, "archive", archive.FilePath())
		errorsCh <- server.ListenAndServe()
	}()

	select {
	case err := <-errorsCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return fmt.Errorf("serve HTTP: %w", err)
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			return fmt.Errorf("shutdown HTTP server: %w", err)
		}
		return nil
	}
}
