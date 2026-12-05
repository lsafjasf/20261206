package main

import (
	"log"
	"net/http"
	"os"

	"tooltrace/internal/app"
	"tooltrace/internal/httpapi"
)

func runServe(dataDir string) error {
	paths := app.ResolvePaths(dataDir)
	svc, _, err := app.Build(paths, maxCacheItems)
	if err != nil {
		return err
	}
	handler := httpapi.New(svc)
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	log.Printf("provtrace listening on %s (data=%s)", addr, dataDir)
	return http.ListenAndServe(addr, handler.Routes())
}
