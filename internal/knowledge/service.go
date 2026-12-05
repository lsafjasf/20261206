package knowledge

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const defaultWarnWindow = 72 * time.Hour

type Options struct {
	DataDir    string
	WarnWindow time.Duration
	Now        func() time.Time
}

type Service struct {
	mu          sync.Mutex
	store       *jsonStore
	baseNow     func() time.Time
	clockOffset time.Duration
	warnWindow  time.Duration

	catalog Catalog
	answers []Answer
	events  []LicenseEvent
	batches map[string]Batch
}

func NewService(opts Options) (*Service, error) {
	if strings.TrimSpace(opts.DataDir) == "" {
		return nil, errors.New("data directory is required")
	}
	window := opts.WarnWindow
	if window == 0 {
		window = defaultWarnWindow
	}
	if window < 0 {
		return nil, errors.New("warn window must be positive")
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}
	store, err := newJSONStore(opts.DataDir)
	if err != nil {
		return nil, err
	}
	svc := &Service{
		store:      store,
		baseNow:    nowFn,
		warnWindow: window,
		batches:    make(map[string]Batch),
	}

	loaded, err := store.load(catalogFile, &svc.catalog)
	if err != nil {
		return nil, err
	}
	if !loaded {
		svc.catalog = seedCatalog(svc.nowTime())
		if err := store.save(catalogFile, svc.catalog); err != nil {
			return nil, err
		}
	}
	if err := validateCatalog(svc.catalog); err != nil {
		return nil, err
	}
	if _, err := store.load(answersFile, &svc.answers); err != nil {
		return nil, err
	}
	if _, err := store.load(eventsFile, &svc.events); err != nil {
		return nil, err
	}
	batches, err := store.loadBatches()
	if err != nil {
		return nil, err
	}
	for _, batch := range batches {
		svc.batches[batch.BatchID] = batch
	}
	return svc, nil
}

func (s *Service) nowTime() time.Time {
	return s.baseNow().UTC().Add(s.clockOffset)
}

func (s *Service) WarnWindow() time.Duration {
	return s.warnWindow
}

func (s *Service) ListSources(ctx RequestContext) []SourceStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	return evaluateAll(s.catalog, ctx, s.nowTime(), s.warnWindow, s.answers)
}

func (s *Service) SourceStatus(sourceID string, ctx RequestContext) (SourceStatus, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, ok := s.sourceByID(sourceID)
	if !ok {
		return SourceStatus{}, notFound("source_not_found", "来源不存在")
	}
	return evaluateSource(src, s.catalog, ctx, s.nowTime(), s.warnWindow, s.answers), nil
}

func (s *Service) Warnings(ctx RequestContext, window time.Duration) WarningReport {
	s.mu.Lock()
	defer s.mu.Unlock()
	if window <= 0 {
		window = s.warnWindow
	}
	return buildWarningReport(s.catalog, ctx, s.nowTime(), window, s.answers)
}

func (s *Service) ListAnswers(limit int) []Answer {
	s.mu.Lock()
	defer s.mu.Unlock()
	if limit <= 0 {
		limit = 50
	}
	if limit > 500 {
		limit = 500
	}
	result := make([]Answer, 0, minInt(limit, len(s.answers)))
	for i := len(s.answers) - 1; i >= 0 && len(result) < limit; i-- {
		result = append(result, cloneAnswer(s.answers[i]))
	}
	return result
}

func (s *Service) GetAnswer(auditID string) (Answer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, answer := range s.answers {
		if answer.AuditID == auditID {
			return cloneAnswer(answer), nil
		}
	}
	return Answer{}, notFound("answer_not_found", "审计答案不存在")
}

func (s *Service) ListBatches() []Batch {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]Batch, 0, len(s.batches))
	for _, batch := range s.batches {
		result = append(result, cloneBatch(batch))
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].BatchID > result[j].BatchID
		}
		return result[i].CreatedAt.After(result[j].CreatedAt)
	})
	return result
}

func (s *Service) GetBatch(batchID string) (Batch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	batch, ok := s.batches[batchID]
	if !ok {
		return Batch{}, notFound("batch_not_found", "批次不存在")
	}
	return cloneBatch(batch), nil
}

func (s *Service) ListEvents() []LicenseEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	result := make([]LicenseEvent, len(s.events))
	for i := range s.events {
		result[len(s.events)-1-i] = cloneEvent(s.events[i])
	}
	return result
}

func (s *Service) MockState() MockState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return MockState{
		Now:             s.nowTime(),
		ClockOffsetSecs: int64(s.clockOffset.Seconds()),
		Revision:        s.catalog.Revision,
		SourceCount:     len(s.catalog.Sources),
		LicenseCount:    len(s.catalog.Licenses),
		AnswerCount:     len(s.answers),
		BatchCount:      len(s.batches),
		EventCount:      len(s.events),
	}
}

func (s *Service) sourceByID(id string) (Source, bool) {
	for _, src := range s.catalog.Sources {
		if src.ID == id {
			return src, true
		}
	}
	return Source{}, false
}

func (s *Service) persistCatalog() error {
	s.catalog.UpdatedAt = s.nowTime()
	s.catalog.Revision++
	if err := s.store.save(catalogFile, s.catalog); err != nil {
		return err
	}
	return nil
}

func (s *Service) persistAnswers() error {
	return s.store.save(answersFile, s.answers)
}

