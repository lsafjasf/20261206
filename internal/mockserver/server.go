package mockserver

import (
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strings"

	"citationrepair/internal/mockdata"
)

// Server serves the deterministic local mock environment over HTTP.
type Server struct {
	base       string
	answers    []mockdata.Answer
	sources    []mockdata.Source
	citations  map[string]mockdata.CitationRecord
	pages      map[string]mockdata.Page
	mux        *http.ServeMux
	httpServer *http.Server
	boundPort  int
}

// New builds a server bound to the given base URL (e.g. http://127.0.0.1:46241).
func New(base string) *Server {
	s := &Server{
		base:      strings.TrimRight(base, "/"),
		answers:   mockdata.SeedAnswers(strings.TrimRight(base, "/")),
		sources:   mockdata.Sources(strings.TrimRight(base, "/")),
		citations: map[string]mockdata.CitationRecord{},
		pages:     map[string]mockdata.Page{},
	}
	for _, rec := range mockdata.CitationRecords() {
		s.citations[rec.URL] = rec
	}
	for _, src := range s.sources {
		page := mockdata.Page{
			URL: src.URL, Title: src.Title, Publisher: src.Publisher,
			PublishedAt: src.PublishedAt, DOI: src.DOI, ArticleID: src.ArticleID,
			Excerpt: src.Excerpt, KeyFacts: src.KeyFacts, Kind: src.Kind,
		}
		s.pages[src.URL] = page
	}
	// Canonical landing page of the redirect sample.
	redirect := s.sources[1]
	s.pages[redirect.RedirectsTo] = mockdata.Page{
		URL: redirect.RedirectsTo, Title: "Go 1.24 发布说明：标准库更新",
		Publisher: "Go Project", PublishedAt: redirect.PublishedAt,
		DOI: redirect.DOI, ArticleID: redirect.ArticleID,
		Excerpt:  "规范页面：迁移入口重定向后的最终发布说明。",
		KeyFacts: redirect.KeyFacts, Kind: "canonical",
	}
	// The healthy citation serves a live page of its own.
	s.mux = http.NewServeMux()
	s.routes()
	return s
}

func (s *Server) routes() {
	s.mux.HandleFunc("/", s.handleRoot)
	s.mux.HandleFunc("/health", s.handleHealth)
	s.mux.HandleFunc("/citations/", s.handleCitation)
	s.mux.HandleFunc("/mirror/", s.handlePage)
	s.mux.HandleFunc("/canonical/", s.handlePage)
	s.mux.HandleFunc("/redirect/", s.handleRedirect)
	s.mux.HandleFunc("/sources/partial-flaky", s.handleFlaky)
	s.mux.HandleFunc("/sources/go124-title-similar", s.handlePage)
	s.mux.HandleFunc("/query/candidates", s.handleCandidates)
	s.mux.HandleFunc("/query/sources", s.handleAllSources)
}

// Start binds the listener and serves in a background goroutine.
func (s *Server) Start(addr string) error {
	s.httpServer = &http.Server{Addr: addr, Handler: s.mux}
	ln, err := netListen(addr)
	if err != nil {
		return err
	}
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		s.boundPort = tcp.Port
	}
	go func() { _ = s.httpServer.Serve(ln) }()
	return nil
}

// StartOnListener serves on an already-bound listener (used by tests).
func (s *Server) StartOnListener(ln net.Listener) error {
	s.httpServer = &http.Server{Handler: s.mux}
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		s.boundPort = tcp.Port
	}
	go func() { _ = s.httpServer.Serve(ln) }()
	return nil
}

// BoundPort reports the actual listener port (useful for port 0).
func (s *Server) BoundPort() int {
	return s.boundPort
}

func (s *Server) Close() error {
	if s.httpServer == nil {
		return nil
	}
	return s.httpServer.Close()
}

func (s *Server) writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		http.NotFound(w, r)
		return
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"service":   "citation-repair-local-mock",
		"base_url":  s.base,
		"query_api": []string{s.base + "/query/candidates?citation_id=", s.base + "/query/sources"},
		"answers":   len(s.answers),
		"sources":   len(s.sources),
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCitation(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.citations[r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	if rec.StatusCode == http.StatusOK {
		page := s.healthyPage()
		s.writeJSON(w, http.StatusOK, page)
		return
	}
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(rec.StatusCode)
	_, _ = fmt.Fprintln(w, rec.Body)
}

func (s *Server) healthyPage() mockdata.Page {
	return mockdata.Page{
		URL: s.base + "/citations/healthy-current", Title: "当前可访问的标准引用",
		Publisher: "Current Docs", PublishedAt: "2026-02-01T00:00:00Z",
		DOI: "10.5555/citationrepair.mock.healthy", ArticleID: "article-healthy-current",
		Excerpt:  "原引用当前返回 200，元数据保持一致。",
		KeyFacts: []string{"原引用当前返回 200。"}, Kind: "citation",
	}
}

func (s *Server) handlePage(w http.ResponseWriter, r *http.Request) {
	page, ok := s.pages[s.base+r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	s.writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleRedirect(w http.ResponseWriter, r *http.Request) {
	page, ok := s.pages[s.base+r.URL.Path]
	if !ok {
		http.NotFound(w, r)
		return
	}
	target, ok := s.redirectTarget(page.URL)
	if !ok {
		http.NotFound(w, r)
		return
	}
	http.Redirect(w, r, target, http.StatusFound)
}

func (s *Server) redirectTarget(url string) (string, bool) {
	for _, src := range s.sources {
		if src.URL == url && src.Kind == "redirect" {
			return src.RedirectsTo, true
		}
	}
	return "", false
}

func (s *Server) handleFlaky(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(http.StatusInternalServerError)
	_, _ = fmt.Fprintln(w, "mock flaky source: stable HTTP 500 for partial-failure isolation")
}

// handleCandidates is the readback query interface: candidates are listed
// side by side for one citation_id without picking a replacement.
func (s *Server) handleCandidates(w http.ResponseWriter, r *http.Request) {
	citationID := r.URL.Query().Get("citation_id")
	out := make([]mockdata.Source, 0)
	for _, src := range s.sources {
		if src.CitationID == citationID {
			out = append(out, src)
		}
	}
	s.writeJSON(w, http.StatusOK, map[string]any{
		"citation_id": citationID,
		"count":       len(out),
		"candidates":  out,
		"note":        "候选仅并列展示，等价性需由修复引擎用多重证据判定",
	})
}

func (s *Server) handleAllSources(w http.ResponseWriter, r *http.Request) {
	s.writeJSON(w, http.StatusOK, map[string]any{
		"count":   len(s.sources),
		"sources": s.sources,
	})
}
