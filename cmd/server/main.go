package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"sync/atomic"
	"syscall"
	"time"

	"reconcile/internal/api"
	"reconcile/internal/domain"
	"reconcile/internal/external"
	"reconcile/internal/recjournal"
	"reconcile/internal/reconcile"
	"reconcile/internal/store"
)

func main() {
	var (
		addr           = flag.String("addr", ":8080", "HTTP listen address")
		dataDir        = flag.String("data", "data", "directory for JSON state files")
		callbackDelay  = flag.Duration("callback-delay", 300*time.Millisecond, "mock callback delay")
		duplicateCount = flag.Int("duplicate-callbacks", 1, "extra duplicate callbacks per task")
		duplicateDelay = flag.Duration("duplicate-delay", 150*time.Millisecond, "delay between duplicate callbacks")
		callbackFail   = flag.Bool("callback-fail", false, "mock delivers failure callbacks")
	)
	flag.Parse()

	if err := run(*addr, *dataDir, *callbackDelay, *duplicateCount, *duplicateDelay, *callbackFail); err != nil {
		log.Fatalf("server stopped: %v", err)
	}
}

func run(addr, dataDir string, callbackDelay time.Duration, duplicateCount int, duplicateDelay time.Duration, callbackFail bool) error {
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return fmt.Errorf("create data dir: %w", err)
	}

	st := store.New(dataDir)
	if err := st.Load(); err != nil {
		return fmt.Errorf("load state: %w", err)
	}

	var counter uint64
	idGen := func(prefix string) string {
		seq := atomic.AddUint64(&counter, 1)
		return fmt.Sprintf("%s-%d-%04d", prefix, time.Now().UnixNano(), seq)
	}

	conflictJournal := recjournal.New[domain.ConflictRecord](dataDir + "/journal")
	compJournal := recjournal.New[domain.CompensationRecord](dataDir + "/journal")
	svc := reconcile.NewService(st, nil, conflictJournal, compJournal, idGen)

	mock := external.NewMockService(external.Config{
		CallbackDelay:  callbackDelay,
		DuplicateDelay: duplicateDelay,
		DuplicateCount: duplicateCount,
		CallbackFail:   callbackFail,
	}, external.HTTPCallbackHandler("http://localhost"+addr+"/internal/callback"))
	svc.SetExternal(mock)

	httpHandler := api.NewHandler(svc)
	httpHandler.SetFailureInjector(mock)
	handler := httpHandler.Router()
	server := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	errCh := make(chan error, 1)
	go func() {
		log.Printf("reconcile service listening on %s (data=%s)", addr, dataDir)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	stopCh := make(chan os.Signal, 1)
	signal.Notify(stopCh, syscall.SIGINT, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case <-stopCh:
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	}
}
