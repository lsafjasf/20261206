package incident

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// Store 抽象持久化能力，由 store 包实现，避免循环依赖。
type Store interface {
	LoadCases() ([]IncidentCase, error)
	SaveReceipt(rc Receipt) error
	ReadReceipt(id string) (Receipt, error)
	ListReceipts() ([]string, error)
	SaveMismatch(flag MismatchFlag) error
	ListMismatches() ([]MismatchFlag, error)
}

// Service 编排检索、证据门控、回执与误匹配标记。
type Service struct {
	store  Store
	engine *Engine
	now    func() time.Time
}

func NewService(st Store, engine *Engine) *Service {
	return &Service{store: st, engine: engine, now: time.Now}
}

// Search 执行检索并把完整回执（含分析备注、来源快照、误匹配状态）写入 JSON。
func (s *Service) Search(req SearchRequest, analysisNotes string) (SearchResult, error) {
	cases, err := s.store.LoadCases()
	if err != nil {
		return SearchResult{}, err
	}
	result, _ := s.engine.Match(req, cases)
	result.GeneratedAt = s.now().UTC()
	result.ReceiptID = newID("rcpt")

	receipt := Receipt{
		ID:            result.ReceiptID,
		Request:       req,
		Result:        result,
		AnalysisNotes: analysisNotes,
		CreatedAt:     result.GeneratedAt,
	}
	if flags, ferr := s.store.ListMismatches(); ferr == nil {
		receipt.MismatchFlags = flags
	}
	if err := s.store.SaveReceipt(receipt); err != nil {
		return SearchResult{}, err
	}
	return result, nil
}

// FlagMismatch 记录人工误匹配，并让后续检索对该案例降权。
func (s *Service) FlagMismatch(receiptID, caseID, reason string) (MismatchFlag, error) {
	flag := MismatchFlag{
		ID:        newID("mm"),
		ReceiptID: receiptID,
		CaseID:    caseID,
		Reason:    reason,
		CreatedAt: s.now().UTC(),
	}
	if err := s.store.SaveMismatch(flag); err != nil {
		return MismatchFlag{}, err
	}
	s.engine.MarkMismatch(caseID)
	return flag, nil
}

// GetReceipt 读取历史回执。
func (s *Service) GetReceipt(id string) (Receipt, error) {
	return s.store.ReadReceipt(id)
}

// ListReceipts 列出回执 ID。
func (s *Service) ListReceipts() ([]string, error) {
	return s.store.ListReceipts()
}

// Cases 暴露案例库（供调试接口）。
func (s *Service) Cases() ([]IncidentCase, error) {
	return s.store.LoadCases()
}

func newID(prefix string) string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return prefix + "-fallback"
	}
	return prefix + "-" + hex.EncodeToString(b)
}
