package docindex

import (
	"fmt"
	"strings"
	"time"
)

// RawFile is one unparsed document file from a source.
type RawFile struct {
	ChapterID  string
	Title      string
	TOCVersion int
	DependsOn  []string
	Body       string
}

// Source lists and fetches document files (a directory, an archive, a mock).
type Source interface {
	Name() string
	List() ([]string, error) // file keys in directory (possibly out-of-order) listing
	Fetch(key string) (RawFile, error)
}

// Importer parses files into chapters and feeds the index. A failed file
// never rolls back already-parsed content; a resume run only fills gaps.
type Importer struct {
	Index  *Index
	Source Source
	Now    func() time.Time
}

func NewImporter(ix *Index, src Source) *Importer {
	return &Importer{Index: ix, Source: src, Now: func() time.Time { return time.Now().UTC() }}
}

// Import parses every listed file. Failures are collected per file and do
// not affect chapters already accepted in this run.
func (im *Importer) Import() ImportReport {
	return im.run(false)
}

// Resume only fetches files whose chapters are missing from the index,
// leaving everything already parsed untouched.
func (im *Importer) Resume() ImportReport {
	return im.run(true)
}

func (im *Importer) run(gapsOnly bool) ImportReport {
	rep := ImportReport{Source: im.Source.Name()}
	keys, err := im.Source.List()
	if err != nil {
		rep.Failed = append(rep.Failed, fmt.Sprintf("list: %v", err))
		return rep
	}
	for _, key := range keys {
		if gapsOnly && im.present(key) {
			rep.Skipped = append(rep.Skipped, key)
			continue
		}
		raw, err := im.Source.Fetch(key)
		if err != nil {
			rep.Failed = append(rep.Failed, key)
			continue
		}
		ch, err := parseFile(raw, im.Source.Name())
		if err != nil {
			rep.Failed = append(rep.Failed, key)
			continue
		}
		if im.present(ch.ID) {
			rep.Skipped = append(rep.Skipped, ch.ID)
			continue
		}
		if err := im.Index.Submit(ch, im.Now()); err != nil {
			rep.Held = append(rep.Held, ch.ID)
			continue
		}
		rep.Accepted = append(rep.Accepted, ch.ID)
	}
	// Out-of-order directories are normal: retry held chapters whose
	// dependencies arrived later in the same pass.
	rep.Accepted = append(rep.Accepted, im.Index.RetryHeld(im.Now())...)
	return rep
}

func (im *Importer) present(id string) bool {
	if _, ok := im.Index.Chapters[id]; ok {
		return true
	}
	_, ok := im.Index.Held[id]
	return ok
}

func parseFile(raw RawFile, source string) (*Chapter, error) {
	if strings.TrimSpace(raw.Body) == "" {
		return nil, fmt.Errorf("empty body")
	}
	ch := &Chapter{
		ID:         raw.ChapterID,
		Title:      raw.Title,
		TOCVersion: raw.TOCVersion,
		DependsOn:  raw.DependsOn,
		Position:   -1,
		Status:     StatusFailed,
		ProcState:  "parsed",
		Source:     source,
	}
	chunks, err := chunkText(ch.ID, raw.Body, 64)
	if err != nil {
		return ch, err
	}
	ch.Chunks = chunks
	ch.ProcState = "chunked"
	return ch, nil
}

// chunkText splits body into size-bounded chunks on byte coordinates.
func chunkText(chapterID, body string, size int) ([]Chunk, error) {
	if size <= 0 {
		return nil, fmt.Errorf("invalid chunk size %d", size)
	}
	if strings.Contains(body, "\x00") {
		return nil, fmt.Errorf("body contains NUL bytes")
	}
	var chunks []Chunk
	for start := 0; start < len(body); start += size {
		end := start + size
		if end > len(body) {
			end = len(body)
		}
		chunks = append(chunks, Chunk{
			ID:        fmt.Sprintf("%s#%d", chapterID, len(chunks)),
			ChapterID: chapterID,
			Start:     start,
			End:       end,
			Text:      body[start:end],
		})
	}
	if len(chunks) == 0 {
		return nil, fmt.Errorf("no chunks produced")
	}
	return chunks, nil
}
