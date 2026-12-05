// Command provtrace runs the provenance-aware tool service, the end-to-end
// demo or the independent state check.
package main

import (
	"fmt"
	"os"
)

const usage = `provtrace - tool-result provenance service

usage:
  provtrace demo  [data-dir]      run the full scenario and verify state
  provtrace check [data-dir]      re-verify the persisted demo state
  provtrace serve [data-dir]      start the HTTP service (default :8080)
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	dataDir := ".data"
	if len(os.Args) >= 3 {
		dataDir = os.Args[2]
	}

	var err error
	switch os.Args[1] {
	case "demo":
		err = runDemo(dataDir)
	case "check":
		err = runCheck(dataDir)
	case "serve":
		err = runServe(dataDir)
	default:
		fmt.Fprint(os.Stderr, usage)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "provtrace: %v\n", err)
		os.Exit(1)
	}
}
