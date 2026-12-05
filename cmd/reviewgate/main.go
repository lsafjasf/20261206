// Command reviewgate runs the prompt-version shadow gate.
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

	"reviewgate/internal/demo"
	"reviewgate/internal/gate"
	"reviewgate/internal/httpapi"
	"reviewgate/internal/seed"
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "demo":
		err = runDemo(os.Args[2:])
	case "serve":
		err = runServe(os.Args[2:])
	case "help", "-h", "--help":
		usage()
	default:
		err = fmt.Errorf("unknown command %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "reviewgate:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  reviewgate demo [-out artifacts] [-actor name] [-role owner|admin|reviewer|auditor|viewer] [-at RFC3339]
  reviewgate serve [-addr 127.0.0.1:8080] [-data data]`)
}

func runDemo(args []string) error {
	fs := flag.NewFlagSet("demo", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	out := fs.String("out", "artifacts", "output directory")
	actor := fs.String("actor", "demo-local-mock", "archive actor")
	role := fs.String("role", "owner", "archive permission role")
	atText := fs.String("at", "", "fixed RFC3339 clock for reproducible runs")
	if err := fs.Parse(args); err != nil {
		return err
	}
	var at time.Time
	if *atText != "" {
		parsed, err := time.Parse(time.RFC3339, *atText)
		if err != nil {
			return fmt.Errorf("parse -at: %w", err)
		}
		at = parsed
	}
	result, err := demo.Run(demo.Options{OutDir: *out, Actor: *actor, Role: *role, At: at})
	if err != nil {
		return err
	}
	summary := result.Run.Summary
	fmt.Printf("shadow run %s (%s -> %s)\n", result.Run.ID, result.Run.BaseVersionID, result.Run.CandidateVersionID)
	fmt.Printf("samples=%d affected=%d unchanged=%d explained=%d unexplained=%d reviews=%d\n",
		summary.SamplesEvaluated, summary.AffectedSamples, summary.Unchanged,
		summary.ExplainedFlips, summary.UnexplainedFlips, summary.ReviewsCreated)
	fmt.Printf("archive=%s mode=%s\n", result.Paths.Archive, result.Access.FileMode)
	fmt.Printf("artifacts: %s, %s, %s, %s, %s\n",
		result.Paths.ShadowRun, result.Paths.Receipts, result.Paths.ReviewQueue,
		result.Paths.Events, result.Paths.Archive)
	return nil
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	addr := fs.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dataDir := fs.String("data", "data", "archive output directory")
	if err := fs.Parse(args); err != nil {
		return err
	}
	sample := seed.Demo()
	svc := gate.New(gate.Config{
		Rubric:      sample.Rubric,
		Calibration: sample.Calibration,
		Versions:    sample.Versions,
		Samples:     sample.Samples,
		Evaluator:   sample.Evaluator,
	})
	handler := httpapi.New(svc, *dataDir).Handler()
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()

	log.Printf("reviewgate listening on %s", *addr)
	err := server.ListenAndServe()
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}
