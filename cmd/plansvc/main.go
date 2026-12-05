package main

import (
	"flag"
	"log"
	"net/http"

	"plansvc/internal/replan"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:8080", "监听地址")
	dataDir := flag.String("data", "data", "JSON 数据目录")
	mock := flag.Bool("mock", false, "启动前写入本地冲突计划样例（v1/v2 + 锁定 + 快照 + 迟到证据）")
	flag.Parse()

	store, err := replan.OpenStore(*dataDir)
	if err != nil {
		log.Fatalf("打开数据目录失败: %v", err)
	}
	authz, err := replan.OpenPermissionStore(*dataDir)
	if err != nil {
		log.Fatalf("打开权限快照失败: %v", err)
	}
	engine := replan.NewEngine(store, authz, replan.NewMockGateway())
	server := replan.NewServer(engine)

	if *mock {
		if err := replan.SeedMock(store, authz); err != nil {
			log.Fatalf("写入 mock 样例失败: %v", err)
		}
	}

	log.Printf("plansvc 监听 %s，数据目录 %s（Go 1.24 纯标准库）", *addr, *dataDir)
	log.Printf("演示冲突对账：curl -X POST http://%s/mock/scenario", *addr)
	if err := http.ListenAndServe(*addr, server.Handler()); err != nil {
		log.Fatal(err)
	}
}
