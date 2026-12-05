// Package store 负责任务状态的本地 JSON 持久化，供恢复后重新校验使用。
package store

import (
	"path/filepath"

	"eventwake/domain"
	"eventwake/internal/jsonfile"
)

// DeadLetter 记录恢复后无法再生效的唤醒请求，保留来源、状态、版本与原因。
type DeadLetter struct {
	Request           domain.WakeRequest `json:"request"`
	Reason            string             `json:"reason"`
	RevalidateVersion int                `json:"revalidate_version"`
	At                string             `json:"at"`
}

// ProcessedRecord 是已处理/重复通知的只增归档，保留来源、处理状态与版本。
type ProcessedRecord struct {
	DedupKey string        `json:"dedup_key"`
	EventID  string        `json:"event_id"`
	Source   string        `json:"source"`
	Status   domain.Status `json:"status"`
	Version  int           `json:"version"`
	TenantID string        `json:"tenant_id"`
	AgentID  string        `json:"agent_id"`
}

// Store 管理调度器的本地文件。
type Store struct {
	PendingPath    string
	ProcessedPath  string
	DeadLetterPath string
}

// New 在 dir 下创建存储。
func New(dir string) *Store {
	return &Store{
		PendingPath:    filepath.Join(dir, "pending_requests.json"),
		ProcessedPath:  filepath.Join(dir, "processed_records.jsonl"),
		DeadLetterPath: filepath.Join(dir, "dead_letters.jsonl"),
	}
}

// SavePending 原子写入当前待唤醒请求（旧文件被整体替换）。
func (s *Store) SavePending(reqs []domain.WakeRequest) error {
	return jsonfile.WriteJSON(s.PendingPath, reqs)
}

// LoadPending 读取待唤醒请求；文件不存在时返回空切片。
func (s *Store) LoadPending() ([]domain.WakeRequest, error) {
	var reqs []domain.WakeRequest
	found, err := jsonfile.ReadJSON(s.PendingPath, &reqs)
	if err != nil {
		return nil, err
	}
	if !found {
		return []domain.WakeRequest{}, nil
	}
	return reqs, nil
}

// AppendProcessed 追加一条已处理/重复记录。
func (s *Store) AppendProcessed(r ProcessedRecord) error {
	return jsonfile.AppendJSONL(s.ProcessedPath, r)
}

// LoadProcessed 读取全部已处理记录，用于恢复去重集合。
func (s *Store) LoadProcessed() ([]ProcessedRecord, error) {
	return jsonfile.ReadJSONL[ProcessedRecord](s.ProcessedPath)
}

// AppendDeadLetter 追加一条死信。
func (s *Store) AppendDeadLetter(d DeadLetter) error {
	return jsonfile.AppendJSONL(s.DeadLetterPath, d)
}
