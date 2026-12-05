package model

type ReminderState string

const (
	ReminderActive  ReminderState = "active"
	ReminderRevoked ReminderState = "revoked"
)

type MigrationStatus string

const (
	StatusPending    MigrationStatus = "pending"
	StatusInProgress MigrationStatus = "in_progress"
	StatusConfirmed  MigrationStatus = "confirmed"
	StatusBlocked    MigrationStatus = "blocked"
	StatusDismissed  MigrationStatus = "dismissed"
)

func (s MigrationStatus) Valid() bool {
	switch s {
	case StatusPending, StatusInProgress, StatusConfirmed, StatusBlocked, StatusDismissed:
		return true
	default:
		return false
	}
}

type ArgumentMapping struct {
	FromName string `json:"fromName"`
	ToName   string `json:"toName"`
	Value    any    `json:"value"`
}

// ReplacementSuggestion is advisory only. Automatic is false whenever a
// parameter cannot be mapped with reviewed metadata.
type ReplacementSuggestion struct {
	Available                bool              `json:"available"`
	ReplacementSymbolID      string            `json:"replacementSymbolId,omitempty"`
	ReplacementQualifiedName string            `json:"replacementQualifiedName,omitempty"`
	Automatic                bool              `json:"automatic"`
	Reason                   string            `json:"reason,omitempty"`
	MappedArguments          []ArgumentMapping `json:"mappedArguments,omitempty"`
	UnknownArguments         []string          `json:"unknownArguments,omitempty"`
	MissingRequiredArguments []string          `json:"missingRequiredArguments,omitempty"`
	Message                  string            `json:"message,omitempty"`
}

// CallSite is the resolved view of a call from a validated caller snapshot.
// SnapshotDefinition preserves the go-to-definition entry captured with the
// old call; ResolvedDefinition is where that stable SymbolID lives now.
type CallSite struct {
	ID                  string                `json:"id"`
	GroupID             string                `json:"groupId"`
	CallSnapshotID      string                `json:"callSnapshotId"`
	CallerID            string                `json:"callerId"`
	CallerVersion       string                `json:"callerVersion"`
	Language            string                `json:"language"`
	Package             string                `json:"package"`
	PackageVersion      string                `json:"packageVersion"`
	ReleaseBatch        string                `json:"releaseBatch"`
	SymbolID            string                `json:"symbolId"`
	SymbolQualifiedName string                `json:"symbolQualifiedName"`
	File                string                `json:"file"`
	Line                int                   `json:"line"`
	Column              int                   `json:"column,omitempty"`
	SnapshotDefinition  Definition            `json:"snapshotDefinition"`
	ResolvedDefinition  *Definition           `json:"resolvedDefinition,omitempty"`
	DefinitionRelocated bool                  `json:"definitionRelocated"`
	Arguments           []CallArgument        `json:"arguments,omitempty"`
	Suggestion          ReplacementSuggestion `json:"suggestion"`
}

type Reminder struct {
	ID              string        `json:"id"`
	CallSiteID      string        `json:"callSiteId"`
	GroupID         string        `json:"groupId"`
	CallerID        string        `json:"callerId"`
	SymbolID        string        `json:"symbolId"`
	State           ReminderState `json:"state"`
	Message         string        `json:"message"`
	CreatedAt       string        `json:"createdAt"`
	UpdatedAt       string        `json:"updatedAt"`
	RevokedAt       string        `json:"revokedAt,omitempty"`
	RevokedReason   string        `json:"revokedReason,omitempty"`
	RevokedBy       string        `json:"revokedBy,omitempty"`
	PreviousGroupID string        `json:"previousGroupId,omitempty"`
}

type StatusEvent struct {
	Status MigrationStatus `json:"status"`
	Actor  string          `json:"actor"`
	Note   string          `json:"note,omitempty"`
	At     string          `json:"at"`
}

type Group struct {
	ID                string          `json:"id"`
	Language          string          `json:"language"`
	Package           string          `json:"package"`
	PackageVersion    string          `json:"packageVersion"`
	ReleaseBatch      string          `json:"releaseBatch"`
	SymbolIDs         []string        `json:"symbolIds"`
	CallSiteIDs       []string        `json:"callSiteIds"`
	ReminderIDs       []string        `json:"reminderIds"`
	ActiveReminderIDs []string        `json:"activeReminderIds"`
	MigrationStatus   MigrationStatus `json:"migrationStatus"`
	StatusHistory     []StatusEvent   `json:"statusHistory,omitempty"`
	CreatedAt         string          `json:"createdAt"`
	UpdatedAt         string          `json:"updatedAt"`
}

type CallerState struct {
	CurrentVersion string `json:"currentVersion"`
	SnapshotID     string `json:"snapshotId"`
}

type SnapshotRecord struct {
	ID                 string `json:"id"`
	File               string `json:"file"`
	ContentSHA256      string `json:"contentSha256"`
	CallSnapshotID     string `json:"callSnapshotId"`
	CallSnapshotSHA256 string `json:"callSnapshotSha256"`
	ConfirmedBy        string `json:"confirmedBy"`
	CreatedAt          string `json:"createdAt"`
	GroupCount         int    `json:"groupCount"`
}

type State struct {
	SchemaVersion int                       `json:"schemaVersion"`
	Callers       map[string]CallerState    `json:"callers"`
	CallSites     map[string]CallSite       `json:"callSites"`
	Groups        map[string]Group          `json:"groups"`
	Reminders     map[string]Reminder       `json:"reminders"`
	Snapshots     map[string]SnapshotRecord `json:"snapshots"`
}

func NewState() *State {
	return &State{
		SchemaVersion: 1,
		Callers:       map[string]CallerState{},
		CallSites:     map[string]CallSite{},
		Groups:        map[string]Group{},
		Reminders:     map[string]Reminder{},
		Snapshots:     map[string]SnapshotRecord{},
	}
}
