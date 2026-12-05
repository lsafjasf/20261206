// Command ocrsvc runs the OCR uncertainty propagation service.
package main

import (
	"flag"
	"log"
	"net/http"

	"ocrsvc/internal/ocr"
	"ocrsvc/internal/server"
	"ocrsvc/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	outbox := flag.String("outbox", "outbox", "directory for delivered JSON files")
	flag.Parse()

	engine, err := ocr.NewMock("v1")
	if err != nil {
		log.Fatal(err)
	}
	upgrade, err := ocr.NewMock("v2")
	if err != nil {
		log.Fatal(err)
	}
	srv := server.New(store.New(*outbox), engine, upgrade)
	log.Printf("ocrsvc listening on %s (engine %s, outbox %s)", *addr, engine.Version(), *outbox)
	log.Fatal(http.ListenAndServe(*addr, srv))
}
