package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"actionaudit/internal/httpapi"
	"actionaudit/internal/service"
	"actionaudit/internal/store"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "HTTP listen address")
	dataDir := flag.String("data", "data/out", "directory for persisted JSON state")
	mockPath := flag.String("mock", "data/mock.json", "local mock dataset")
	verifyOnly := flag.Bool("verify", false, "verify mock run numbers and failure records, then exit")
	auditAll := flag.Bool("audit-all", false, "audit every mock run, print summary JSON, then exit")
	printHashes := flag.Bool("plan-hashes", false, "print canonical plan hashes, then exit")
	flag.Parse()

	if *printHashes {
		dataset, err := store.LoadMock(*mockPath)
		if err != nil {
			log.Fatal(err)
		}
		output := map[string]string{}
		for _, plan := range dataset.Plans {
			output[plan.ID] = plan.ComputeHash()
		}
		mustPrint(output)
		return
	}
	if *verifyOnly {
		dataset, err := store.LoadMock(*mockPath)
		if err != nil {
			log.Fatal(err)
		}
		report := store.VerifyMock(dataset)
		mustPrint(report)
		if !report.OK {
			os.Exit(1)
		}
		return
	}

	state, err := store.Open(*dataDir, *mockPath)
	if err != nil {
		log.Fatal(err)
	}
	svc := service.New(state)
	if *auditAll {
		summary, err := svc.AuditAll()
		if err != nil {
			log.Fatal(err)
		}
		mustPrint(map[string]any{
			"summary": summary,
			"audits":  state.Audits(),
		})
		return
	}

	handler := httpapi.NewHandler(state, svc)
	server := &http.Server{
		Addr:              *addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("action audit service listening on %s (data=%s mock=%s)", *addr, *dataDir, *mockPath)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func mustPrint(value any) {
	payload, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(string(payload))
}