func (s *Service) persistEvents() error {
	return s.store.save(eventsFile, s.events)
}

func (s *Service) persistBatch(batch Batch) error {
	if err := s.store.saveBatch(batch); err != nil {
		return err
	}
	s.batches[batch.BatchID] = batch
	return nil
}

func (s *Service) recordEvent(event LicenseEvent) error {
	s.events = append(s.events, event)
	return s.persistEvents()
}

func validateCatalog(catalog Catalog) error {
	seenSources := make(map[string]struct{}, len(catalog.Sources))
	for _, src := range catalog.Sources {
		if strings.TrimSpace(src.ID) == "" {
			return errors.New("catalog contains a source with an empty id")
		}
		if _, ok := seenSources[src.ID]; ok {
			return fmt.Errorf("duplicate source id %q", src.ID)
		}
		seenSources[src.ID] = struct{}{}
	}
	seenLicenses := make(map[string]struct{}, len(catalog.Licenses))
	for _, lic := range catalog.Licenses {
		if strings.TrimSpace(lic.ID) == "" {
			return errors.New("catalog contains a license with an empty id")
		}
		if _, ok := seenLicenses[lic.ID]; ok {
			return fmt.Errorf("duplicate license id %q", lic.ID)
		}
		seenLicenses[lic.ID] = struct{}{}
		if _, ok := seenSources[lic.SourceID]; !ok {
			return fmt.Errorf("license %q points to unknown source %q", lic.ID, lic.SourceID)
		}
	}
	return nil
}

func notFound(code, message string) *APIError {
	return &APIError{Status: 404, Code: code, Message: message}
}

func badRequest(code, message string) *APIError {
	return &APIError{Status: 400, Code: code, Message: message}
}

func conflict(code, message string) *APIError {
	return &APIError{Status: 409, Code: code, Message: message}
}

func internalError(err error) *APIError {
	return &APIError{Status: 500, Code: "storage_error", Message: err.Error()}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

var fallbackIDCounter atomic.Uint64

func newID(prefix string) string {
	var raw [8]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return fmt.Sprintf("%s%d-%d", prefix, time.Now().UnixNano(), fallbackIDCounter.Add(1))
	}
	return prefix + time.Now().UTC().Format("20060102T150405") + "-" + hex.EncodeToString(raw[:])
}

func cloneSource(src Source) Source {
	src.AlternativeMaterials = cloneAlternatives(src.AlternativeMaterials)
	return src
}

func cloneAnswer(answer Answer) Answer {
	answer.Sources = append([]CitedSource(nil), answer.Sources...)
	for i := range answer.Sources {
		answer.Sources[i].Licenses = cloneLicenses(answer.Sources[i].Licenses)
		answer.Sources[i].Alternatives = cloneAlternatives(answer.Sources[i].Alternatives)
		answer.Sources[i].LicenseIDs = append([]string(nil), answer.Sources[i].LicenseIDs...)
	}
	answer.Warnings = append([]Warning(nil), answer.Warnings...)
	answer.Alternatives = cloneAlternatives(answer.Alternatives)
	answer.Conflicts = cloneConflicts(answer.Conflicts)
	return answer
}

func cloneBatch(batch Batch) Batch {
	batch.Snapshot = append([]SourceStatus(nil), batch.Snapshot...)
	for i := range batch.Snapshot {
		batch.Snapshot[i].ApplicableLicenses = cloneLicenses(batch.Snapshot[i].ApplicableLicenses)
		batch.Snapshot[i].AllLicenses = cloneLicenses(batch.Snapshot[i].AllLicenses)
		batch.Snapshot[i].Warnings = append([]Warning(nil), batch.Snapshot[i].Warnings...)
		batch.Snapshot[i].Alternatives = cloneAlternatives(batch.Snapshot[i].Alternatives)
		batch.Snapshot[i].Conflicts = cloneConflicts(batch.Snapshot[i].Conflicts)
		batch.Snapshot[i].AffectedAnswers = append([]AnswerRef(nil), batch.Snapshot[i].AffectedAnswers...)
	}
	batch.Confirmations = append([]Confirmation(nil), batch.Confirmations...)
	batch.Decisions = append([]Decision(nil), batch.Decisions...)
	return batch
}

func cloneEvent(event LicenseEvent) LicenseEvent {
	event.Before = cloneLicenses(event.Before)
	event.After = cloneLicenses(event.After)
	event.SourceIDs = append([]string(nil), event.SourceIDs...)
	event.AffectedAnswers = append([]AnswerRef(nil), event.AffectedAnswers...)
	event.Alternatives = cloneAlternatives(event.Alternatives)
	if event.Conflict != nil {
		copied := *event.Conflict
		copied.SourceIDs = append([]string(nil), copied.SourceIDs...)
		copied.LicenseIDs = append([]string(nil), copied.LicenseIDs...)
		copied.Licenses = cloneLicenses(copied.Licenses)
		event.Conflict = &copied
	}
	return event
}

func cloneConflicts(input []LicenseConflict) []LicenseConflict {
	result := make([]LicenseConflict, len(input))
	for i, conflict := range input {
		result[i] = conflict
		result[i].SourceIDs = append([]string(nil), conflict.SourceIDs...)
		result[i].LicenseIDs = append([]string(nil), conflict.LicenseIDs...)
		result[i].Licenses = cloneLicenses(conflict.Licenses)
	}
	return result
}
