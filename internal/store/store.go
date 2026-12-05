// Package store keeps recognized documents in memory, applies human
// corrections under role-based permissions, merges re-recognition
// results without touching confirmed values, and delivers validated
// results to JSON files.
package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"ocrsvc/internal/model"
	"ocrsvc/internal/ocr"
)

// Role gates what a user may do.
type Role string

const (
	RoleViewer   Role = "viewer"
	RoleOperator Role = "operator"
	RoleReviewer Role = "reviewer"
	RoleAdmin    Role = "admin"
)

// Action is a permission-checked operation.
type Action string

const (
	ActionView        Action = "view"
	ActionCorrect     Action = "correct"
	ActionRerecognize Action = "rerecognize"
	ActionDeliver     Action = "deliver"
)

// permissions maps roles to allowed actions.
var permissions = map[Role][]Action{
	RoleViewer:   {ActionView},
	RoleOperator: {ActionView, ActionRerecognize},
	RoleReviewer: {ActionView, ActionCorrect, ActionDeliver},
	RoleAdmin:    {ActionView, ActionCorrect, ActionRerecognize, ActionDeliver},
}

// User is an authenticated caller.
type User struct {
	Name string `json:"name"`
	Role Role   `json:"role"`
}

// Can reports whether the user's role permits the action.
func (u User) Can(a Action) bool {
	for _, allowed := range permissions[u.Role] {
		if allowed == a {
			return true
		}
	}
	return false
}

// ErrForbidden is returned when a role lacks permission.
var ErrForbidden = errors.New("forbidden: insufficient role")

// Correction is a validated human fix for one character, anchored to
// the original image coordinates and the recognizer version it was
// made against.
type Correction struct {
	ID                string    `json:"id"`
	DocID             string    `json:"docId"`
	CharID            string    `json:"charId"`
	OldText           string    `json:"oldText"`
	NewText           string    `json:"newText"`
	Box               model.Box `json:"box"`
	RecognizerVersion string    `json:"recognizerVersion"`
	Author            string    `json:"author"`
	At                time.Time `json:"at"`
}

// Delivery is the JSON payload written to the outbox once a document
// passes validation.
type Delivery struct {
	Document    *model.Document `json:"document"`
	Corrections []Correction    `json:"corrections"`
	DeliveredBy string          `json:"deliveredBy"`
	DeliveredAt time.Time       `json:"deliveredAt"`
}

// Store is the in-memory document repository with a JSON outbox.
type Store struct {
	mu          sync.Mutex
	docs        map[string]*model.Document
	history     map[string][]model.Document // version snapshots per doc
	corrections map[string][]Correction     // per doc
	outbox      string
	seq         int
}

// New creates a Store delivering JSON files into outbox.
func New(outbox string) *Store {
	return &Store{
		docs:        make(map[string]*model.Document),
		history:     make(map[string][]model.Document),
		corrections: make(map[string][]Correction),
		outbox:      outbox,
	}
}

// clone deep-copies a document so callers never share mutable state.
func clone(d *model.Document) *model.Document {
	b, err := json.Marshal(d)
	if err != nil {
		panic(err)
	}
	var out model.Document
	if err := json.Unmarshal(b, &out); err != nil {
		panic(err)
	}
	return &out
}

// snapshot archives the current version of a document before mutation.
func (s *Store) snapshotLocked(d *model.Document) {
	s.history[d.ID] = append(s.history[d.ID], *clone(d))
}

// Put registers a freshly recognized document.
func (s *Store) Put(doc *model.Document) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	doc.ID = fmt.Sprintf("doc-%04d", s.seq)
	doc.Version = 1
	doc.Propagate()
	s.docs[doc.ID] = doc
	s.snapshotLocked(doc)
}

// Get returns a copy of a document.
func (s *Store) Get(u User, id string) (*model.Document, error) {
	if !u.Can(ActionView) {
		return nil, ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.docs[id]
	if !ok {
		return nil, fmt.Errorf("document %q not found", id)
	}
	return clone(d), nil
}

// List returns all documents (view permission required).
func (s *Store) List(u User) ([]model.Document, error) {
	if !u.Can(ActionView) {
		return nil, ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]model.Document, 0, len(s.docs))
	for _, d := range s.docs {
		out = append(out, *clone(d))
	}
	return out, nil
}

