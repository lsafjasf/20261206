package session

import (
	"time"

	"csvimport/internal/model"
)

// mergeColumns rebuilds the column list after a parse. Columns whose source
// header is unchanged keep their mapped field, version, process status and
// state. New or renamed columns get a fresh version and are marked stale, so a
// header recognition change only invalidates the column it affects.
func mergeColumns(previous []model.Column, headers []string, previewVersion int64, now time.Time) []model.Column {
	byIndex := make(map[int]model.Column, len(previous))
	byHeader := make(map[string]model.Column, len(previous))
	for _, col := range previous {
		byIndex[col.Index] = col
		byHeader[col.SourceHeader] = col
	}

	columns := make([]model.Column, 0, len(headers))
	for i, header := range headers {
		if old, ok := byIndex[i]; ok && old.SourceHeader == header {
			// Same position and same header: fully preserved.
			old.State = model.ColumnStateActive
			old.UpdatedAt = now
			columns = append(columns, old)
			continue
		}
		if old, ok := byHeader[header]; ok {
			// Header moved to another position; keep the mapping but bump to
			// the new index and refresh state.
			old.Index = i
			old.State = model.ColumnStateActive
			old.UpdatedAt = now
			columns = append(columns, old)
			continue
		}
		// A different header at an already-used position means recognition
		// changed for that column: keep it visible but mark it stale so the
		// operator re-maps it. A genuinely new position starts active.
		state := model.ColumnStateActive
		if _, occupied := byIndex[i]; occupied {
			state = model.ColumnStateStale
		}
		columns = append(columns, model.Column{
			Index:         i,
			SourceHeader:  header,
			MappedField:   "",
			Version:       previewVersion,
			ProcessStatus: model.ProcessPending,
			State:         state,
			UpdatedAt:     now,
		})
	}
	return columns
}

// MapColumn updates one column's target field. Only that column gets a new
// version; existing previews generated before the change are flagged stale via
// the session-level preview version comparison.
func (m *Manager) MapColumn(id string, index int, mappedField string) (*model.Session, error) {
	session, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(session.Columns) {
		return nil, ErrNotFound
	}
	now := time.Now().UTC()
	col := &session.Columns[index]
	col.MappedField = mappedField
	col.Version = col.Version + 1
	col.ProcessStatus = model.ProcessMapped
	col.State = model.ColumnStateStale
	col.UpdatedAt = now

	// A mapping change only invalidates the affected column; the parsed data
	// preview remains valid but this column must be re-confirmed.
	session.Confirmations = append(session.Confirmations, model.Confirmation{
		At:       now,
		Action:   "map_column",
		Operator: "operator",
		Note:     "column " + itoa(index) + " -> " + mappedField,
	})
	if err := m.persist(session); err != nil {
		return nil, err
	}
	return session, nil
}

// ConfirmColumn marks a single column's mapping as human-confirmed.
func (m *Manager) ConfirmColumn(id string, index int) (*model.Session, error) {
	session, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if index < 0 || index >= len(session.Columns) {
		return nil, ErrNotFound
	}
	now := time.Now().UTC()
	col := &session.Columns[index]
	col.ProcessStatus = model.ProcessConfirmed
	col.State = model.ColumnStateActive
	col.Version = session.PreviewVersion
	col.UpdatedAt = now
	session.Confirmations = append(session.Confirmations, model.Confirmation{
		At:       now,
		Action:   "confirm_column",
		Operator: "operator",
		Note:     "column " + itoa(index) + " confirmed",
	})
	if err := m.persist(session); err != nil {
		return nil, err
	}
	return session, nil
}

// BadRows returns the quarantined rows for a session.
func (m *Manager) BadRows(id string) ([]model.BadRow, error) {
	if _, err := m.Get(id); err != nil {
		return nil, err
	}
	return m.store.LoadBadRows(id)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
