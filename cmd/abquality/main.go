// Command abquality runs the fixed-sample quality experiment service.
//
// Usage:
//
//	abquality -addr :8080 -data ./data
//	abquality -demo -data ./data
//
// The service uses only the Go 1.24 standard library, a local mock for
// downstream latency/anomalies, and JSON files for durable state.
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
	"syscall"
	"time"

	"abquality/internal/experiment"
	"abquality/internal/httpapi"
	"abquality/internal/mock"
	"abquality/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	dataDir := flag.String("data", "./data", "directory for JSON state files")
	demo := flag.Bool("demo", false, "run the built-in end-to-end demonstration and exit")
	flag.Parse()

	repo, err := store.New(*dataDir)
	if err != nil {
		log.Fatalf("store init: %v", err)
	}
	downstream := mock.NewSource("abquality-fixed-seed-v1", 0.03)
	engine := experiment.NewEngine(repo, downstream)

	if *demo {
		if err := runDemo(engine, *dataDir); err != nil {
			log.Fatalf("demo: %v", err)
		}
		return
	}

	srv := &http.Server{
		Addr:              *addr,
		Handler:           httpapi.New(engine).Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}
	go func() {
		log.Printf("abquality listening on %s (data=%s)", *addr, *dataDir)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("http: %v", err)
		}
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		log.Fatalf("shutdown: %v", err)
	}
	log.Print("shutdown complete")
}

func runDemo(engine *experiment.Engine, dataDir string) error {
	fmt.Println("== abquality end-to-end demonstration ==")
	spec := experiment.ExperimentSpec{
		ID:               "demo-exp",
		Description:      "treatment trims latency; multi-metric fixed-sample guard",
		ModelVersion:     "model-2026.12.01",
		ConfigVersion:    "config-7",
		SampleVersion:    "sample-snapshot-42",
		Scenarios:        []string{"homepage", "search", "checkout"},
		AnomalyRateLimit: 0.08,
		Metrics: []experiment.MetricSpec{
			{Name: "latency_ms", Type: experiment.MetricLatency, Primary: true, Alpha: 0.05, Beta: 0.2, MDE: 8, SigmaSD: 30},
			{Name: "error_rate", Type: experiment.MetricErrorRate, Alpha: 0.05, Beta: 0.2, MDE: 0.03},
			{Name: "success_rate", Type: experiment.MetricSuccessRate, Alpha: 0.05, Beta: 0.2, MDE: 0.03},
		},
	}
	st, err := engine.Create(spec)
	if err != nil {
		return err
	}
	maxRequired := 0
	for _, m := range st.Spec.Metrics {
		if m.RequiredPerGroup > maxRequired {
			maxRequired = m.RequiredPerGroup
		}
	}
	fmt.Printf("created experiment %s (epoch %d, max required per group: %d)\n", st.Spec.ID, st.Epoch, maxRequired)

	// 1) Evaluate early: fixed sample not reached, no winner may be declared.
	early, err := engine.Evaluate(spec.ID)
	if err != nil {
		return err
	}
	fmt.Printf("early evaluation -> %s\n", early.Note)

	// 2) Process calls through the local mock until the fixed sample is met.
	scenarios := spec.Scenarios
	failures := 0
	controlN, treatmentN, i := 0, 0, 0
	for controlN < maxRequired || treatmentN < maxRequired {
		if i > maxRequired*4 {
			return fmt.Errorf("could not reach fixed sample after %d calls", i)
		}
		res, err := engine.Ingest(spec.ID, experiment.IngestRequest{
			SubjectID: fmt.Sprintf("subject-%05d", i),
			Caller:    fmt.Sprintf("caller-svc-%d", i%4),
			Scenario:  scenarios[i%len(scenarios)],
		})
		if err != nil {
			return err
		}
		if res.Failure != nil {
			failures++
		} else if res.Observation != nil {
			if res.Observation.Group == experiment.GroupControl {
				controlN++
			} else {
				treatmentN++
			}
		}
		i++
	}
	fmt.Printf("ingestion complete (control=%d treatment=%d); mock failures retained: %d\n",
		controlN, treatmentN, failures)

	// 3) Evaluate at the fixed sample size.
	receipt, err := engine.Evaluate(spec.ID)
	if err != nil {
		return err
	}
	fmt.Printf("fixed-sample evaluation -> status=%s reason=%s winner=%q\n",
		receipt.Status, receipt.StopReason, receipt.DeclaredWinner)
	for _, m := range receipt.Metrics {
		fmt.Printf("  metric %s: n=%d/%d CI=[%.4f, %.4f] verdict=%s\n",
			m.Name, m.ControlN, m.RequiredPerGroup, m.CILower, m.CIUpper, m.Verdict)
	}
	fmt.Printf("affected scenarios recorded: %d; anomaly rate=%.3f (limit %.2f)\n",
		len(receipt.AffectedScenarios), receipt.AnomalyRate, receipt.AnomalyLimit)

	// 4) Rollback: old buckets retire and cannot be reused.
	rb, err := engine.Rollback(spec.ID, "demo rollback: validate bucket invalidation")
	if err != nil {
		return err
	}
	fmt.Printf("rollback -> new epoch %d, retired epochs: %d\n", rb.Epoch, len(rb.Retired))
	if _, err := rb.LookupAssignment("subject-00001"); err != nil {
		fmt.Printf("reusing retired bucket rejected: %v\n", err)
	}

	fmt.Printf("\nJSON artifacts under %s:\n", dataDir)
	for _, dir := range []string{"experiments", "assignments", "stops"} {
		fmt.Printf("  %s/%s\n", dataDir, dir)
	}
	return nil
}
