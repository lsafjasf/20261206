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

	"deprecatedapi/internal/callsnapshot"
	"deprecatedapi/internal/catalog"
	"deprecatedapi/internal/httpapi"
	"deprecatedapi/internal/service"
	"deprecatedapi/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "./data", "directory for state and migration snapshots")
	catalogPath := flag.String("catalog", "./mockdata/repositories.json", "repository version catalog")
	callersPath := flag.String("callers", "./mockdata/callers.json", "validated caller snapshot manifest")
	callSnapshotRoot := flag.String("call-snapshot-root", "./mockdata", "root for caller snapshot files")
	flag.Parse()

	repositoryCatalog, err := catalog.Load(*catalogPath)
	if err != nil {
		log.Fatal(err)
	}
	loader, err := callsnapshot.Load(*callersPath, *callSnapshotRoot)
	if err != nil {
		log.Fatal(err)
	}
	svc := service.New(repositoryCatalog, loader, store.New(*dataDir))
	if err := svc.Bootstrap(); err != nil {
		log.Fatal(err)
	}
	state := svc.State()
	log.Printf("loaded %d repositories, %d validated call snapshots, %d groups, %d reminders",
		len(repositoryCatalog.Repositories()), len(loader.Validations()), len(state.Groups), len(state.Reminders))

	server := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.New(svc),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdownCtx); err != nil {
			log.Printf("shutdown: %v", err)
		}
	}()
	log.Printf("listening on %s", *addr)
	err = server.ListenAndServe()
	if err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
}
