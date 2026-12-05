// Command server runs the version-switching service.
package main

import (
	"flag"
	"log"
	"net/http"

	"vswitch"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "listen address")
	data := flag.String("data", "data", "data directory for batch/report JSON files")
	flag.Parse()

	reg, err := vswitch.NewRegistry(vswitch.DefaultVersions())
	if err != nil {
		log.Fatal(err)
	}
	store, err := vswitch.NewStore(*data)
	if err != nil {
		log.Fatal(err)
	}
	engine := vswitch.NewEngine(reg, store)
	mock := vswitch.NewMockProvider(vswitch.DefaultVersions())

	log.Printf("vswitch listening on %s (data: %s)", *addr, *data)
	log.Fatal(http.ListenAndServe(*addr, vswitch.NewServer(engine, mock, store)))
}
