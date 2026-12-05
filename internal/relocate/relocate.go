// Package relocate implements the annotation re-anchoring engine.
//
// Matching priority for an annotation whose origin paragraph has a
// text hash H:
//
//  1. exactly one paragraph on the SAME page of the target version with
//     hash H -> unique relocation (page hint still valid);
//  2. exactly one paragraph anywhere in the target version with hash H
//     -> unique relocation across pages (paragraph numbers have moved);
//  3. several hash hits, or only fuzzy (>= FuzzyThreshold) matches ->
//     retain the original text, mark pending_confirmation with
//     candidates;
//  4. no match at all -> pending_confirmation with empty candidates.
//
// If several annotations resolve to the same target paragraph in one
// batch, every affected item is flagged as a conflict and stays pending.
package relocate

import (
	"sort"
	"time"

	"github.com/lsafjasf/20261206/internal/model"
)

// FuzzyThreshold is the minimum similarity for a suggestion candidate.
const FuzzyThreshold = 0.85

type target struct {
	versionID string
	para      model.Paragraph
	page      int
}

// Engine runs relocation against the in-memory version index.
type Engine struct {
	versions map[string]model.Version
}

// NewEngine builds an engine from the given versions.
func NewEngine(versions []model.Version) *Engine {
	e := &Engine{versions: make(map[string]model.Version, len(versions))}
	for _, v := range versions {
		e.versions[v.ID] = v
	}
	return e
}

// Run relocates all supplied annotations from fromVersion to toVersion
// and assembles a batch. The batch is not persisted by the engine.
func (e *Engine) Run(docID, fromVersion, toVersion, handler string,
	annotations []model.Annotation, now time.Time) model.Batch {

	batch := model.Batch{
		DocumentID:  docID,
		FromVersion: fromVersion,
		ToVersion:   toVersion,
		Handler:     handler,
		CreatedAt:   now,
		Items:       make([]model.RelocationItem, 0, len(annotations)),
	}

	items := make([]model.RelocationItem, 0, len(annotations))
	targetOwners := map[string][]string{}
	for _, ann := range annotations {
		item := e.relocateOne(ann, toVersion)
		items = append(items, item)
		if item.To != nil {
			key := item.To.VersionID + "/" + item.To.ParagraphID
			targetOwners[key] = append(targetOwners[key], item.AnnotationID)
		}
	}

	// Shared targets are conflicts and must be decided by a human.
	for key, owners := range targetOwners {
		if len(owners) <= 1 {
			continue
		}
		for i := range items {
			if items[i].To == nil ||
				items[i].To.VersionID+"/"+items[i].To.ParagraphID != key {
				continue
			}
			t := target{
				versionID: items[i].To.VersionID,
				page:      items[i].To.Page,
			}
			if para, page, ok := e.lookup(items[i].To.VersionID, items[i].To.ParagraphID); ok {
				t.para, t.page = para, page
			}
			items[i].Conflict = true
			items[i].ConflictNote = "多条批注重定位到同一目标段落，需人工裁决"
			items[i].Status = model.StatusPending
			items[i].Candidates = append(items[i].Candidates, candidateOf(t, 1, true,
				"哈希命中但与其他批注冲突"))
			sortCandidates(items[i].Candidates)
			items[i].To = nil
		}
	}

	batch.Items = items
	for _, item := range items {
		switch item.Status {
		case model.StatusRelocated:
			batch.RelocatedIDs = append(batch.RelocatedIDs, item.AnnotationID)
		default:
			batch.PendingIDs = append(batch.PendingIDs, item.AnnotationID)
			if item.Conflict {
				batch.ConflictIDs = append(batch.ConflictIDs, item.AnnotationID)
			}
		}
	}
	sort.Strings(batch.ConflictIDs)
	sort.Strings(batch.PendingIDs)
	sort.Strings(batch.RelocatedIDs)
	return batch
}

func (e *Engine) lookup(versionID, paragraphID string) (model.Paragraph, int, bool) {
	v, ok := e.versions[versionID]
	if !ok {
		return model.Paragraph{}, 0, false
	}
	for _, p := range v.Pages {
		for _, para := range p.Paragraphs {
			if para.ID == paragraphID {
				return para, p.Number, true
			}
		}
	}
	return model.Paragraph{}, 0, false
}
