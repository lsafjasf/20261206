// budgetd 是预算守卫 HTTP 服务：仅依赖 Go 1.24 标准库。
//
// 用法：
//
//	go run ./cmd/budgetd -addr 127.0.0.1:8080 -data ./data
//
// 也支持 LISTEN_ADDR / DATA_DIR 环境变量。
package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"budgetguard/internal/api"
	"budgetguard/internal/budget"
	"budgetguard/internal/mocktool"
)

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func main() {
	addr := envOr("LISTEN_ADDR", "127.0.0.1:8080")
	dataDir := envOr("DATA_DIR", "data")
	slowLatency := 120 * time.Millisecond

	flag.StringVar(&addr, "addr", addr, "HTTP 监听地址")
	flag.StringVar(&dataDir, "data", dataDir, "JSON 制品数据目录")
	flag.DurationVar(&slowLatency, "slow-latency", slowLatency, "mock.slow_echo 的模拟延迟")
	flag.Parse()

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(logger)

	store, err := budget.NewStore(dataDir)
	if err != nil {
		logger.Error("init store failed", "err", err)
		os.Exit(1)
	}
	mockProvider := mocktool.New(mocktool.Config{SlowLatency: slowLatency})
	guard := budget.NewGuard(store, mockProvider)
	handler := api.NewServer(guard, mockProvider, logger)

	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 10 * time.Second,
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("budgetguard 服务启动",
			"addr", addr, "dataDir", dataDir,
			"slowLatency", slowLatency.String(),
			"endpoints", "/api/v1/tasks",
		)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	stopCtx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	select {
	case err := <-serverErr:
		logger.Error("http server failed", "err", err)
		os.Exit(1)
	case <-stopCtx.Done():
		logger.Info("收到退出信号，开始优雅关停")
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		logger.Error("graceful shutdown failed", "err", err)
		os.Exit(1)
	}
	logger.Info("已关停")
}
