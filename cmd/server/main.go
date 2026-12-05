package main

import (
	"flag"
	"log"
	"net/http"
	"time"

	"incidentkb/internal/httpapi"
	"incidentkb/internal/incident"
	"incidentkb/internal/store"
)

func main() {
	addr := flag.String("addr", ":8080", "HTTP 监听地址")
	dataDir := flag.String("data-dir", "data", "运行期 JSON 数据目录")
	casesFile := flag.String("cases", "data/mock_cases.json", "本地 mock 案例库路径")
	flag.Parse()

	fs := store.NewFileStore(*dataDir, *casesFile)
	engine := incident.NewEngine()

	// 启动时恢复历史误匹配标记，保持跨进程降权。
	if flags, err := fs.ListMismatches(); err == nil {
		for _, f := range flags {
			engine.MarkMismatch(f.CaseID)
		}
	}

	svc := incident.NewService(fs, engine)
	handler := httpapi.New(svc)

	server := &http.Server{
		Addr:              *addr,
		Handler:           handler.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	log.Printf("事故知识检索服务监听 %s，案例库 %s", *addr, *casesFile)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("服务退出: %v", err)
	}
}
