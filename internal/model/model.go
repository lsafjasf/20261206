// Package model defines the domain types for the evaluation-set deduplication
// cluster service. It is dependency-free so every other package can share the
// same persisted JSON shape.
package model

import (
	"errors"
	"sort"
	"strings"
	"time"
)

// Sentinel errors mapped to HTTP status codes by the API layer.
var (
	ErrValidation = errors.New("model: validation failed")
	ErrNotFound   = errors.New("model: not found")
	ErrConflict   = errors.New("model: conflict")
)

// SourceKind describes where a sample or rewrite came from.
type SourceKind string

const (
	SourceDataset SourceKind = "dataset"      // 评测数据集导入
	SourceImport  SourceKind = "import"       // 外部系统导入
	SourceManual  SourceKind = "manual"       // 人工受理录入
	SourceMock    SourceKind = "mock_rewrite" // 本地近义改写 mock 产出
	SourceAPI     SourceKind = "api"          // 其他 API 来源
)

// Source carries provenance. ParentID records rewrite lineage: a sample
// produced by paraphrasing another sample points at its parent.
type Source struct {
	Kind      SourceKind `json:"kind"`
	Ref       string     `json:"ref"`
	Batch     string     `json:"batch,omitempty"`
	AgentID   string     `json:"agentId,omitempty"`
	RequestID string     `json:"requestId,omitempty"`
	ParentID  string     `json:"parentId,omitempty"`
	URL       string     `json:"url,omitempty"`
	At        time.Time  `json:"at"`
}

// SampleStage is the process-driven intake stage of a sample.
type SampleStage string

const (
	StageReceived      SampleStage = "received"
	StageFingerprinted SampleStage = "fingerprinted"
	StageClustered     SampleStage = "clustered"
	StageFinalized     SampleStage = "finalized"
)

// FingerprintData is the semantic fingerprint bundle computed for a sample.
type FingerprintData struct {
	Normalized string `json:"normalized"`
	ExactHash  string `json:"exactHash"`
	SimHash    uint64 `json:"simHash"`
	TokenCount int    `json:"tokenCount"`
}

