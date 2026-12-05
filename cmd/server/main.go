// Command server starts the review-gate HTTP service with demo data.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"reviewgate/internal/gate"
	"reviewgate/internal/httpapi"
	"reviewgate/internal/seed"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dataDir := flag.String("data", "data", "archive output directory")
	flag.Parse()

	sample := seed.Demo()
	svc := gate.New(gate.Config{
		Rubric:      sample.Rubric,
		Calibration: sample.Calibration,
		Versions:    sample.Versions,
		Samples:     sample.Samples,
		Evaluator:   sample.Evaluator,
	})
	server := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.New(svc, *dataDir).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("reviewgate listening on %s", *addr)
	if err := server.ListenAndServe(); err != nil {
		log.Fatal(err)
	}
}
