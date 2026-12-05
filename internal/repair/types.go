package repair

import "citationrepair/internal/mockdata"

const schemaVersion = "citation-repair-delivery/v1"

// CheckResult records one HTTP readback attempt.
type CheckResult struct {
	URL           string   `json:"url"`
	CheckedAt     string   `json:"checked_at"`
	Method        string   `json:"method"`
	Reachable     bool     `json:"reachable"`
	StatusCode    int      `json:"status_code"`
	FinalURL      string   `json:"final_url"`
	RedirectChain []string `json:"redirect_chain"`
	Title         string   `json:"title,omitempty"`
	PublishedAt   string   `json:"published_at,omitempty"`
	ContentSHA256 string   `json:"content_sha256"`
	ContentLength int      `json:"content_length"`
}

// Evidence bundles every independent equivalence signal.
type Evidence struct {
	TitleSimilarity   float64  `json:"title_similarity"`
	ContentSimilarity float64  `json:"content_similarity"`
	DateMatch         bool     `json:"date_match"`
	DateDeltaDays     int      `json:"date_delta_days,omitempty"`
	IdentifierMatch   bool     `json:"identifier_match"`
	KeyFactMatches    int      `json:"key_fact_matches"`
	KeyFactTotal      int      `json:"key_fact_total"`
	RedirectValid     bool     `json:"redirect_valid"`
	MirrorIdentity    bool     `json:"mirror_identity,omitempty"`
	StrongEvidence    bool     `json:"strong_evidence"`
	Score             float64  `json:"score"`
	Signals           []string `json:"signals"`
	MissingEvidence   []string `json:"missing_evidence,omitempty"`
}

// Candidate pairs a source, its readback check and the evidence evaluation.
type Candidate struct {
	Source             mockdata.Source `json:"source"`
	Check              CheckResult     `json:"check"`
	Evidence           Evidence        `json:"evidence"`
	Decision           string          `json:"decision"`
	DecisionReason     string          `json:"decision_reason"`
	OriginalStatusCode int             `json:"-"`
}

// Repair is the per-citation audit record.
type Repair struct {
	Citation             mockdata.Citation `json:"citation"`
	DuplicateCitationIDs []string          `json:"duplicate_citation_ids,omitempty"`
	OriginalCheck        *CheckResult      `json:"original_check,omitempty"`
	Candidates           []Candidate       `json:"candidates"`
	SelectedCandidateID  string            `json:"selected_candidate_id,omitempty"`
	ReplacementURL       string            `json:"replacement_url,omitempty"`
	ReplacementReason    string            `json:"replacement_reason,omitempty"`
	VerificationStatus   string            `json:"verification_status"`
	Notes                []string          `json:"notes,omitempty"`
}

// Deduplication reports input vs unique counts with an audit trail.
type Deduplication struct {
	InputCitations             int           `json:"input_citations"`
	UniqueCitations            int           `json:"unique_citations"`
	RemovedCitations           []RemovedItem `json:"removed_citations,omitempty"`
	InputReasons               int           `json:"input_reasons"`
	UniqueReasons              int           `json:"unique_reasons"`
	RemovedCandidateDuplicates int           `json:"removed_candidate_duplicates"`
	RemovedDeliveryDuplicates  int           `json:"removed_delivery_duplicates"`
}

// RemovedItem explains why a duplicate was dropped.
type RemovedItem struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	URL       string `json:"url"`
	KeptID    string `json:"kept_id"`
	ReasonKey string `json:"reason_key"`
}

// Delivery is one fully processed answer.
type Delivery struct {
	AnswerID           string         `json:"answer_id"`
	Question           string         `json:"question"`
	Status             string         `json:"status"`
	OldAnswer          OldAnswer      `json:"old_answer"`
	RepairedAnswer     RepairedAnswer `json:"repaired_answer"`
	ReplacementReasons *[]string      `json:"replacement_reasons"`
	Repairs            []Repair       `json:"repairs"`
	Deduplication      Deduplication  `json:"deduplication"`
	UpdatedAt          string         `json:"updated_at"`
}

// OldAnswer preserves the input answer and any duplicates removed.
type OldAnswer struct {
	Text                      string              `json:"text"`
	Citations                 []mockdata.Citation `json:"citations"`
	RemovedDuplicateCitations []RemovedItem       `json:"removed_duplicate_citations,omitempty"`
}

// RepairedAnswer carries the rewritten text and annotated citations.
type RepairedAnswer struct {
	Text      string           `json:"text"`
	Citations []map[string]any `json:"citations"`
}

// Failure records an isolated per-citation failure without dropping siblings.
type Failure struct {
	AnswerID   string `json:"answer_id"`
	CitationID string `json:"citation_id"`
	Stage      string `json:"stage"`
	Error      string `json:"error"`
	At         string `json:"at"`
}

// Summary aggregates batch-level counters.
type Summary struct {
	AnswerTotal             int `json:"answer_total"`
	AnswerRepaired          int `json:"answer_repaired"`
	AnswerPartiallyRepaired int `json:"answer_partially_repaired"`
	AnswerUnverified        int `json:"answer_unverified"`
	AnswerOriginalValid     int `json:"answer_original_valid"`
	CitationTotal           int `json:"citation_total"`
	OriginalDead            int `json:"original_dead"`
	ReplacementVerified     int `json:"replacement_verified"`
	UnverifiedCitations     int `json:"unverified_citations"`
	CheckFailures           int `json:"check_failures"`
	PartialFailures         int `json:"partial_failures"`
}

// Document is the final JSON delivery.
type Document struct {
	SchemaVersion string     `json:"schema_version"`
	UID           string     `json:"uid"`
	BatchID       string     `json:"batch_id"`
	GeneratedAt   string     `json:"generated_at"`
	MockBaseURL   string     `json:"mock_base_url"`
	Summary       Summary    `json:"summary"`
	Deliveries    []Delivery `json:"deliveries"`
	Failures      []Failure  `json:"failures"`
}
