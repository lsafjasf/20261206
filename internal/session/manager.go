// Package session orchestrates detection, preview checkpoints, header
// mapping versions, bad-row quarantine and the approval workflow.
package session

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"csvimport/internal/csvio"
	"csvimport/internal/mockapi"
	"csvimport/internal/model"
	"csvimport/internal/sniff"
	"csvimport/internal/store"
)

const previewRowLimit = 20

var (
	ErrNotFound        = errors.New("session not found")
	ErrInvalidEncoding = errors.New("unsupported encoding")
	ErrNoPreview       = errors.New("no preview available; reparse first")
	ErrAlreadyDecided  = errors.New("session already approved or rejected")
)

// Manager owns the in-memory sessions and their JSON archive.
type Manager struct {
	store *store.Store
	mocks *mockapi.Store
}

func NewManager(archiveRoot string, mockDir string) (*Manager, error) {
	st, err := store.New(archiveRoot)
	if err != nil {
		return nil, err
	}
	return &Manager{store: st, mocks: mockapi.NewStore(mockDir)}, nil
}

// Store exposes the archive repository (used for bad-row and file reads).
func (m *Manager) Store() *store.Store { return m.store }

// Mocks exposes the local fixture store.
func (m *Manager) Mocks() *mockapi.Store { return m.mocks }

// Create reads a fixture, detects encoding and delimiter, builds the initial
// auto checkpoint and archives the detection evidence.
func (m *Manager) Create(fileName string) (*model.Session, error) {
	raw, err := m.mocks.Read(fileName)
	if err != nil {
		return nil, err
	}

	enc := sniff.DetectEncoding(raw)
	decoded := sniff.Decode(raw, enc.Encoding)
	delim := sniff.DetectDelimiter(string(decoded), nil, 0)

	id := newID()
	now := time.Now().UTC()
	session := &model.Session{
		ID:             id,
		SourceFile:     fileName,
		Status:         model.StatusDraft,
		PreviewVersion: 0,
		CreatedAt:      now,
		UpdatedAt:      now,
		ArchivePath:    m.store.SessionPath(id),
		BadRowsPath:    m.store.BadRowsPath(id),
		Evidence: model.DetectionEvidence{
			Encoding:        enc.Encoding,
			EncodingScore:   enc.Score,
			EncodingReasons: enc.Reasons,
			Delimiter:       string(delim.Delimiter),
			DelimiterScore:  delim.Score,
			DelimiterStats:  delim.Stats,
			SampleRowCount:  delim.Rows,
			DetectedAt:      now,
		},
	}

	if err := m.applyCheckpoint(session, enc.Encoding, delim.Delimiter, model.OriginAuto,
		"initial automatic detection", raw); err != nil {
		return nil, err
	}
	if err := m.persist(session); err != nil {
		return nil, err
	}
	return session, nil
}

// Reparse switches encoding and/or delimiter, records a manual checkpoint and
// regenerates the preview. Old checkpoints remain on the audit trail.
func (m *Manager) Reparse(id string, enc model.Encoding, delim rune, note string) (*model.Session, error) {
	session, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if session.Status == model.StatusApproved || session.Status == model.StatusRejected {
		return nil, ErrAlreadyDecided
	}
	if !validEncoding(enc) {
		return nil, fmt.Errorf("%w: %s", ErrInvalidEncoding, enc)
	}
	raw, err := m.mocks.Read(session.SourceFile)
	if err != nil {
		return nil, err
	}
	if err := m.applyCheckpoint(session, enc, delim, model.OriginManual, note, raw); err != nil {
		return nil, err
	}
	record := model.Confirmation{
		At:        time.Now().UTC(),
		Action:    "reparse",
		Encoding:  enc,
		Delimiter: string(delim),
		Operator:  "operator",
		Note:      note,
	}
	session.Confirmations = append(session.Confirmations, record)
	if err := m.persist(session); err != nil {
		return nil, err
	}
	return session, nil
}

// Get loads a session from the archive.
func (m *Manager) Get(id string) (*model.Session, error) {
	session, err := m.store.LoadSession(id)
	if err != nil {
		return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
	}
	return session, nil
}

// List returns all archived sessions.
func (m *Manager) List() ([]*model.Session, error) { return m.store.ListSessions() }

// applyCheckpoint decodes raw bytes with the requested encoding, parses them,
// bumps the preview version and refreshes columns without discarding column
// versions when headers are unchanged.
func (m *Manager) applyCheckpoint(session *model.Session, enc model.Encoding, delim rune,
	origin model.Origin, note string, raw []byte) error {
	decoded := sniff.Decode(raw, enc)
	result := csvio.Parse(string(decoded), csvio.Options{Delimiter: delim})

	now := time.Now().UTC()
	session.PreviewVersion++
	version := session.PreviewVersion

	cp := model.Checkpoint{
		ID:          newID(),
		Version:     version,
		Encoding:    enc,
		Delimiter:   string(delim),
		Origin:      origin,
		Note:        note,
		CreatedAt:   now,
		Header:      append([]string(nil), result.Header...),
		FieldCount:  result.FieldCount,
		RowCount:    result.TotalRows,
		BadRowCount: len(result.BadRows),
	}

	// Prior checkpoints belong to an older preview generation once the parse
	// configuration changes.
	for i := range session.Checkpoints {
		session.Checkpoints[i].Stale = true
	}
	session.Checkpoints = append(session.Checkpoints, cp)
	session.Current = &session.Checkpoints[len(session.Checkpoints)-1]

	session.Preview = &model.Preview{
		Version:     version,
		Encoding:    enc,
		Delimiter:   string(delim),
		Header:      result.Header,
		Rows:        csvio.Preview(result, previewRowLimit),
		TotalRows:   result.TotalRows,
		BadRowCount: len(result.BadRows),
		GeneratedAt: now,
	}

	session.Columns = mergeColumns(session.Columns, result.Header, version, now)
	session.UpdatedAt = now

	if err := m.store.SaveBadRows(session.ID, result.BadRows); err != nil {
		return err
	}
	return nil
}

func (m *Manager) persist(session *model.Session) error {
	session.UpdatedAt = time.Now().UTC()
	return m.store.SaveSession(session)
}

func validEncoding(enc model.Encoding) bool {
	switch enc {
	case model.EncUTF8, model.EncGBK, model.EncUTF16LE, model.EncUTF16BE:
		return true
	default:
		return false
	}
}

func newID() string {
	var b [12]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}
