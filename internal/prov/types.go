package prov

import "time"

// Artifact is one immutable version of a produced item. The same content
// registered under a different version is a distinct Artifact; an existing
// (ID, Version) pair can never be silently rebound to different content.
type Artifact struct {
	ID        string    `json:"id"`
	Version   int       `json:"version"`
	SHA256    string    `json:"sha256"`
	Size      int64     `json:"size"`
	CreatedAt time.Time `json:"createdAt"`
}

// Evidence is the run proof attached to an execution record.
type Evidence struct {
	Runner     string    `json:"runner"`
	ExitCode   int       `json:"exitCode"`
	StartedAt  time.Time `json:"startedAt"`
	FinishedAt time.Time `json:"finishedAt"`
	LogSHA256  string    `json:"logSha256,omitempty"`
}

// ArtifactRef pins an execution to an exact artifact version.
type ArtifactRef struct {
	ArtifactID string `json:"artifactId"`
	Version    int    `json:"version"`
	Role       string `json:"role"` // "input" or "output"
}

// Execution is a run record referencing exact artifact versions.
type Execution struct {
	ID        string        `json:"id"`
	TaskID    string        `json:"taskId"`
	Refs      []ArtifactRef `json:"refs"`
	Evidence  *Evidence     `json:"evidence,omitempty"`
	CreatedAt time.Time     `json:"createdAt"`
}

// Task is an active unit of work; intermediate artifacts it depends on
// cannot be deleted while it is active.
type Task struct {
	ID        string        `json:"id"`
	Active    bool          `json:"active"`
	DependsOn []ArtifactRef `json:"dependsOn"`
}

// VersionRelation records how two versions of one artifact relate.
type VersionRelation struct {
	ArtifactID string `json:"artifactId"`
	From       int    `json:"fromVersion"`
	To         int    `json:"toVersion"`
	Kind       string `json:"kind"` // "supersedes", "derived", "replay"
	Explicit   bool   `json:"explicit"`
}

// MissingEvidence describes an execution ref that lacks run evidence or
// points at an unknown artifact version.
type MissingEvidence struct {
	ExecutionID string `json:"executionId"`
	ArtifactID  string `json:"artifactId"`
	Version     int    `json:"version"`
	Reason      string `json:"reason"`
}

// Receipt is emitted for every replay, even when content is identical to a
// previously seen sample under a different version.
type Receipt struct {
	ID         string    `json:"id"`
	ArtifactID string    `json:"artifactId"`
	Version    int       `json:"version"`
	SHA256     string    `json:"sha256"`
	ReplayOf   string    `json:"replayOf"` // execution ID
	IssuedAt   time.Time `json:"issuedAt"`
}

// Operation is a resumable unit of background work with a checkpoint.
type Operation struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Total      int    `json:"total"`
	Done       int    `json:"done"`
	Status     string `json:"status"` // "pending", "running", "paused", "completed"
	Checkpoint string `json:"checkpoint,omitempty"`
}

// Snapshot is a point-in-time capture of the provenance graph.
type Snapshot struct {
	ID         string            `json:"id"`
	CreatedAt  time.Time         `json:"createdAt"`
	Artifacts  []Artifact        `json:"artifacts"`
	Executions []Execution       `json:"executions"`
	Relations  []VersionRelation `json:"relations"`
}
