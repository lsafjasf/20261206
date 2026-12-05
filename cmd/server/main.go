package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"paraphrase/internal/app"
)

func main() {
	address := flag.String("addr", defaultAddress(), "HTTP listen address")
	dataDir := flag.String("data", envOrDefault("DATA_DIR", "data"), "JSON state directory")
	flag.Parse()

	store, err := app.NewStore(*dataDir)
	if err != nil {
		log.Fatalf("initialize store: %v", err)
	}
	service := app.NewService(store)
	handler := app.NewAPI(service, app.EmbeddedWeb())
	server := &http.Server{
		Addr:              *address,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go func() {
		log.Printf("Paraphrase Guard listening on http://%s (data: %s)", printableAddress(*address), *dataDir)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("serve: %v", err)
		}
	}()

	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := server.Shutdown(shutdown); err != nil {
		log.Printf("shutdown: %v", err)
	}
}

func defaultAddress() string {
	if address := os.Getenv("ADDR"); address != "" {
		return address
	}
	if port := os.Getenv("PORT"); port != "" {
		return ":" + port
	}
	return ":8080"
}

func envOrDefault(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func printableAddress(address string) string {
	if len(address) > 0 && address[0] == ':' {
		return fmt.Sprintf("localhost%s", address)
	}
	return address
}
