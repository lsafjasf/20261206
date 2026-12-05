package domain

import "time"

// Origin describes where an evaluation sample entered the pipeline.
type Origin string

const (
	OriginTraining Origin = "training_set"
	OriginOnline   Origin = "online_qa"
)

// RelationType captures how two records in an evidence tree are connected.
type RelationType string

const (
	RelationExact     RelationType = "exact_hash"
	RelationRewrite   RelationType = "rewrite"
	RelationTranslate RelationType = "translation"
)

// SampleStatus is the processing/handling state of a record.
type SampleStatus string

const (
	StatusActive      SampleStatus = "active"
	StatusQuarantined SampleStatus = "quarantined"
	StatusWithdrawn   SampleStatus = "withdrawn"
)

// Fingerprint bundles the hashes used for exact and near-duplicate matching.
type Fingerprint struct {
	ContentSHA256 string `json:"content_sha256"`
	SimHash       uint64 `json:"sim_hash,string"`
	TokenCount    int    `json:"token_count"`
}

// Provenance tracks the lineage of a record, including translation ancestry.
type Provenance struct {
	Origin        Origin       `json:"origin"`
	SourceRef     string       `json:"source_ref"`
	Language      string       `json:"language"`
	DerivedFromID string       `json:"derived_from_id,omitempty"`
	Relation      RelationType `json:"relation,omitempty"`
}

// Sample is a single evaluation record with full version history.
type Sample struct {
	ID          string       `json:"id"`
	Content     string       `json:"content"`
	Provenance  Provenance   `json:"provenance"`
	Fingerprint Fingerprint  `json:"fingerprint"`
	Status      SampleStatus `json:"status"`
	Version     int          `json:"version"`
	BenchmarkID string       `json:"benchmark_id,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
	UpdatedAt   time.Time    `json:"updated_at"`
	History     []Revision   `json:"history"`
}

// Revision is an immutable point-in-time snapshot of a sample.
type Revision struct {
	Version   int          `json:"version"`
	Content   string       `json:"content"`
	Status    SampleStatus `json:"status"`
	Reason    string       `json:"reason"`
	Actor     string       `json:"actor"`
	UpdatedAt time.Time    `json:"updated_at"`
}

// EvidenceNode points at one record inside the evidence tree.
type EvidenceNode struct {
	SampleID string       `json:"sample_id"`
	Origin   Origin       `json:"origin"`
	Language string       `json:"language"`
	Status   SampleStatus `json:"status"`
	Version  int          `json:"version"`
}

// EvidenceEdge explains the relationship between two records and carries
// the quantified difference range.
type EvidenceEdge struct {
	FromID         string       `json:"from_id"`
	ToID           string       `json:"to_id"`
	Relation       RelationType `json:"relation"`
	Hamming        int          `json:"hamming_distance"`
	SharedShingles int          `json:"shared_shingles"`
	TotalShingles  int          `json:"total_shingles"`
	DiffRange      DiffRange    `json:"diff_range"`
}

// EvidenceTree is the full lineage view attached to a duplicate cluster.
type EvidenceTree struct {
	RootID string         `json:"root_id"`
	Nodes  []EvidenceNode `json:"nodes"`
	Edges  []EvidenceEdge `json:"edges"`
}

// Cluster groups a record and every exact / near duplicate of it.
type Cluster struct {
	ID           string       `json:"id"`
	SampleIDs    []string     `json:"sample_ids"`
	Tree         EvidenceTree `json:"evidence_tree"`
	LeakPath     *LeakPath    `json:"leak_path,omitempty"`
	Contaminated bool         `json:"contaminated"`
	Version      int          `json:"version"`
	UpdatedAt    time.Time    `json:"updated_at"`
}

// LeakPath marks how training material leaked into an online benchmark.
type LeakPath struct {
	TrainingSampleID string   `json:"training_sample_id"`
	OnlineSampleIDs  []string `json:"online_sample_ids"`
	Path             []string `json:"path"`
	Reason           string   `json:"reason"`
}

// Benchmark is a named evaluation set that references samples.
type Benchmark struct {
	ID             string     `json:"id"`
	Name           string     `json:"name"`
	SampleIDs      []string   `json:"sample_ids"`
	Affected       bool       `json:"affected"`
	NotifyEmails   []string   `json:"notify_emails"`
	LastNotifiedAt *time.Time `json:"last_notified_at,omitempty"`
}

// Notification is a withdrawal notice delivered to an affected benchmark.
type Notification struct {
	ID          string    `json:"id"`
	BenchmarkID string    `json:"benchmark_id"`
	ClusterID   string    `json:"cluster_id"`
	SampleIDs   []string  `json:"sample_ids"`
	Message     string    `json:"message"`
	CreatedAt   time.Time `json:"created_at"`
}
