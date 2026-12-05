// Package deck defines the on-disk slide deck model.
//
// A deck exists in multiple page versions (for example v1 and v2 after a
// template reflow). Each version keeps stable PageID values so that evidence
// references built against an older version can be relocated on a newer one.
package deck

// Rect is a graphic region measured in points from the slide's top-left corner.
type Rect struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// Fact is a single typed claim extracted from a channel. Facts share a Subject
// so that contradictory claims on the same page can be detected.
type Fact struct {
	Subject string `json:"subject"`
	Verb    string `json:"verb"`
	Object  string `json:"object"`
	Text    string `json:"text"`
}

// Shape is one graphic region on a slide. Caption may be empty when the shape
// carries no chart/figure description: such shapes must never be interpreted
// as evidence on their own.
type Shape struct {
	ShapeID string `json:"shapeId"`
	Kind    string `json:"kind"`
	Label   string `json:"label"`
	Region  Rect   `json:"region"`
	Caption string `json:"caption"`
	Facts   []Fact `json:"facts,omitempty"`
}

// Page is one slide in a specific page version.
type Page struct {
	PageID    string `json:"pageId"`
	Number    int    `json:"number"`
	Title     string `json:"title"`
	Body      string `json:"body"`
	BodyFacts []Fact `json:"bodyFacts,omitempty"`
	// Notes is a pointer so that a missing speaker-notes block (null) can be
	// distinguished from an intentionally empty one.
	Notes      *string `json:"notes"`
	NotesFacts []Fact  `json:"notesFacts,omitempty"`
	Shapes     []Shape `json:"shapes"`
}

// Deck is one versioned snapshot of a presentation.
type Deck struct {
	DeckID       string `json:"deckId"`
	Version      string `json:"version"`
	TemplateName string `json:"templateName"`
	DerivedFrom  string `json:"derivedFrom,omitempty"`
	Pages        []Page `json:"pages"`
}

// FindPage returns the page with the given stable id, or nil.
func (d *Deck) FindPage(pageID string) *Page {
	for i := range d.Pages {
		if d.Pages[i].PageID == pageID {
			return &d.Pages[i]
		}
	}
	return nil
}
