// Command datasentinel runs the evaluation-data provenance and
// near-duplicate contamination service.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"datasentinel/internal/domain"
	"datasentinel/internal/httpapi"
	"datasentinel/internal/service"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "./data", "directory for exported JSON files")
	flag.Parse()

	base := time.Date(2026, 12, 6, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time {
		base = base.Add(time.Second)
		return base
	}

	svc := service.New(*dataDir, clock)
	seed(svc)

	srv := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.NewServer(svc).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("datasentinel listening on %s (exports in %s)", *addr, *dataDir)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

// seed loads a realistic mixed-origin dataset so the service demonstrates
// fingerprints, clusters, leak paths and mock copies out of the box.
func seed(svc *service.Service) {
	trainingText := "The quick brown fox jumps over the lazy dog while the morning sun rises."

	svc.Store.AddBenchmark(&domain.Benchmark{
		ID: "bench-online-01", Name: "Online QA Benchmark",
		SampleIDs:    []string{"s-online-1", "s-online-2", "s-rewrite-1", "s-translation-1"},
		NotifyEmails: []string{"bench-owner@example.test"},
	})

	if _, _, err := svc.Ingest(service.IngestRequest{
		ID: "s-train-1", Content: trainingText, Origin: domain.OriginTraining,
		SourceRef: "train-batch-7#row12", Language: "en",
	}); err != nil {
		log.Fatal(err)
	}

	// Near-duplicate online copy (light paraphrase) of the training record.
	if _, _, err := svc.Ingest(service.IngestRequest{
		ID:      "s-online-1",
		Content: "The rapid chestnut vixen leaps across the sluggish hound while the morning sun rises.",
		Origin:  domain.OriginOnline, SourceRef: "qa-stream#1001", Language: "en",
		BenchmarkID: "bench-online-01",
	}); err != nil {
		log.Fatal(err)
	}

	// A second online question on an unrelated topic forms its own cluster.
	if _, _, err := svc.Ingest(service.IngestRequest{
		ID:      "s-online-2",
		Content: "How do I configure DNS records for a newly registered domain name?",
		Origin:  domain.OriginOnline, SourceRef: "qa-stream#1002", Language: "en",
		BenchmarkID: "bench-online-01",
	}); err != nil {
		log.Fatal(err)
	}

	if _, _, _, err := svc.GenerateMockCopy(service.MockCopyRequest{
		ParentID: "s-train-1", NewID: "s-rewrite-1",
		Kind: domain.RelationRewrite, Language: "en", BenchmarkID: "bench-online-01",
	}); err != nil {
		log.Fatal(err)
	}

	if _, _, _, err := svc.GenerateMockCopy(service.MockCopyRequest{
		ParentID: "s-train-1", NewID: "s-translation-1",
		Kind: domain.RelationTranslate, Language: "fr", BenchmarkID: "bench-online-01",
	}); err != nil {
		log.Fatal(err)
	}

	log.Printf("seeded %d samples and %d clusters",
		len(svc.Store.ListSamples()), len(svc.Store.ListClusters()))
}