// Sample is one evaluation item entering the intake pipeline.
type Sample struct {
	ID          string          `json:"id"`
	Text        string          `json:"text"`
	Lang        string          `json:"lang"`
	Perms       []string        `json:"perms"`
	Source      Source          `json:"source"`
	Tags        []string        `json:"tags,omitempty"`
	Stage       SampleStage     `json:"stage"`
	Fingerprint FingerprintData `json:"fingerprint"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
}

// NormalizeLang collapses BCP-47-ish tags to their base language so that
// zh-CN / zh-Hans and en-US / en-GB compare equal.
func NormalizeLang(lang string) string {
	lang = strings.ToLower(strings.TrimSpace(lang))
	if i := strings.IndexAny(lang, "-_"); i >= 0 {
		lang = lang[:i]
	}
	return lang
}

// NormalizePerms returns the sorted, de-duplicated, lower-cased permission
// set. Permission differences are first-class dedup axes.
func NormalizePerms(perms []string) []string {
	seen := make(map[string]struct{}, len(perms))
	out := make([]string, 0, len(perms))
	for _, p := range perms {
		p = strings.ToLower(strings.TrimSpace(p))
		if p == "" {
			continue
		}
		if _, ok := seen[p]; ok {
			continue
		}
		seen[p] = struct{}{}
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// VariantKey is the capability-difference signature. Two samples with the same
// semantic fingerprint but different VariantKey must be split into different
// variant groups and may never be collapsed into one excluded duplicate.
func VariantKey(lang string, perms []string) string {
	return NormalizeLang(lang) + "|" + strings.Join(NormalizePerms(perms), ",")
}

// MemberRole is the role of a sample inside a cluster.
type MemberRole string

const (
	RoleRepresentative        MemberRole = "representative"         // 簇主代表（主变体组保留样本）
	RoleVariantRepresentative MemberRole = "variant_representative" // 语言/权限差异变体组代表（拆出保留）
	RoleDuplicate             MemberRole = "duplicate"              // 同变体组内被剔除的近似重复
)

// Disposition is the final handling outcome persisted in the original mapping.
type Disposition string

const (
	DispRetained        Disposition = "retained"         // 主代表，进入去重后评测集
	DispRetainedVariant Disposition = "retained_variant" // 差异变体代表，同样进入评测集
	DispExcluded        Disposition = "excluded"         // 作为重复剔除，保留理由与映射
)

// Exclusion reasons persisted for every excluded member.
const (
	ReasonExactText     = "exact_normalized_text"        // 规范化文本完全一致
	ReasonNearSemantic  = "near_semantic_fingerprint"    // 语义指纹近似（simhash/Jaccard）
	ReasonSourceRewrite = "source_rewrite_lineage"       // 来源为近义改写血缘
	ReasonSourceSameDoc = "source_same_document"         // 同一来源文档且文本高度重合
	ReasonSuperseded    = "superseded_by_representative" // 代表重选后被替换
	ReasonManual        = "manual_exclusion"             // 人工剔除
)

// ClusterStatus is the lifecycle state of a duplicate cluster.
type ClusterStatus string

const (
	ClusterProposed  ClusterStatus = "proposed"  // 聚类提案，等待受理决策
	ClusterFinalized ClusterStatus = "finalized" // 已完成保留/拆分决策
)

// ClusterMember is one sample's membership record inside a cluster.
type ClusterMember struct {
	SampleID    string      `json:"sampleId"`
	VariantKey  string      `json:"variantKey"`
	Lang        string      `json:"lang"`
	Perms       []string    `json:"perms"`
	Role        MemberRole  `json:"role"`
	Disposition Disposition `json:"disposition"`
	Reason      string      `json:"reason,omitempty"`
	Similarity  float64     `json:"similarity,omitempty"`
	LinkedBy    []string    `json:"linkedBy,omitempty"`
	JoinedAt    time.Time   `json:"joinedAt"`
	DecidedAt   *time.Time  `json:"decidedAt,omitempty"`
}

// VariantGroup is a set of members sharing one language+permission signature.
// It is the unit at which "keep one representative" is applied, so language
// and permission differences survive deduplication.
type VariantGroup struct {
	Key              string   `json:"key"`
	Lang             string   `json:"lang"`
	Perms            []string `json:"perms"`
	RepresentativeID string   `json:"representativeId"`
	MemberIDs        []string `json:"memberIds"`
	SplitOut         bool     `json:"splitOut,omitempty"`
	SplitClusterID   string   `json:"splitClusterId,omitempty"`
}

// DimensionDiff describes one preserved difference axis between a variant
// group and the cluster's primary variant group.
type DimensionDiff struct {
	Dimension string `json:"dimension"` // language | permissions
	SampleA   string `json:"sampleA"`
	SampleB   string `json:"sampleB"`
	From      string `json:"from"`
	To        string `json:"to"`
	Detail    string `json:"detail,omitempty"`
}

// ClusterEvent is an append-only version-history entry. Each cluster mutation
// increments Version and appends one event carrying the resulting version.
type ClusterEvent struct {
	Version   int       `json:"version"`
	At        time.Time `json:"at"`
	Action    string    `json:"action"`
	Actor     string    `json:"actor,omitempty"`
	Detail    string    `json:"detail"`
	SampleIDs []string  `json:"sampleIds,omitempty"`
}

// Cluster is a semantic-fingerprint + source-relation duplicate cluster.
type Cluster struct {
	ID               string          `json:"id"`
	Version          int             `json:"version"`
	Status           ClusterStatus   `json:"status"`
	PrimaryKey       string          `json:"primaryVariantKey"`
	RepresentativeID string          `json:"representativeId"`
	SeedSimHash      uint64          `json:"seedSimHash"`
	Members          []ClusterMember `json:"members"`
	Groups           []VariantGroup  `json:"groups"`
	Differences      []DimensionDiff `json:"differences,omitempty"`
	Events           []ClusterEvent  `json:"events"`
	CreatedAt        time.Time       `json:"createdAt"`
	UpdatedAt        time.Time       `json:"updatedAt"`
}

// MappingEntry is the persisted original mapping: every original sample ID
// maps to its cluster, variant group, role, disposition and exclusion reason.
type MappingEntry struct {
	SampleID         string      `json:"sampleId"`
	ClusterID        string      `json:"clusterId"`
	VariantKey       string      `json:"variantKey"`
	Lang             string      `json:"lang"`
	Perms            []string    `json:"perms"`
	Role             MemberRole  `json:"role"`
	Disposition      Disposition `json:"disposition"`
	Reason           string      `json:"reason,omitempty"`
	RepresentativeID string      `json:"representativeId"`
	ClusterVersion   int         `json:"clusterVersion"`
	UpdatedAt        time.Time   `json:"updatedAt"`
}

// RewriteStatus is the processing status of a mock rewrite job.
type RewriteStatus string

const (
	RewriteReady  RewriteStatus = "ready"
	RewriteFailed RewriteStatus = "failed"
)

// DiffScope records exactly which dimensions a near-synonym rewrite changed.
type DiffScope struct {
	Dimensions        []string `json:"dimensions"`
	TextChanged       bool     `json:"textChanged"`
	LangChanged       bool     `json:"langChanged"`
	PermsChanged      bool     `json:"permsChanged"`
	TokenAdded        []string `json:"tokenAdded,omitempty"`
	TokenRemoved      []string `json:"tokenRemoved,omitempty"`
	ChangedTokenCount int      `json:"changedTokenCount"`
	AddedPerms        []string `json:"addedPerms,omitempty"`
	RemovedPerms      []string `json:"removedPerms,omitempty"`
	Similarity        float64  `json:"similarity"`
}

// RewriteRecord is one local-mock near-synonym rewrite, retaining the diff
// scope, processing status and provenance.
type RewriteRecord struct {
	ID             string        `json:"id"`
	RequestID      string        `json:"requestId,omitempty"`
	Behavior       string        `json:"behavior"`
	Status         RewriteStatus `json:"status"`
	FailureReason  string        `json:"failureReason,omitempty"`
	Source         Source        `json:"source"`
	ParentSampleID string        `json:"parentSampleId"`
	OriginalText   string        `json:"originalText"`
	RewrittenText  string        `json:"rewrittenText,omitempty"`
	OriginalLang   string        `json:"originalLang"`
	RewrittenLang  string        `json:"rewrittenLang,omitempty"`
	OriginalPerms  []string      `json:"originalPerms"`
	RewrittenPerms []string      `json:"rewrittenPerms,omitempty"`
	DiffScope      DiffScope     `json:"diffScope"`
	CreatedAt      time.Time     `json:"createdAt"`
}
