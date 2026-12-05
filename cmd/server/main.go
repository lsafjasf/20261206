// Command server runs the design-spec retrieval HTTP service using only the
// Go 1.24 standard library (net/http).
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"designspec/internal/api"
	"designspec/internal/dataset"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	artifactDir := flag.String("artifacts", "artifacts", "directory for POST /api/v1/snapshots/build output")
	flag.Parse()

	ds, err := dataset.Load()
	if err != nil {
		log.Fatalf("load mock dataset: %v", err)
	}
	srv := &http.Server{
		Addr:              *addr,
		Handler:           api.New(ds, *artifactDir).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	go func() {
		log.Printf("designspec retrieval service listening on %s (components=%d evidence=%d)", *addr, len(ds.Components), len(ds.Evidence))
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("server error: %v", err)
		}
	}()
	<-stop
	log.Printf("shutting down")
}
