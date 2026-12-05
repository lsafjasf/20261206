// Package relocate re-anchors evidence references after a template reflow.
//
// Pages keep stable PageID/ShapeID values across versions even though page
// numbers and graphic regions move. Relocation follows those stable ids, then
// re-verifies speaker notes and figure regions so stale references cannot be
// trusted blindly.
package relocate

import (
	"fmt"

	"slideqa/internal/deck"
	"slideqa/internal/index"
)

// Relocation statuses.
const (
	StatusRelocatedVerified = "relocated_verified"
	StatusRelocatedDrifted  = "relocated_region_drifted"
	StatusContentChanged    = "content_changed"
	StatusMissing           = "missing"
)

// Request carries one stale receipt back to a newer version.
type Request struct {
	DeckID      string            `json:"deckId"`
	FromVersion string            `json:"fromVersion"`
	ToVersion   string            `json:"toVersion"`
	OldPageID   string            `json:"oldPageId"`
	OldPageNum  int               `json:"oldPageNum"`
	OldSources  []index.SourceRef `json:"oldSources"`
}

// Check is the re-verification result for a single old source reference.
type Check struct {
	Old         index.SourceRef  `json:"old"`
	New         *index.SourceRef `json:"new,omitempty"`
	Status      string           `json:"status"`
	Detail      string           `json:"detail"`
	RegionMoved bool             `json:"regionMoved"`
}

// Result is the full relocation outcome for one page receipt.
type Result struct {
	DeckID      string  `json:"deckId"`
	FromVersion string  `json:"fromVersion"`
	ToVersion   string  `json:"toVersion"`
	OldPageID   string  `json:"oldPageId"`
	NewPageID   string  `json:"newPageId,omitempty"`
	OldPageNum  int     `json:"oldPageNum"`
	NewPageNum  int     `json:"newPageNum,omitempty"`
	PageMoved   bool    `json:"pageMoved"`
	Status      string  `json:"status"`
	Checks      []Check `json:"checks"`
}

const regionTolerance = 1.0 // points; only exact reflows drift beyond this

// Relocator performs relocations across versions held in the registry.
type Relocator struct {
	reg *deck.Registry
}

// New builds a Relocator.
func New(reg *deck.Registry) *Relocator {
	return &Relocator{reg: reg}
}

// Relocate re-anchors every old source on its stable page/shape id and
// re-verifies notes text and figure regions.
func (r *Relocator) Relocate(req Request) (*Result, error) {
	oldDeck, err := r.reg.Get(req.DeckID, req.FromVersion)
	if err != nil {
		return nil, err
	}
	newDeck, err := r.reg.Get(req.DeckID, req.ToVersion)
	if err != nil {
		return nil, err
	}

	result := &Result{
		DeckID:      req.DeckID,
		FromVersion: req.FromVersion,
		ToVersion:   req.ToVersion,
		OldPageID:   req.OldPageID,
		OldPageNum:  req.OldPageNum,
		Status:      StatusRelocatedVerified,
	}

	newPage := newDeck.FindPage(req.OldPageID)
	if newPage == nil {
		result.Status = StatusMissing
		for _, old := range req.OldSources {
			result.Checks = append(result.Checks, Check{
				Old:    old,
				Status: StatusMissing,
				Detail: fmt.Sprintf("page %s no longer exists in %s", req.OldPageID, req.ToVersion),
			})
		}
		return result, nil
	}

	result.NewPageID = newPage.PageID
	result.NewPageNum = newPage.Number
	result.PageMoved = newPage.Number != req.OldPageNum

	for _, old := range req.OldSources {
		result.Checks = append(result.Checks, r.checkSource(oldDeck, newDeck, newPage, old))
	}

	result.Status = aggregateStatus(result.Checks)
	return result, nil
}

func (r *Relocator) checkSource(oldDeck, newDeck *deck.Deck, newPage *deck.Page, old index.SourceRef) Check {
	switch old.Channel {
	case index.ChannelNotes:
		return checkNotes(old, newPage)
	case index.ChannelFigure:
		return checkFigure(old, newDeck, newPage)
	default:
		ref := old
		ref.Version = newDeck.Version
		ref.PageNum = newPage.Number
		return Check{Old: old, New: &ref, Status: StatusRelocatedVerified,
			Detail: "body reference re-anchored to the same stable page"}
	}
}

func checkNotes(old index.SourceRef, newPage *deck.Page) Check {
	if newPage.Notes == nil {
		return Check{Old: old, Status: StatusMissing,
			Detail: "speaker notes block was removed; nothing may be inferred from images"}
	}
	newRef := old
	newRef.PageNum = newPage.Number
	newRef.Excerpt = *newPage.Notes
	if *newPage.Notes != old.Excerpt {
		return Check{Old: old, New: &newRef, Status: StatusContentChanged,
			Detail: "speaker notes text changed; the old notes citation must be re-checked"}
	}
	return Check{Old: old, New: &newRef, Status: StatusRelocatedVerified,
		Detail: "speaker notes text unchanged"}
}

func checkFigure(old index.SourceRef, newDeck *deck.Deck, newPage *deck.Page) Check {
	for _, shape := range newPage.Shapes {
		if shape.ShapeID != old.ShapeID {
			continue
		}
		newRef := old
		newRef.Version = newDeck.Version
		newRef.PageNum = newPage.Number
		region := shape.Region
		newRef.Region = &region
		newRef.Excerpt = shape.Caption

		moved := old.Region == nil || !regionsEqual(*old.Region, shape.Region)
		changed := shape.Caption != old.Excerpt
		switch {
		case changed:
			return Check{Old: old, New: &newRef, Status: StatusContentChanged, RegionMoved: moved,
				Detail: "figure caption changed; re-verify the chart claim"}
		case moved:
			return Check{Old: old, New: &newRef, Status: StatusRelocatedDrifted, RegionMoved: true,
				Detail: "same figure, but its graphic region moved during the reflow"}
		default:
			return Check{Old: old, New: &newRef, Status: StatusRelocatedVerified,
				Detail: "figure caption and region unchanged"}
		}
	}
	return Check{Old: old, Status: StatusMissing,
		Detail: fmt.Sprintf("shape %s no longer exists on page %s", old.ShapeID, newPage.PageID)}
}

func regionsEqual(a, b deck.Rect) bool {
	diff := func(x, y float64) bool {
		d := x - y
		if d < 0 {
			d = -d
		}
		return d > regionTolerance
	}
	return !diff(a.X, b.X) && !diff(a.Y, b.Y) && !diff(a.Width, b.Width) && !diff(a.Height, b.Height)
}

func aggregateStatus(checks []Check) string {
	worst := StatusRelocatedVerified
	rank := func(status string) int {
		switch status {
		case StatusRelocatedVerified:
			return 0
		case StatusRelocatedDrifted:
			return 1
		case StatusContentChanged:
			return 2
		case StatusMissing:
			return 3
		default:
			return 4
		}
	}
	for _, check := range checks {
		if rank(check.Status) > rank(worst) {
			worst = check.Status
		}
	}
	return worst
}
