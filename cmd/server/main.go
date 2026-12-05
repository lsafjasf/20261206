package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"claim-timeline/internal/httpapi"
	"claim-timeline/internal/service"
)

func main() {
	address := flag.String("addr", ":8080", "HTTP listen address")
	dataPath := flag.String("data", "data/claims.json", "JSON persistence path")
	flag.Parse()

	serviceAPI, err := service.New(*dataPath, time.Now)
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{
		Addr:              *address,
		Handler:           httpapi.New(serviceAPI),
		ReadHeaderTimeout: 5 * time.Second,
	}
	log.Printf("claim timeline service listening on %s, data=%s", *address, *dataPath)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
