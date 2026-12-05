// Command server runs the CSV import approval service. It uses only the Go
// standard library at runtime: net/http for the API and an embedded GBK
// decode table for legacy encodings.
package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"csvimport/internal/httpapi"
	"csvimport/internal/session"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	mockDir := flag.String("mock", "testdata/mock", "local mock CSV directory")
	archiveDir := flag.String("archive", "data/archive", "JSON archive directory")
	flag.Parse()

	manager, err := session.NewManager(*archiveDir, *mockDir)
	if err != nil {
		log.Fatalf("init session manager: %v", err)
	}
	handler := httpapi.New(manager)

	server := &http.Server{
		Addr:              *addr,
		Handler:           withLogging(handler),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("csv import service listening on %s (mock=%s archive=%s)", *addr, *mockDir, *archiveDir)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		log.Printf("%s %s %s", r.Method, r.URL.Path, time.Since(start))
	})
}
