// Command riskguard-server runs the paraphrase-stability evaluation service.
//
// In normal mode it serves the HTTP API. With -demo it executes one
// end-to-end pipeline (mock generation, dual-policy evaluation, retention
// and JSON snapshots), prints the report and exits, which is convenient for
// local verification without a long-running process.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"net/http"

	"riskguard/internal/pipeline"
	"riskguard/internal/server"
	"riskguard/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP listen address")
	snapshotDir := flag.String("snapshots", "snapshots", "directory for JSON batch snapshots")
	demo := flag.Bool("demo", false, "run one end-to-end pipeline and exit")
	seed := flag.Int64("seed", 42, "mock generation seed")
	variants := flag.Int("variants", 4, "paraphrase variants per group")
	adversary := flag.Bool("adversary", true, "include intentionally unstable adversarial groups")
	flag.Parse()

	archive := store.New()
	runner := pipeline.NewRunner(archive)

	if *demo {
		report, err := runner.Run(pipeline.Config{
			Seed:             *seed,
			VariantsPerGroup: *variants,
			IncludeAdversary: *adversary,
			SnapshotDir:      *snapshotDir,
		})
		if err != nil {
			log.Fatalf("demo run failed: %v", err)
		}
		payload, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			log.Fatalf("marshal report: %v", err)
		}
		fmt.Println(string(payload))
		return
	}

	httpServer := server.New(archive, runner)
	log.Printf("riskguard listening on %s", *addr)
	if err := http.ListenAndServe(*addr, httpServer.Handler()); err != nil {
		log.Fatalf("http server: %v", err)
	}
}
