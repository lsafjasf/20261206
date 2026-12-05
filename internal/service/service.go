package service

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"claim-timeline/internal/domain"
)

type Clock func() time.Time

type Service struct {
	mu    sync.Mutex
	path  string
	clock Clock
	data  domain.StoreData
}

func New(path string, clock Clock) (*Service, error) {
	if clock == nil {
		clock = time.Now
	}
	service := &Service{path: path, clock: clock}
	if err := service.load(); err != nil {
		return nil, err
	}
	return service, nil
}

func (s *Service) Snapshot() domain.StoreData {
	s.mu.Lock()
	defer s.mu.Unlock()
	return deepCopy(s.data)
}

func (s *Service) GetClaim(id string) (*domain.Claim, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, claim := range s.data.Claims {
		if claim.ID == id {
			return deepCopy(claim), true
		}
	}
	return nil, false
}

func (s *Service) load() error {
	s.mu.Lock()
	defer s.mu.Unlock()

	content, err := os.ReadFile(s.path)
	if os.IsNotExist(err) {
		s.data = domain.StoreData{Version: 1, NextID: 1, LastUpdatedAt: s.clock()}
		return nil
	}
	if err != nil {
		return err
	}
	if len(content) == 0 {
		s.data = domain.StoreData{Version: 1, NextID: 1, LastUpdatedAt: s.clock()}
		return nil
	}
	if err := json.Unmarshal(content, &s.data); err != nil {
		return fmt.Errorf("parse %s: %w", s.path, err)
	}
	if s.data.NextID < 1 {
		s.data.NextID = 1
	}
	return nil
}

func (s *Service) saveLocked() error {
	s.data.LastUpdatedAt = s.clock()
	content, err := json.MarshalIndent(s.data, "", "  ")
	if err != nil {
		return err
	}
	content = append(content, '\n')
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	temporary := s.path + ".tmp"
	if err := os.WriteFile(temporary, content, 0o644); err != nil {
		return err
	}
	return os.Rename(temporary, s.path)
}

func (s *Service) nextID(prefix string) string {
	id := fmt.Sprintf("%s-%04d", prefix, s.data.NextID)
	s.data.NextID++
	return id
}

func (s *Service) addOperationLocked(action, actor, reason string, targetIDs []string, before, after any) domain.Operation {
	operation := domain.Operation{
		ID:        s.nextID("op"),
		Action:    action,
		Actor:     actor,
		Reason:    reason,
		At:        s.clock(),
		TargetIDs: append([]string(nil), targetIDs...),
		Before:    before,
		After:     after,
	}
	s.data.Operations = append(s.data.Operations, operation)
	return operation
}

func normalizeText(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	parts := strings.Fields(value)
	return strings.Join(parts, " ")
}

func timelineKey(eventTime *time.Time) string {
	if eventTime == nil {
		return "unknown"
	}
	return eventTime.UTC().Format(time.RFC3339)
}

func claimSignature(input domain.RecordInput) string {
	return strings.Join([]string{
		input.Subject.ID,
		input.EventType,
		input.Location,
		normalizeText(input.ClaimText),
	}, "|")
}

func deepCopy[T any](value T) T {
	content, _ := json.Marshal(value)
	var copied T
	_ = json.Unmarshal(content, &copied)
	return copied
}

func sortedEvidenceIDs(evidence []domain.Evidence) []string {
	ids := make([]string, 0, len(evidence))
	for _, item := range evidence {
		ids = append(ids, item.RecordID)
	}
	sort.Strings(ids)
	return ids
}

func newID() string {
	var bytes [8]byte
	if _, err := rand.Read(bytes[:]); err != nil {
		return fmt.Sprintf("id-%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(bytes[:])
}
