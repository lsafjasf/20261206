// Command batchsvc runs the batch-call acceptance service together with a
// local mock tool endpoint for reproducing duplicate, out-of-order and
// delayed responses.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"batchsvc/internal/batch"
	"batchsvc/internal/mock"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "service listen address")
	mockAddr := flag.String("mock-addr", "127.0.0.1:8081", "mock tool listen address")
	dataDir := flag.String("data", "data", "directory for JSON checkpoints/evidence")
	callTimeout := flag.Duration("call-timeout", 150*time.Millisecond, "per-call timeout")
	slowDelay := flag.Duration("mock-slow-delay", 500*time.Millisecond, "mock delay for slow-* keys")
	flag.Parse()

	m := mock.New()
	m.SlowDelay = *slowDelay
	go func() {
		log.Printf("mock tool endpoint on %s (ok-*/reject-*/slow-*/dup-*/flake-*)", *mockAddr)
		log.Fatal(http.ListenAndServe(*mockAddr, m))
	}()

	orch := batch.NewOrchestrator(batch.NewStore(*dataDir), "http://"+*mockAddr)
	orch.CallTimeout = *callTimeout

	log.Printf("batch acceptance service on %s, data dir %s", *addr, *dataDir)
	log.Fatal(http.ListenAndServe(*addr, batch.Handler(orch)))
}
