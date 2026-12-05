package service

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"arbiter/internal/domain"
	"arbiter/internal/store"
)

// ErrInvalid 表示请求字段不合法。
var ErrInvalid = errors.New("invalid request")

// Service 编排仲裁链、分步会话与消息投递。
type Service struct {
	store *store.Store
}

// New 创建服务。
func New(st *store.Store) *Service {
	return &Service{store: st}
}

func validKey(k domain.ChainKey) error {
	if k.ClaimID == "" || k.CitationID == "" || k.AnnotationVer == "" {
		return fmt.Errorf("%w: claimId, citationId and annotationVersion are required", ErrInvalid)
	}
	return nil
}

func validVerdict(v domain.Verdict) error {
	switch v {
	case domain.VerdictSupports, domain.VerdictRefutes, domain.VerdictUnclear:
		return nil
	default:
		return fmt.Errorf("%w: unknown verdict %q", ErrInvalid, v)
	}
}

// clone 通过 JSON 做深拷贝，保证快照与旧值不被后续修改影响。
func clone[T any](in T) T {
	data, err := json.Marshal(in)
	if err != nil {
		panic(fmt.Errorf("service: clone marshal: %w", err))
	}
	var out T
	if err := json.Unmarshal(data, &out); err != nil {
		panic(fmt.Errorf("service: clone unmarshal: %w", err))
	}
	return out
}

// CreateSessionRequest 创建分步提交会话。
type CreateSessionRequest struct {
	AnnotatorID string `json:"annotatorId"`
}

// CreateSession 开启一个分步提交会话。
func (s *Service) CreateSession(req CreateSessionRequest) (*domain.Session, error) {
	if req.AnnotatorID == "" {
		return nil, fmt.Errorf("%w: annotatorId is required", ErrInvalid)
	}
	session := &domain.Session{}
	err := s.store.Update(func(tx *store.Tx) error {
		now := time.Now().UTC()
		session.ID = tx.NewID("sess")
		session.AnnotatorID = req.AnnotatorID
		session.Status = domain.SessionOpen
		session.CreatedAt = now
		session.UpdatedAt = now
		tx.PutSession(session)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return session, nil
}

// GetSession 返回会话。
func (s *Service) GetSession(id string) (*domain.Session, error) {
	var found *domain.Session
	s.store.View(func(_ map[string]*domain.Item, sessions map[string]*domain.Session, _ []domain.OutboxEntry) {
		found = sessions[id]
	})
	if found == nil {
		return nil, fmt.Errorf("%w: session %s", store.ErrNotFound, id)
	}
	return clone(found), nil
}

// GetItem 返回单个仲裁项的完整仲裁链。
func (s *Service) GetItem(key domain.ChainKey) (*domain.Item, error) {
	if err := validKey(key); err != nil {
		return nil, err
	}
	var found *domain.Item
	s.store.View(func(items map[string]*domain.Item, _ map[string]*domain.Session, _ []domain.OutboxEntry) {
		found = items[store.KeyOf(key)]
	})
	if found == nil {
		return nil, fmt.Errorf("%w: item %s", store.ErrNotFound, store.KeyOf(key))
	}
	return clone(found), nil
}

// ListItems 按稳定顺序返回全部仲裁项。
func (s *Service) ListItems() []*domain.Item {
	out := make([]*domain.Item, 0)
	s.store.View(func(items map[string]*domain.Item, _ map[string]*domain.Session, _ []domain.OutboxEntry) {
		for _, k := range store.SortedItemKeys(items) {
			out = append(out, clone(items[k]))
		}
	})
	return out
}

// ListOutbox 返回已投递到 JSON 文件的消息。
func (s *Service) ListOutbox() []domain.OutboxEntry {
	var out []domain.OutboxEntry
	s.store.View(func(_ map[string]*domain.Item, _ map[string]*domain.Session, entries []domain.OutboxEntry) {
		out = clone(entries)
	})
	return out
}
