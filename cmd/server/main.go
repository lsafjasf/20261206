// Command server runs the runtime capability guard service.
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

	"runtimeguard/internal/guard"
	"runtimeguard/internal/httpapi"
	"runtimeguard/internal/mock"
	"runtimeguard/internal/store"
)

func main() {
	var (
		addr     = flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
		dataDir  = flag.String("data", "./data", "JSON persistence directory")
		scanFreq = flag.Duration("scan", 2*time.Second, "capability comparison interval")
	)
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	provider, err := mock.New(*dataDir)
	if err != nil {
		logger.Error("open local mock", "error", err)
		os.Exit(1)
	}
	storage, err := store.New(*dataDir)
	if err != nil {
		logger.Error("open JSON store", "error", err)
		os.Exit(1)
	}
	engine, err := guard.NewEngine(provider, storage)
	if err != nil {
		logger.Error("initialize guard engine", "error", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go engine.StartScanner(ctx, *scanFreq)

	server := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.New(engine, provider, logger).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}()

	logger.Info("runtimeguard listening", "addr", *addr, "data", *dataDir,
		"baseline", engine.CapabilityView().Baseline.ID)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		logger.Error("serve", "error", err)
		os.Exit(1)
	}
}
