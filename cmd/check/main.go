// Command check reloads the JSON artifacts in -data and runs the independent
// invariant verifier, writing check-report.json and exiting non-zero when
// any check fails.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"vectormigrate/internal/migrate"
	"vectormigrate/internal/store"
	"vectormigrate/internal/verify"
)

func main() {
	dataDir := flag.String("data", "data", "JSON artifact directory")
	mockPath := flag.String("mock", "mock/vectors.json", "local vector mock path")
	flag.Parse()

	report := verify.Verify(*dataDir, *mockPath)
	if err := store.WriteJSON(filepath.Join(*dataDir, migrate.ArtifactCheckReport), report); err != nil {
		fmt.Fprintf(os.Stderr, "write check report: %v\n", err)
		os.Exit(2)
	}
	encoded, _ := json.MarshalIndent(report, "", "  ")
	fmt.Println(string(encoded))
	if !report.OK {
		os.Exit(1)
	}
}
