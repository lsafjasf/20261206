package attach

import "time"

const (
	HashPrefix = "sha256:"

	StatusProcessing = "processing"
	StatusReady      = "ready"
	StatusAvailable  = "available"
	StatusTimeout    = "timeout"
	StatusDuplicate  = "duplicate"
	StatusDeleted    = "deleted"
	StatusFailed     = "failed"

	TaskRunning   = "running"
	TaskCompleted = "completed"
	TaskCanceled  = "canceled"

	ActionRemoved  = "removed"
	ActionRetained = "retained"
	ActionSkipped  = "skipped"

	CallbackUpload    = "upload_callback"
	CallbackDuplicate = "duplicate_report"
	CallbackCleanup   = "cleanup_report"
	SourceLocalMock   = "local-mock"
	SourceAgentRetry  = "agent-retry"
	SourceAPI         = "api"
	SourceCleanup     = "cleanup"
)

// Source records where a record or response came from. The flat provenance
// fields keep retry, task version and uploader attached to every copy.
type Source struct {
	Kind        string    `json:"kind,omitempty"`
	Name        string    `json:"name,omitempty"`
	Version     string    `json:"version,omitempty"`
	RequestID   string    `json:"request_id,omitempty"`
	ReceivedAt  time.Time `json:"received_at,omitempty"`
	FinishedAt  time.Time `json:"finished_at,omitempty"`
	Uploader    string    `json:"uploader,omitempty"`
	TaskVersion string    `json:"task_version,omitempty"`
	Channel     string    `json:"channel,omitempty"`
	RunID       string    `json:"run_id,omitempty"`
	Attempt     int       `json:"attempt,omitempty"`
	OriginRef   string    `json:"origin_ref,omitempty"`
}

// EvidenceEvent is a runtime-proof entry retained next to the entity it describes.
type EvidenceEvent struct {
	Kind      string         `json:"kind"`
	At        time.Time      `json:"at"`
	RunID     string         `json:"run_id,omitempty"`
	Attempt   int            `json:"attempt,omitempty"`
	LatencyMS int64          `json:"latency_ms,omitempty"`
	Detail    map[string]any `json:"detail,omitempty"`
}

type TaskRef struct {
	AttachmentID string    `json:"attachment_id"`
	CopyID       string    `json:"copy_id,omitempty"`
	AcquiredAt   time.Time `json:"acquired_at"`
}

type Task struct {
	ID          string          `json:"id"`
	Version     string          `json:"version"`
	Uploader    string          `json:"uploader,omitempty"`
	Status      string          `json:"status"`
	Source      Source          `json:"source"`
	Refs        []TaskRef       `json:"refs,omitempty"`
	CreatedAt   time.Time       `json:"created_at"`
	UpdatedAt   time.Time       `json:"updated_at"`
	CompletedAt *time.Time      `json:"completed_at,omitempty"`
	Evidence    []EvidenceEvent `json:"evidence,omitempty"`
}

type Attachment struct {
	ID              string    `json:"id"`
	StableKey       string    `json:"stable_key"`
	ContentHash     string    `json:"content_hash"`
	Size            int64     `json:"size"`
	TaskID          string    `json:"task_id,omitempty"`
	TaskVersion     string    `json:"task_version"`
	Uploader        string    `json:"uploader"`
	Filename        string    `json:"filename,omitempty"`
	MediaType       string    `json:"media_type,omitempty"`
	CopyIDs         []string  `json:"copy_ids"`
	CanonicalCopyID string    `json:"canonical_copy_id"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

type Receipt struct {
	ReceiptID   string            `json:"receipt_id"`
	RequestID   string            `json:"request_id"`
	ObjectKey   string            `json:"object_key"`
	ContentHash string            `json:"content_hash"`
	TaskID      string            `json:"task_id,omitempty"`
	TaskVersion string            `json:"task_version"`
	TaskStatus  string            `json:"task_status"`
	Source      Source            `json:"source"`
	DelayMS     int64             `json:"delay_ms"`
	RespondedAt time.Time         `json:"responded_at"`
	Extra       map[string]string `json:"extra,omitempty"`
}

// Copy is one retry-created upload replica. Multiple copies share one stable
// Attachment identity and one content-addressed blob reference.
type Copy struct {
	ID                 string          `json:"id"`
	AttachmentID       string          `json:"attachment_id"`
	StableID           string          `json:"stable_id"`
	StableKey          string          `json:"stable_key"`
	ContentHash        string          `json:"content_hash"`
	Size               int64           `json:"size"`
	Filename           string          `json:"filename,omitempty"`
	MediaType          string          `json:"media_type,omitempty"`
	TaskID             string          `json:"task_id"`
	TaskVersion        string          `json:"task_version"`
	Uploader           string          `json:"uploader"`
	Attempt            int             `json:"attempt"`
	AttemptID          string          `json:"attempt_id,omitempty"`
	TaskStatusAtUpload string          `json:"task_status_at_upload"`
	Status             string          `json:"status"`
	Source             Source          `json:"source"`
	Receipt            *Receipt        `json:"receipt,omitempty"`
	ReceiptID          string          `json:"receipt_id,omitempty"`
	ObjectKey          string          `json:"object_key,omitempty"`
	MockTaskStatus     string          `json:"mock_task_status,omitempty"`
	DelayMS            int64           `json:"delay_ms,omitempty"`
	IsCanonical        bool            `json:"is_canonical"`
	CleanupState       string          `json:"cleanup_state,omitempty"`
	DuplicateOf        string          `json:"duplicate_of,omitempty"`
	DuplicateIDs       []string        `json:"duplicate_ids,omitempty"`
	Evidence           []EvidenceEvent `json:"evidence,omitempty"`
	CreatedAt          time.Time       `json:"created_at"`
	UpdatedAt          time.Time       `json:"updated_at"`
	DeletedAt          *time.Time      `json:"deleted_at,omitempty"`
	DeleteReason       string          `json:"deleted_reason,omitempty"`
	DerivedCleanupID   string          `json:"derived_cleanup,omitempty"`
}

type RetainedSource struct {
	CopyID string `json:"copy_id"`
	Source Source `json:"source"`
	Reason string `json:"reason"`
}

type Callback struct {
	ID             string          `json:"id"`
	Kind           string          `json:"kind"`
	RunID          string          `json:"run_id,omitempty"`
	AttachmentID   string          `json:"attachment_id,omitempty"`
	UploadID       string          `json:"upload_id,omitempty"`
	StableID       string          `json:"stable_id,omitempty"`
	StableKey      string          `json:"stable_key,omitempty"`
	TaskID         string          `json:"task_id,omitempty"`
	TaskVersion    string          `json:"task_version,omitempty"`
	Uploader       string          `json:"uploader,omitempty"`
	Status         string          `json:"status,omitempty"`
	Duplicates     []*Copy         `json:"duplicates,omitempty"`
	RetainedCopyID string          `json:"retained_copy_id,omitempty"`
	RetainedSource *RetainedSource `json:"retained_source,omitempty"`
	Summary        string          `json:"summary"`
	Evidence       []EvidenceEvent `json:"evidence,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
}

