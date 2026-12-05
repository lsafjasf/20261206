package main

import (
	"flag"
	"io/fs"
	"log"
	"net/http"

	"provd/internal/prov"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	dir := flag.String("data", "data", "store directory for JSON state and reports")
	perm := flag.Uint("perm", 0o600, "file permission (octal) for persisted JSON files")
	flag.Parse()

	st, err := prov.OpenStore(*dir, fs.FileMode(*perm))
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	svc := prov.NewService(st)
	log.Printf("provd listening on %s, data dir %s", *addr, *dir)
	log.Fatal(http.ListenAndServe(*addr, prov.Handler(svc)))
}
