package domain

import "time"

// Verdict 是单个标注者对一条引用给出的判断。
type Verdict string

const (
	VerdictSupports Verdict = "supports"
	VerdictRefutes  Verdict = "refutes"
	VerdictUnclear  Verdict = "unclear"
)

// ItemState 是仲裁项在仲裁链上的当前状态。
type ItemState string

const (
	StateOpen       ItemState = "open"       // 仍在收集判断
	StateConflicted ItemState = "conflicted" // 存在互相矛盾的判断
	StateDecided    ItemState = "decided"    // 已有最终决定
	StateReopened   ItemState = "reopened"   // 决定后又有新证据，仅重开不覆盖
)

// ProcessingStatus 是证据/引用的处理状态，与业务状态分开记录。
type ProcessingStatus string

const (
	ProcReceived    ProcessingStatus = "received"
	ProcComparing   ProcessingStatus = "comparing"
	ProcConflicted  ProcessingStatus = "conflicted"
	ProcAccepted    ProcessingStatus = "accepted"
	ProcRejected    ProcessingStatus = "rejected"
	ProcQuarantined ProcessingStatus = "quarantined" // 决定后到达，隔离等待重开处理
)

// ChainKey 按主张、引用与标注版本唯一定位仲裁项。
type ChainKey struct {
	ClaimID       string `json:"claimId"`
	CitationID    string `json:"citationId"`
	AnnotationVer string `json:"annotationVersion"`
}

// Citation 保存引用内容与来源信息。
type Citation struct {
	ID      string `json:"id"`
	Source  string `json:"source"`
	Locator string `json:"locator,omitempty"`
	Snippet string `json:"snippet,omitempty"`
	Sha256  string `json:"sha256,omitempty"`
}

// Judgment 是一位标注者在某一版本下的一次判断；每次都独立保留。
type Judgment struct {
	ID               string           `json:"id"`
	AnnotatorID      string           `json:"annotatorId"`
	Verdict          Verdict          `json:"verdict"`
	Reason           string           `json:"reason"`
	Sources          []string         `json:"sources,omitempty"`
	ProcessingStatus ProcessingStatus `json:"processingStatus"`
	ReceivedAt       time.Time        `json:"receivedAt"`
	Superseded       bool             `json:"superseded,omitempty"`
}

// Decision 是仲裁最终决定；重开后会产生新决定，旧决定通过历史链保留。
type Decision struct {
	ID         string    `json:"id"`
	Outcome    Verdict   `json:"outcome"`
	Reason     string    `json:"reason"`
	ArbiterID  string    `json:"arbiterId"`
	DecidedAt  time.Time `json:"decidedAt"`
	ReplacedID string    `json:"replacedId,omitempty"`
}

// Dissent 记录对最终决定的异议，永不删除或改写。
type Dissent struct {
	ID          string    `json:"id"`
	AnnotatorID string    `json:"annotatorId"`
	Verdict     Verdict   `json:"verdict"`
	Reason      string    `json:"reason"`
	CreatedAt   time.Time `json:"createdAt"`
}

// RollbackPoint 记录回退点以及回退前的旧值。
type RollbackPoint struct {
	ID           string     `json:"id"`
	Reason       string     `json:"reason"`
	CreatedAt    time.Time  `json:"createdAt"`
	AppliedAt    *time.Time `json:"appliedAt,omitempty"`
	PrevState    ItemState  `json:"prevState"`
	PrevDecision *Decision  `json:"prevDecision,omitempty"`
	Snapshot     Item       `json:"snapshot"`
}

// ChainEvent 是仲裁链上的只追加事件。
type ChainEvent struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Detail     string    `json:"detail,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
}

// Item 是一个仲裁项的完整聚合状态。
type Item struct {
	Key              ChainKey         `json:"key"`
	Citation         Citation         `json:"citation"`
	State            ItemState        `json:"state"`
	ProcessingStatus ProcessingStatus `json:"processingStatus"`
	Judgments        []Judgment       `json:"judgments"`
	Decision         *Decision        `json:"decision,omitempty"`
	DecisionHistory  []Decision       `json:"decisionHistory,omitempty"`
	Dissents         []Dissent        `json:"dissents,omitempty"`
	RollbackPoints   []RollbackPoint  `json:"rollbackPoints,omitempty"`
	Events           []ChainEvent     `json:"events"`
	CreatedAt        time.Time        `json:"createdAt"`
	UpdatedAt        time.Time        `json:"updatedAt"`
}

// OutboxKind 标识投递到 JSON 文件的消息类型。
type OutboxKind string

const (
	OutboxDecision OutboxKind = "decision"
	OutboxDissent  OutboxKind = "dissent"
	OutboxRollback OutboxKind = "rollback"
	OutboxReopen   OutboxKind = "reopen"
)

// OutboxEntry 是投递到 JSON 文件的一条消息，携带发生前后的旧值。
type OutboxEntry struct {
	ID          string      `json:"id"`
	Kind        OutboxKind  `json:"kind"`
	Key         ChainKey    `json:"key"`
	OldValue    interface{} `json:"oldValue,omitempty"`
	Payload     interface{} `json:"payload"`
	PublishedAt time.Time   `json:"publishedAt"`
}
