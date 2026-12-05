// Command snapshot runs the full design-spec retrieval/validation/recheck
// pipeline and writes traceable JSON artifacts plus the sealed JSON snapshot
// under artifacts/.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"designspec/internal/dataset"
	"designspec/internal/domain"
	"designspec/internal/pipeline"
)

func main() {
	asOfFlag := flag.String("as-of", "", "as-of date YYYY-MM-DD (default: today local)")
	outDir := flag.String("out", "artifacts", "artifact output directory")
	switchComponent := flag.String("switch-component", pipeline.DefaultSwitch.ComponentID, "component id for the version-switch recheck")
	fromVersion := flag.String("from", pipeline.DefaultSwitch.FromVersion, "old pinned version")
	toVersion := flag.String("to", pipeline.DefaultSwitch.ToVersion, "new target version")
	flag.Parse()

	asOf, err := domain.ParseDate(*asOfFlag)
	if err != nil {
		fmt.Fprintln(os.Stderr, "invalid --as-of:", err)
		os.Exit(2)
	}
	ds, err := dataset.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "load mock dataset:", err)
		os.Exit(1)
	}

	started := time.Now()
	out, err := pipeline.Run(ds, pipeline.Options{
		AsOf: asOf, GeneratedAt: started, ArtifactDir: *outDir, WriteTrace: true,
		Switch: pipeline.SwitchPair{ComponentID: *switchComponent, FromVersion: *fromVersion, ToVersion: *toVersion},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "pipeline failed:", err)
		os.Exit(1)
	}

	fmt.Println("== design-spec snapshot pipeline ==")
	fmt.Printf("as-of:            %s\n", out.Document.AsOf)
	fmt.Printf("scenarios:        %d\n", len(out.Suite.Scenarios))
	fmt.Printf("draft refs:        %d (valid=%d warnings=%d invalid=%d)\n",
		out.Validation.Drafts.TotalReferences, out.Validation.Drafts.Valid,
		out.Validation.Drafts.WithWarnings, out.Validation.Drafts.Invalid)
	fmt.Printf("version snapshots: %d (valid=%d invalid=%d)\n",
		out.Validation.VersionSnapshots.Total, out.Validation.VersionSnapshots.Valid,
		out.Validation.VersionSnapshots.Invalid)
	fmt.Printf("recheck pages:     required=%d on-target=%d other=%d check-items=%d\n",
		out.Recheck.Summary.RecheckRequired, out.Recheck.Summary.AlreadyOnTarget,
		out.Recheck.Summary.OtherVersion, out.Recheck.Summary.TotalCheckItems)
	fmt.Printf("snapshot:          %s\n", out.SnapshotRec.Path)
	fmt.Printf("snapshot sha256:   %s\n", out.SnapshotRec.SHA256)
	fmt.Printf("sidecar:           %s\n", out.SidecarPath)
	fmt.Printf("trace jsonl:       %s\n", out.TracePath)
	fmt.Printf("document digest:   %s\n", out.Document.Digest)
}
