package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"citationrepair/internal/mockdata"
	"citationrepair/internal/mockserver"
	"citationrepair/internal/repair"
)

func main() {
	port := flag.Int("port", 46241, "local mock server port")
	out := flag.String("out", "artifacts/citation-repair.json", "delivery JSON path")
	uid := flag.String("uid", "4-0051", "task uid")
	batchID := flag.String("batch", "batch-1796499757390776410", "batch id")
	flag.Parse()

	base := fmt.Sprintf("http://127.0.0.1:%d", *port)
	now := func() time.Time { return time.Now() }

	server := mockserver.New(base)
	chosenPort, err := startWithFallback(server, *port)
	if err != nil {
		fmt.Fprintf(os.Stderr, "start mock server: %v\n", err)
		os.Exit(1)
	}
	base = fmt.Sprintf("http://127.0.0.1:%d", chosenPort)
	defer server.Close()

	if err := waitForHealth(base+"/health", 10*time.Second); err != nil {
		fmt.Fprintf(os.Stderr, "mock server unhealthy: %v\n", err)
		os.Exit(1)
	}

	answers := mockdata.SeedAnswers(base)
	sources := mockdata.Sources(base)
	engine := repair.NewEngine(base, sources, now)
	doc := engine.Process(*uid, *batchID, answers)

	if err := writeJSON(*out, doc); err != nil {
		fmt.Fprintf(os.Stderr, "write delivery: %v\n", err)
		os.Exit(1)
	}

	fmt.Printf("delivery written to %s\n", *out)
	fmt.Printf("summary: %+v\n", doc.Summary)
}

// startWithFallback tries the preferred port, then ephemeral alternatives.
func startWithFallback(server *mockserver.Server, preferred int) (int, error) {
	for _, candidate := range append([]int{preferred}, 46242, 46243, 0) {
		addr := fmt.Sprintf("127.0.0.1:%d", candidate)
		if err := server.Start(addr); err != nil {
			continue
		}
		if candidate != 0 {
			return candidate, nil
		}
		return server.BoundPort(), nil
	}
	return 0, fmt.Errorf("no free port available")
}

func waitForHealth(url string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	client := &http.Client{Timeout: time.Second}
	for time.Now().Before(deadline) {
		resp, err := client.Get(url)
		if err == nil {
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return nil
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	return fmt.Errorf("health endpoint not ready within %s", timeout)
}

func writeJSON(path string, doc any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	return os.WriteFile(path, data, 0o644)
}