// History returns the archived versions of a document, oldest first.
func (s *Store) History(u User, id string) ([]model.Document, error) {
	if !u.Can(ActionView) {
		return nil, ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.docs[id]; !ok {
		return nil, fmt.Errorf("document %q not found", id)
	}
	return append([]model.Document(nil), s.history[id]...), nil
}

// Correct validates and applies a human correction. Validation rules:
// the caller needs correct permission, the correction must name the
// recognizer version currently stored (stale corrections are rejected),
// the target character must exist, and the supplied image box must
// intersect the character's box. On success the character becomes
// confirmed ground truth and the document version increments.
func (s *Store) Correct(u User, c Correction) (*Correction, error) {
	if !u.Can(ActionCorrect) {
		return nil, ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.docs[c.DocID]
	if !ok {
		return nil, fmt.Errorf("document %q not found", c.DocID)
	}
	if c.RecognizerVersion != d.RecognizerVersion {
		return nil, fmt.Errorf("stale correction: based on %q, current is %q",
			c.RecognizerVersion, d.RecognizerVersion)
	}
	ch, err := d.FindChar(c.CharID)
	if err != nil {
		return nil, err
	}
	if !c.Box.Intersects(ch.Box) {
		return nil, fmt.Errorf("correction box does not intersect char %q image box", c.CharID)
	}
	s.snapshotLocked(d)
	c.OldText = ch.Text
	c.Author = u.Name
	c.At = time.Now().UTC()
	s.seq++
	c.ID = fmt.Sprintf("corr-%04d", s.seq)
	ch.Text = c.NewText
	ch.Confidence = 1
	ch.Confirmed = true
	d.Version++
	d.Status = model.StatusCorrected
	d.Propagate()
	s.corrections[d.ID] = append(s.corrections[d.ID], c)
	return &c, nil
}

// ReRecognize re-runs OCR with the given engine and merges only the
// affected text: characters confirmed by a human are never overwritten,
// everything else takes the new recognition. Returns counts of updated
// and preserved characters.
func (s *Store) ReRecognize(u User, docID string, eng ocr.Engine) (updated, preserved int, err error) {
	if !u.Can(ActionRerecognize) {
		return 0, 0, ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.docs[docID]
	if !ok {
		return 0, 0, fmt.Errorf("document %q not found", docID)
	}
	fresh, err := eng.Recognize(d.Name)
	if err != nil {
		return 0, 0, err
	}
	s.snapshotLocked(d)
	for bi := range fresh.Blocks {
		for li := range fresh.Blocks[bi].Lines {
			for ci := range fresh.Blocks[bi].Lines[li].Chars {
				fc := &fresh.Blocks[bi].Lines[li].Chars[ci]
				existing, err := d.FindChar(fc.ID)
				if err != nil {
					continue // new region in the fresh recognition
				}
				if existing.Confirmed {
					preserved++
					continue // confirmed values are locked
				}
				if existing.Text != fc.Text || existing.Confidence != fc.Confidence {
					existing.Text = fc.Text
					existing.Confidence = fc.Confidence
					updated++
				}
			}
		}
	}
	d.Version++
	d.RecognizerVersion = eng.Version()
	d.Status = model.StatusProcessed
	d.Propagate()
	return updated, preserved, nil
}

// Corrections returns the validated corrections of a document.
func (s *Store) Corrections(u User, docID string) ([]Correction, error) {
	if !u.Can(ActionView) {
		return nil, ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.docs[docID]; !ok {
		return nil, fmt.Errorf("document %q not found", docID)
	}
	return append([]Correction(nil), s.corrections[docID]...), nil
}

// Deliver writes the validated document, its corrections and version
// metadata to a JSON file in the outbox and marks it delivered.
func (s *Store) Deliver(u User, docID string) (string, error) {
	if !u.Can(ActionDeliver) {
		return "", ErrForbidden
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	d, ok := s.docs[docID]
	if !ok {
		return "", fmt.Errorf("document %q not found", docID)
	}
	if d.Status != model.StatusCorrected && d.Status != model.StatusProcessed {
		return "", fmt.Errorf("document %q not ready for delivery (status %q)", docID, d.Status)
	}
	payload := Delivery{
		Document:    clone(d),
		Corrections: append([]Correction(nil), s.corrections[docID]...),
		DeliveredBy: u.Name,
		DeliveredAt: time.Now().UTC(),
	}
	if err := os.MkdirAll(s.outbox, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(s.outbox,
		fmt.Sprintf("%s-v%d.json", docID, d.Version))
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return "", err
	}
	d.Status = model.StatusDelivered
	return path, nil
}
