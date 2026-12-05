// Command annotator runs the PDF annotation relocation service using
// only the Go 1.24 standard library and deterministic local mock data.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"github.com/lsafjasf/20261206/internal/auth"
	"github.com/lsafjasf/20261206/internal/mock"
	"github.com/lsafjasf/20261206/internal/relocate"
	"github.com/lsafjasf/20261206/internal/server"
	"github.com/lsafjasf/20261206/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	batchDir := flag.String("batch-dir", "data/batches", "directory for batch JSON files")
	flag.Parse()

	doc := mock.NewDocument()
	versions := mock.NewVersions()
	annotations := mock.NewAnnotations()

	st, err := store.New(*batchDir, doc, versions, annotations)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	engine := relocate.NewEngine(versions)
	directory := auth.NewDirectory(doc)
	handler := server.New(st, engine, directory)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("annotation relocation service listening on %s (batches: %s)", *addr, *batchDir)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server error: %v", err)
	}
}
