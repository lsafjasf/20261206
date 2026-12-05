package main

import (
	"context"
	"flag"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"attachsvc/internal/attach"
)

const usage = `attachsvc - content-hash stable attachment deduplication service

usage:
  attachsvc demo  [-data DIR] [-run-id ID] [-artifact-dir DIR] [--keep] [--quick]
  attachsvc serve [-addr :8080] [-data DIR] [-mock-delay 200ms]
  attachsvc mock  [-addr 127.0.0.1:18080] [-delay 300ms]
  attachsvc check [-data DIR]
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "demo":
		err = runDemo(os.Args[2:])
	case "serve":
		err = runServe(os.Args[2:])
	case "mock":
		err = runMock(os.Args[2:])
	case "check":
		err = runCheck(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usage)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n\n%s", os.Args[1], usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "attachsvc: %v\n", err)
		os.Exit(1)
	}
}

func runDemo(args []string) error {
	flags := flag.NewFlagSet("demo", flag.ContinueOnError)
	dataDir := flags.String("data", "data", "directory for JSON records and content blobs")
	runID := flags.String("run-id", attach.DefaultDemoRunID, "runtime evidence run id")
	artifactDir := flags.String("artifact-dir", "artifacts", "directory for exported JSON evidence; empty disables export")
	keep := flags.Bool("keep", false, "keep existing data directory instead of resetting it")
	quick := flags.Bool("quick", false, "use shorter mock delays")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if !*keep {
		if err := os.RemoveAll(*dataDir); err != nil {
			return fmt.Errorf("reset data directory: %w", err)
		}
	}
	ctx, stop := signalContext()
	defer stop()
	report, err := attach.RunDemo(ctx, attach.DemoConfig{DataDir: *dataDir, RunID: *runID, Quick: *quick})
	if report != nil {
		fmt.Printf("demo ok=%v attachment=%s copies=%d checks=%d\n", report.OK, report.AttachmentID, len(report.CopyIDs), len(report.Checks))
		for _, check := range report.Checks {
			if !check.Pass {
				fmt.Printf("FAIL %s: %s\n", check.Name, check.Detail)
			}
		}
		fmt.Printf("report: %s\n", filepath.Join(*dataDir, "demo-report.json"))
		if *artifactDir != "" {
			if exportErr := attach.ExportArtifacts(*dataDir, *artifactDir); exportErr != nil {
				return exportErr
			}
			fmt.Printf("artifacts: %s\n", *artifactDir)
		}
	}
	return err
}

func runServe(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := flags.String("addr", ":8080", "HTTP listen address")
	dataDir := flags.String("data", "data", "persistence directory")
	mockDelay := flags.Duration("mock-delay", 200*time.Millisecond, "default local mock upload delay")
	if err := flags.Parse(args); err != nil {
		return err
	}
	store, err := attach.OpenStore(*dataDir)
	if err != nil {
		return err
	}
	mock := attach.NewMockServer(*mockDelay)
	defer mock.Close()
	uploader := attach.NewHTTPUploader(mock.BaseURL())
	service := attach.NewService(store, uploader, "attachsvc-serve", attach.WithReceiptFinder(mock.Gateway))
	server := attach.NewHTTPServer(service)
	fmt.Printf("attachsvc listening on http://%s (data=%s)\n", *addr, *dataDir)
	fmt.Printf("local mock gateway: %s/mock/v1/uploads (delay=%s)\n", mock.BaseURL(), *mockDelay)
	return server.ListenAndServe(*addr)
}

func runMock(args []string) error {
	flags := flag.NewFlagSet("mock", flag.ContinueOnError)
	addr := flags.String("addr", "127.0.0.1:18080", "mock HTTP listen address")
	delay := flags.Duration("delay", 300*time.Millisecond, "simulated upload response delay")
	if err := flags.Parse(args); err != nil {
		return err
	}
	gateway := attach.NewMockGateway(*delay)
	fmt.Printf("mock upload gateway listening on http://%s/mock/v1/uploads (delay=%s)\n", *addr, *delay)
	return http.ListenAndServe(*addr, gateway)
}

func runCheck(args []string) error {
	flags := flag.NewFlagSet("check", flag.ContinueOnError)
	dataDir := flags.String("data", "data", "directory to verify")
	if err := flags.Parse(args); err != nil {
		return err
	}
	return attach.CheckDiskState(*dataDir)
}

func signalContext() (context.Context, context.CancelFunc) {
	return signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
}