type CleanupItem struct {
	CopyID       string     `json:"copy_id"`
	AttachmentID string     `json:"attachment_id"`
	ContentHash  string     `json:"content_hash"`
	Size         int64      `json:"size"`
	Action       string     `json:"action"`
	Reason       string     `json:"reason"`
	Source       Source     `json:"source"`
	BlobRefAfter int        `json:"blob_ref_after"`
	BlobDeleted  bool       `json:"blob_deleted"`
	ProtectedBy  []string   `json:"protected_by,omitempty"`
	RemovedAt    *time.Time `json:"removed_at,omitempty"`
}

type CleanupRecord struct {
	ID             string          `json:"id"`
	RunID          string          `json:"run_id"`
	DryRun         bool            `json:"dry_run"`
	StartedAt      time.Time       `json:"started_at"`
	FinishedAt     time.Time       `json:"finished_at"`
	Items          []CleanupItem   `json:"items"`
	RemovedCopies  int             `json:"removed_copies"`
	RetainedCopies int             `json:"retained_copies"`
	SkippedCopies  int             `json:"skipped_copies"`
	RemovedBytes   int64           `json:"removed_bytes"`
	BlobBytesFreed int64           `json:"blob_bytes_freed"`
	Evidence       []EvidenceEvent `json:"evidence,omitempty"`
}

type StateSnapshot struct {
	Version     int                    `json:"version"`
	GeneratedAt time.Time              `json:"generated_at"`
	Seq         map[string]int         `json:"seq"`
	Tasks       map[string]*Task       `json:"tasks"`
	Attachments map[string]*Attachment `json:"attachments"`
	Copies      map[string]*Copy       `json:"copies"`
	BlobRefs    map[string]int         `json:"blob_refs"`
}

type RecordEnvelope[T any] struct {
	Version     int       `json:"version"`
	GeneratedAt time.Time `json:"generated_at"`
	Items       []T       `json:"items"`
}

type ReportCheck struct {
	Name   string `json:"name"`
	Pass   bool   `json:"pass"`
	Detail string `json:"detail"`
}

type IdentityCheck struct {
	Case  string `json:"case"`
	IDOne string `json:"id_one"`
	IDTwo string `json:"id_two"`
	Same  bool   `json:"same"`
}

type DemoReport struct {
	OK                          bool              `json:"ok"`
	DataDir                     string            `json:"data_dir"`
	RunID                       string            `json:"run_id"`
	AttachmentID                string            `json:"attachment_id"`
	ContentHash                 string            `json:"content_hash"`
	CopyIDs                     []string          `json:"copy_ids"`
	ReconciledCopies            []string          `json:"reconciled_copies"`
	DeletedCopyID               string            `json:"deleted_copy_id"`
	ReadViaCanonicalAfterDelete bool              `json:"read_via_canonical_after_delete"`
	CleanupWhileRunning         *CleanupRecord    `json:"cleanup_while_running"`
	CleanupAfterComplete        *CleanupRecord    `json:"cleanup_after_complete"`
	FinalCallback               *Callback         `json:"final_callback"`
	MockRequestCount            int               `json:"mock_request_count"`
	IdentityChecks              []IdentityCheck   `json:"identity_checks"`
	Files                       map[string]string `json:"files"`
	Checks                      []ReportCheck     `json:"checks"`
}
