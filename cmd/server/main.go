// Command dedupcluster runs the evaluation-set duplicate-cluster intake
// service: semantic fingerprints + source-relation clustering, language and
// permission variant preservation, versioned JSON persistence and a local
// near-synonym rewrite mock.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"dedupcluster/internal/api"
	"dedupcluster/internal/cluster"
	"dedupcluster/internal/rewrite"
	"dedupcluster/internal/seed"
	"dedupcluster/internal/store"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	dataDir := flag.String("data", "data", "JSON state directory")
	withSeed := flag.Bool("seed", false, "load the built-in fixture on startup")
	flag.Parse()

	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("dedupcluster: ")

	st, err := store.New(*dataDir)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	mock, err := rewrite.New(st)
	if err != nil {
		log.Fatalf("init rewrite mock: %v", err)
	}
	svc, err := cluster.New(st)
	if err != nil {
		log.Fatalf("init cluster service: %v", err)
	}

	if *withSeed {
		seeded, clusters := loadSeed(svc)
		log.Printf("seed fixture applied: %d samples, %d clusters", seeded, clusters)
	}

	handler := api.New(svc, mock).Handler()
	httpSrv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	go func() {
		log.Printf("listening on http://%s (dashboard: http://%s/status, data: %s)", *addr, *addr, *dataDir)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http server: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("shutdown signal received, draining…")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := httpSrv.Shutdown(shutdownCtx); err != nil {
		log.Printf("graceful shutdown failed: %v", err)
	}
	log.Printf("stopped")
}

func loadSeed(svc *cluster.Service) (int, int) {
	reqs := seed.Requests()
	for _, req := range reqs {
		res, err := svc.Ingest(req)
		if err != nil {
			log.Printf("seed %s failed: %v", req.ID, err)
			continue
		}
		if res.Idempotent {
			log.Printf("seed %s already present (idempotent)", req.ID)
		} else {
			log.Printf("seed %s -> %s (%s/%s)", req.ID, res.ClusterID, res.Role, res.Disposition)
		}
	}
	return len(reqs), len(svc.ListClusters())
}
