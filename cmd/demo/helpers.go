package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"pendingq/internal/model"
	"pendingq/internal/service"
)

type controllableClock struct {
	mu  sync.Mutex
	cur time.Time
}

func newClock(start time.Time) *controllableClock {
	return &controllableClock{cur: start}
}

func (c *controllableClock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cur
}

func (c *controllableClock) advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cur = c.cur.Add(d)
}

func must(err error) {
	if err != nil {
		fmt.Fprintln(os.Stderr, "demo failed:", err)
		os.Exit(1)
	}
}

func keys(items []service.QueueItem) []string {
	out := make([]string, 0, len(items))
	for _, item := range items {
		out = append(out, item.Question.Key)
	}
	return out
}

func printDiff(d model.Divergence) {
	fmt.Printf("  差异 %s kind=%s status=%s\n", d.ID, d.Kind, d.Status)
	fmt.Printf("    范围：questions=%v fields=%v values=%v\n", d.QuestionKeys, d.Fields, d.Values)
	fmt.Printf("    分段=%v 调用方=%v 回执=%v\n", d.SegmentIDs, d.Callers, d.ReceiptIDs)
	for _, e := range d.Entries {
		fmt.Printf("    - [%s] %s -> %q（caller=%s receipt=%s）\n", e.Kind, e.QuestionKey, e.Value, e.Caller, e.ReceiptID)
	}
}

func printFiles(dir string) {
	entries, err := os.ReadDir(dir)
	must(err)
	type fileInfo struct {
		name string
		size int64
	}
	files := []fileInfo{}
	for _, entry := range entries {
		if entry.IsDir() || strings.HasSuffix(entry.Name(), ".tmp") {
			continue
		}
		info, err := entry.Info()
		must(err)
		files = append(files, fileInfo{name: entry.Name(), size: info.Size()})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })
	fmt.Println("\n== 留存文件 ==")
	for _, f := range files {
		fmt.Printf("  %-20s %8d bytes  %s\n", f.name, f.size, filepath.Join(dir, f.name))
	}
}
