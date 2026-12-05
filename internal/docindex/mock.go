package docindex

import (
	"fmt"
	"strings"
)

// MockSource simulates a local directory whose listing is out of order:
// dependent chapters appear before the chapters they reference, one file
// fails to parse, and one chapter carries content that breaks re-chunking.
type MockSource struct {
	files   map[string]RawFile
	keys    []string
	fetches map[string]int
}

func NewMockSource() *MockSource {
	files := []RawFile{
		{ChapterID: "ch3", Title: "部署", TOCVersion: 2, DependsOn: []string{"ch2"},
			Body: strings.Repeat("部署步骤依赖配置章节。", 12)},
		{ChapterID: "ch1", Title: "概述", TOCVersion: 2,
			Body: strings.Repeat("文档概述与背景介绍。", 12)},
		{ChapterID: "broken", Title: "损坏文件", TOCVersion: 2, Body: "   "},
		{ChapterID: "ch2", Title: "配置", TOCVersion: 2, DependsOn: []string{"ch1"},
			Body: strings.Repeat("配置项说明与默认值。", 12)},
		{ChapterID: "ch4", Title: "附录", TOCVersion: 2, DependsOn: []string{"ch3"},
			Body: strings.Repeat("附录含原始坐标表。", 8)},
		{ChapterID: "ch5", Title: "术语表", TOCVersion: 2, DependsOn: []string{"ch4"},
			Body: strings.Repeat("术语与缩写对照。", 10)},
	}
	m := &MockSource{files: map[string]RawFile{}, fetches: map[string]int{}}
	for _, f := range files {
		m.files[f.ChapterID] = f
		m.keys = append(m.keys, f.ChapterID)
	}
	return m
}

func (m *MockSource) Name() string { return "mock" }

func (m *MockSource) List() ([]string, error) {
	return append([]string(nil), m.keys...), nil
}

func (m *MockSource) Fetch(key string) (RawFile, error) {
	f, ok := m.files[key]
	if !ok {
		return RawFile{}, fmt.Errorf("mock: no such file %s", key)
	}
	// Simulate a file that turns corrupt between import and re-chunk:
	// the second fetch of ch5 carries NUL bytes that break chunking.
	if key == "ch5" && m.fetches[key] > 0 {
		f.Body += "\x00"
	}
	m.fetches[key]++
	return f, nil
}

// RechunkFn returns a chunk function that fails on NUL-containing bodies,
// exercising the keep-original-chunks fallback.
func RechunkFn(body string) func(*Chapter) ([]Chunk, error) {
	return func(ch *Chapter) ([]Chunk, error) {
		return chunkText(ch.ID, body, 32)
	}
}
