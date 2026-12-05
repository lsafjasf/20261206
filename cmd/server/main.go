package main

import (
	"flag"
	"log"
	"os"

	"regionpolicy/internal/archive"
	"regionpolicy/internal/engine"
	"regionpolicy/internal/httpapi"
	"regionpolicy/internal/mock"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:28097", "监听地址")
	dataDir := flag.String("data", "data", "归档与状态目录（快照/冲突/失效/政策状态）")
	mockPath := flag.String("mock", "mockdata/policies.json", "本地 mock 政策 JSON 路径")
	flag.Parse()

	logger := log.New(os.Stdout, "", log.LstdFlags)
	policy, err := mock.LoadPolicy(*mockPath)
	if err != nil {
		logger.Fatalf("加载本地 mock 政策失败: %v", err)
	}
	store, err := archive.Open(*dataDir)
	if err != nil {
		logger.Fatalf("打开 JSON 归档目录失败: %v", err)
	}
	if saved, exists, err := store.LoadPolicyState(); err != nil {
		logger.Fatalf("读取持久化政策状态失败: %v", err)
	} else if exists {
		policy = saved
		logger.Printf("已恢复持久化政策状态：%s（%d 个版本）", policy.ID, len(policy.Versions))
	}
	logger.Printf("使用本地 mock 政策：%s（%d 个版本，来源 %s）", policy.ID, len(policy.Versions), *mockPath)

	service := engine.New(policy, store)
	if err := service.Bootstrap(); err != nil {
		logger.Fatalf("初始化冲突归档失败: %v", err)
	}
	server := httpapi.New(service, logger)
	if err := server.ListenAndServe(*addr); err != nil && err.Error() != "http: Server closed" {
		logger.Fatalf("服务退出: %v", err)
	}
}
