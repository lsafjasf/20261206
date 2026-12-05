package docindex

import (
	"errors"
	"fmt"
	"sort"
	"time"
)

// Index holds accepted chapters in position order plus held chapters and issues.
type Index struct {
	Chapters   map[string]*Chapter `json:"chapters"`
	Order      []string            `json:"order"` // accepted chapter IDs in position order
	Held       map[string]*Chapter `json:"held"`  // rejected position, awaiting fix chain
	Issues     []Issue             `json:"issues"`
	TOCVersion int                 `json:"toc_version"` // highest accepted TOC version
}

func NewIndex() *Index {
	return &Index{
		Chapters: map[string]*Chapter{},
		Held:     map[string]*Chapter{},
	}
}

// Submit validates a parsed chapter against TOC version, reference direction
// and missing-chapter rules. Conflicting chapters are never inserted at a
// wrong position: they are held and an Issue with a fix chain is recorded.
func (ix *Index) Submit(ch *Chapter, now time.Time) error {
	if ch.ID == "" {
		return errors.New("chapter id is empty")
	}
	if _, ok := ix.Chapters[ch.ID]; ok {
		return fmt.Errorf("chapter %s already indexed", ch.ID)
	}
	if _, ok := ix.Held[ch.ID]; ok {
		return fmt.Errorf("chapter %s already held", ch.ID)
	}

	// TOC version check: an older table of contents must not move the index back.
	if ch.TOCVersion < ix.TOCVersion {
		ix.hold(ch, now, fmt.Sprintf("stale toc version %d < current %d", ch.TOCVersion, ix.TOCVersion), nil)
		return fmt.Errorf("chapter %s held: stale toc version", ch.ID)
	}

	// Missing chapters: every reference must already be accepted.
	var missing []string
	for _, dep := range ch.DependsOn {
		if _, ok := ix.Chapters[dep]; !ok {
			missing = append(missing, dep)
		}
	}
	if len(missing) > 0 {
		chain := ix.fixChain(missing)
		ix.hold(ch, now, fmt.Sprintf("missing chapters: %v", missing), chain)
		return fmt.Errorf("chapter %s held: missing chapters %v", ch.ID, missing)
	}

	// Reference direction: references must point backwards (no forward/self refs).
	for _, dep := range ch.DependsOn {
		if dep == ch.ID {
			ix.hold(ch, now, "self reference", nil)
			return fmt.Errorf("chapter %s held: self reference", ch.ID)
		}
		if ix.Chapters[dep].Position >= len(ix.Order) {
			ix.hold(ch, now, fmt.Sprintf("forward reference to %s", dep), nil)
			return fmt.Errorf("chapter %s held: forward reference to %s", ch.ID, dep)
		}
	}

	ch.Position = len(ix.Order)
	ch.Status = StatusReady
	if ch.ProcState == "" {
		ch.ProcState = "parsed"
	}
	ch.UpdatedAt = now
	ix.Chapters[ch.ID] = ch
	ix.Order = append(ix.Order, ch.ID)
	if ch.TOCVersion > ix.TOCVersion {
		ix.TOCVersion = ch.TOCVersion
	}
	return nil
}

func (ix *Index) hold(ch *Chapter, now time.Time, reason string, chain []string) {
	ch.Position = -1
	ch.Status = StatusHeld
	ch.UpdatedAt = now
	ix.Held[ch.ID] = ch
	ix.Issues = append(ix.Issues, Issue{
		ChapterID: ch.ID,
		Reason:    reason,
		FixChain:  chain,
		Source:    ch.Source,
		CreatedAt: now,
	})
}

// fixChain expands missing references into the ordered chain of chapters that
// must be accepted before the held chapter can be retried. Dependencies that
// are themselves held contribute their own missing references first.
func (ix *Index) fixChain(missing []string) []string {
	var chain []string
	seen := map[string]bool{}
	var visit func(id string)
	visit = func(id string) {
		if seen[id] {
			return
		}
		seen[id] = true
		if held, ok := ix.Held[id]; ok {
			for _, dep := range held.DependsOn {
				if _, accepted := ix.Chapters[dep]; !accepted {
					visit(dep)
				}
			}
		}
		chain = append(chain, id)
	}
	for _, m := range missing {
		visit(m)
	}
	return chain
}

// RetryHeld re-submits held chapters whose fix chain has been satisfied.
// Returns the IDs accepted in this pass.
func (ix *Index) RetryHeld(now time.Time) []string {
	var accepted []string
	for {
		progress := false
		ids := make([]string, 0, len(ix.Held))
		for id := range ix.Held {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		for _, id := range ids {
			ch := ix.Held[id]
			ready := ch.TOCVersion >= ix.TOCVersion
			if ready {
				for _, dep := range ch.DependsOn {
					if _, ok := ix.Chapters[dep]; !ok {
						ready = false
						break
					}
				}
			}
			if !ready {
				continue
			}
			delete(ix.Held, id)
			if err := ix.Submit(ch, now); err == nil {
				accepted = append(accepted, id)
				progress = true
			}
		}
		if !progress {
			return accepted
		}
	}
}

// Rechunk replaces a chapter's chunks. On failure the original chunks and
// coordinates are kept and the processing state records the fallback.
func (ix *Index) Rechunk(id string, chunkFn func(*Chapter) ([]Chunk, error), now time.Time) error {
	ch, ok := ix.Chapters[id]
	if !ok {
		return fmt.Errorf("chapter %s not indexed", id)
	}
	chunks, err := chunkFn(ch)
	if err != nil {
		ch.ProcState = "rechunk_kept_original"
		ch.UpdatedAt = now
		return fmt.Errorf("rechunk %s failed, original chunks kept: %w", id, err)
	}
	ch.Chunks = chunks
	ch.ProcState = "chunked"
	ch.UpdatedAt = now
	return nil
}

// ApplyManualOrder reorders accepted chapters per a human-supplied sequence.
// Every accepted chapter must appear exactly once.
func (ix *Index) ApplyManualOrder(ids []string, now time.Time) error {
	if len(ids) != len(ix.Order) {
		return fmt.Errorf("manual order covers %d chapters, index has %d", len(ids), len(ix.Order))
	}
	seen := map[string]bool{}
	for _, id := range ids {
		if _, ok := ix.Chapters[id]; !ok {
			return fmt.Errorf("manual order references unknown chapter %s", id)
		}
		if seen[id] {
			return fmt.Errorf("manual order repeats chapter %s", id)
		}
		seen[id] = true
	}
	// Reference direction must still hold under the new order.
	pos := map[string]int{}
	for i, id := range ids {
		pos[id] = i
	}
	for _, id := range ids {
		for _, dep := range ix.Chapters[id].DependsOn {
			if pos[dep] >= pos[id] {
				return fmt.Errorf("manual order breaks reference direction: %s before %s", id, dep)
			}
		}
	}
	ix.Order = append([]string(nil), ids...)
	for i, id := range ids {
		ix.Chapters[id].Position = i
		ix.Chapters[id].UpdatedAt = now
	}
	return nil
}
