// Package model holds the domain types shared by the sniffing, parsing,
// session and transport layers.
package model

import "time"

// Encoding identifies a detected or manually selected character encoding.
type Encoding string

const (
	EncUTF8    Encoding = "utf-8"
	EncGBK     Encoding = "gbk"
	EncUTF16LE Encoding = "utf-16le"
	EncUTF16BE Encoding = "utf-16be"
	EncUnknown Encoding = "unknown"
)

// Session status values track the approval workflow.
const (
	StatusDraft            = "draft"
	StatusAwaitingApproval = "awaiting_approval"
	StatusApproved         = "approved"
	StatusRejected         = "rejected"
)

// Column process statuses (处理状态) describe the mapping workflow.
const (
	ProcessPending   = "pending"
	ProcessMapped    = "mapped"
	ProcessConfirmed = "confirmed"
	ProcessIgnored   = "ignored"
)

// Column states (状态) describe whether the column is in sync with the
// currently parsed preview.
const (
	ColumnStateActive = "active"
	ColumnStateStale  = "stale"
)

// Origin marks whether a parse configuration was chosen automatically or by a
// human operator.
type Origin string

const (
	OriginAuto   Origin = "auto"
	OriginManual Origin = "manual"
)

// DetectionEvidence records why the sniffer picked an encoding or delimiter.
type DetectionEvidence struct {
	Encoding        Encoding        `json:"encoding"`
	EncodingScore   float64         `json:"encodingScore"`
	EncodingReasons []string        `json:"encodingReasons"`
	Delimiter       string          `json:"delimiter"`
	DelimiterScore  float64         `json:"delimiterScore"`
	DelimiterStats  []DelimiterStat `json:"delimiterStats"`
	SampleRowCount  int             `json:"sampleRowCount"`
	DetectedAt      time.Time       `json:"detectedAt"`
}

// DelimiterStat is the field-count distribution observed for one candidate
// delimiter over the sampled rows.
type DelimiterStat struct {
	Delimiter      string      `json:"delimiter"`
	FieldCountHist map[int]int `json:"fieldCountHistogram"`
	RowsEvaluated  int         `json:"rowsEvaluated"`
	ModeFieldCount int         `json:"modeFieldCount"`
	ConsistentRows int         `json:"consistentRows"`
	Score          float64     `json:"score"`
}

// Column keeps per-column mapping plus its independently versioned workflow
// state. A header change touches only the affected column.
type Column struct {
	Index         int       `json:"index"`
	SourceHeader  string    `json:"sourceHeader"`
	MappedField   string    `json:"mappedField"`
	Version       int64     `json:"version"`
	ProcessStatus string    `json:"processStatus"`
	State         string    `json:"state"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

// Checkpoint is an immutable snapshot of a parse configuration and the preview
// it produced. Switching encoding or delimiter creates a new checkpoint;
// header-mapping changes mark existing checkpoints stale.
type Checkpoint struct {
	ID          string    `json:"id"`
	Version     int64     `json:"version"`
	Encoding    Encoding  `json:"encoding"`
	Delimiter   string    `json:"delimiter"`
	Origin      Origin    `json:"origin"`
	Note        string    `json:"note,omitempty"`
	CreatedAt   time.Time `json:"createdAt"`
	Stale       bool      `json:"stale"`
	Header      []string  `json:"header"`
	FieldCount  int       `json:"fieldCount"`
	RowCount    int       `json:"rowCount"`
	BadRowCount int       `json:"badRowCount"`
}

// Preview is the parsed result shown in the approval UI.
type Preview struct {
	Version     int64      `json:"version"`
	Encoding    Encoding   `json:"encoding"`
	Delimiter   string     `json:"delimiter"`
	Header      []string   `json:"header"`
	Rows        [][]string `json:"rows"`
	TotalRows   int        `json:"totalRows"`
	BadRowCount int        `json:"badRowCount"`
	GeneratedAt time.Time  `json:"generatedAt"`
}

// BadRow is a quarantined record that could not be parsed cleanly.
type BadRow struct {
	LineNumber    int       `json:"lineNumber"`
	Raw           string    `json:"raw"`
	Error         string    `json:"error"`
	Fields        []string  `json:"fields,omitempty"`
	QuarantinedAt time.Time `json:"quarantinedAt"`
}

// Confirmation records a human decision in the approval workflow.
type Confirmation struct {
	At        time.Time `json:"at"`
	Action    string    `json:"action"`
	Encoding  Encoding  `json:"encoding,omitempty"`
	Delimiter string    `json:"delimiter,omitempty"`
	Operator  string    `json:"operator"`
	Note      string    `json:"note,omitempty"`
}

// Session is the aggregate root for one import.
type Session struct {
	ID             string            `json:"id"`
	SourceFile     string            `json:"sourceFile"`
	Status         string            `json:"status"`
	PreviewVersion int64             `json:"previewVersion"`
	Columns        []Column          `json:"columns"`
	Checkpoints    []Checkpoint      `json:"checkpoints"`
	Current        *Checkpoint       `json:"current,omitempty"`
	Preview        *Preview          `json:"preview,omitempty"`
	Evidence       DetectionEvidence `json:"evidence"`
	Confirmations  []Confirmation    `json:"confirmations"`
	CreatedAt      time.Time         `json:"createdAt"`
	UpdatedAt      time.Time         `json:"updatedAt"`
	ArchivePath    string            `json:"archivePath"`
	BadRowsPath    string            `json:"badRowsPath"`
}
