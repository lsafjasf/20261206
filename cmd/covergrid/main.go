// Command covergrid 启动多维评测覆盖矩阵服务。
package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"covergrid/internal/delivery"
	"covergrid/internal/domain"
	"covergrid/internal/httpapi"
	"covergrid/internal/service"
	"covergrid/internal/store"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "demo" {
		runDemo()
		return
	}
	runServe()
}

func runServe() {
	fs := flag.NewFlagSet("covergrid", flag.ExitOnError)
	addr := fs.String("addr", envOr("COVERGRID_ADDR", ":8080"), "HTTP listen address")
	dataDir := fs.String("data-dir", envOr("COVERGRID_DATA_DIR", filepath.Join("data", "covergrid")), "state and artifact directory")
	_ = fs.Parse(os.Args[1:])

	svc, closeFn, err := buildService(*dataDir)
	if err != nil {
		log.Fatalf("init service: %v", err)
	}
	defer closeFn()

	log.Printf("covergrid listening on %s, data dir %s", *addr, *dataDir)
	server := &http.Server{Addr: *addr, Handler: httpapi.New(svc)}
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatalf("http server: %v", err)
	}
}

func runDemo() {
	dir := envOr("COVERGRID_DATA_DIR", filepath.Join("data", "covergrid-demo"))
	svc, closeFn, err := buildService(dir)
	if err != nil {
		log.Fatalf("init demo service: %v", err)
	}
	defer closeFn()

	log.Printf("demo: 在 %s 连续生成 3 轮分层候选样本", dir)
	var lastRun string
	for i := 0; i < 3; i++ {
		snap, run, err := svc.IngestRun()
		if err != nil {
			log.Fatalf("ingest run: %v", err)
		}
		lastRun = run.RunID
		log.Printf("demo: %s 候选 %d 条，有效 %d 条，缺口单元格 %d/%d（长期 %d，空缺口 %d）",
			run.RunID, snap.Totals.TotalCandidates, snap.Totals.TotalEffective,
			snap.Totals.GapCells, snap.Totals.Cells,
			snap.Totals.ChronicGapCells, snap.Totals.EmptyCells)
	}

	plan, err := svc.BuildPlan(lastRun)
	if err != nil {
		log.Fatalf("build plan: %v", err)
	}
	log.Printf("demo: 下一轮 %s 计划补样 %d 条，覆盖 %d 个缺口单元格",
		plan.NextRunID, plan.TotalToSample, len(plan.Tasks))

	for _, kind := range []domain.ArtifactKind{
		domain.ArtifactSnapshot, domain.ArtifactSources, domain.ArtifactPlan,
	} {
		rec, err := svc.DeliverArtifact(delivery.RoleOwner, lastRun, kind)
		if err != nil {
			log.Printf("demo: 投递 %s 失败: %v", kind, err)
			continue
		}
		log.Printf("demo: 已投递 %s -> %s (%s, %d bytes)", kind, rec.Path, rec.FileMode, rec.Bytes)
	}

	denied, err := svc.DeliverArtifact(delivery.RoleReader, lastRun, domain.ArtifactSnapshot)
	if err != nil {
		log.Printf("demo: 权限校验符合预期，reader 被拒绝：%s", denied.Reason)
	}
	log.Printf("demo: 完成，HTTP 接口可用 `covergrid -data-dir %s` 启动后查询", dir)
}

func buildService(dataDir string) (*service.Service, func(), error) {
	st, err := store.New(filepath.Join(dataDir, "state"))
	if err != nil {
		return nil, nil, err
	}
	deliverer, err := delivery.New(filepath.Join(dataDir, "artifacts"))
	if err != nil {
		return nil, nil, err
	}
	baseTime := time.Date(2026, 1, 6, 8, 0, 0, 0, time.UTC)
	svc := service.New(st, deliverer, baseTime)
	return svc, func() { _ = deliverer.Close() }, nil
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
