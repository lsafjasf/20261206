// Command server runs the boundary-sample service.
package main

import (
	"flag"
	"log"
	"net/http"

	"boundarysvc/internal/api"
	"boundarysvc/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dir := flag.String("data", "data", "data directory for JSON files")
	flag.Parse()

	st, err := store.Open(*dir)
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	log.Printf("serving on %s (data: %s, dataset version %d)", *addr, *dir, st.Version())
	log.Fatal(http.ListenAndServe(*addr, api.New(st)))
}
