// 命令 server 启动待确认问题 JSON HTTP 服务。
package main

import (
	"log"
	"net/http"
	"os"

	"pendingq/internal/httpapi"
	"pendingq/internal/service"
	"pendingq/internal/store"
)

func main() {
	dataDir := os.Getenv("PENDINGQ_DATA_DIR")
	if dataDir == "" {
		dataDir = "./data"
	}
	addr := os.Getenv("PENDINGQ_ADDR")
	if addr == "" {
		addr = ":8080"
	}
	st, err := store.New(dataDir)
	if err != nil {
		log.Fatalf("init store: %v", err)
	}
	svc, err := service.New(st, nil)
	if err != nil {
		log.Fatalf("init service: %v", err)
	}
	server := &http.Server{Addr: addr, Handler: httpapi.New(svc).Handler()}
	log.Printf("pendingq listening on %s, data dir %s", addr, dataDir)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("server: %v", err)
	}
}
