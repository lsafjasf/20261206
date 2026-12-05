package session

import (
	"time"

	"csvimport/internal/model"
)

// Approve moves the session into the approved state. The current checkpoint
// and every confirmed column become the archived import decision.
func (m *Manager) Approve(id, operator, note string) (*model.Session, error) {
	return m.decide(id, model.StatusApproved, "approve", operator, note)
}

// Reject records a human rejection and keeps the session editable.
func (m *Manager) Reject(id, operator, note string) (*model.Session, error) {
	return m.decide(id, model.StatusRejected, "reject", operator, note)
}

func (m *Manager) decide(id, status, action, operator, note string) (*model.Session, error) {
	session, err := m.Get(id)
	if err != nil {
		return nil, err
	}
	if session.Status == model.StatusApproved || session.Status == model.StatusRejected {
		return nil, ErrAlreadyDecided
	}
	if session.Current == nil {
		return nil, ErrNoPreview
	}

	now := time.Now().UTC()
	session.Status = status
	session.UpdatedAt = now
	session.Confirmations = append(session.Confirmations, model.Confirmation{
		At:        now,
		Action:    action,
		Encoding:  session.Current.Encoding,
		Delimiter: session.Current.Delimiter,
		Operator:  operator,
		Note:      note,
	})

	// Approval freezes the columns into an active, confirmed snapshot.
	if status == model.StatusApproved {
		for i := range session.Columns {
			session.Columns[i].State = model.ColumnStateActive
			if session.Columns[i].ProcessStatus != model.ProcessIgnored {
				session.Columns[i].ProcessStatus = model.ProcessConfirmed
			}
		}
	}
	if err := m.persist(session); err != nil {
		return nil, err
	}
	return session, nil
}
