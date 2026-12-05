package app

type EndpointSpec struct {
	Method  string `json:"method"`
	Path    string `json:"path"`
	Summary string `json:"summary"`
}

type FieldSpec struct {
	Name    string `json:"name"`
	Type    string `json:"type"`
	Summary string `json:"summary"`
}

type InterfaceVersion struct {
	Version        string         `json:"version"`
	Title          string         `json:"title"`
	Status         string         `json:"status"`
	Summary        string         `json:"summary"`
	Prefix         string         `json:"prefix"`
	Endpoints      []EndpointSpec `json:"endpoints"`
	ResponseFields []FieldSpec    `json:"responseFields"`
	Guarantees     []string       `json:"guarantees"`
}

type InterfaceDiffRow struct {
	Key   string `json:"key"`
	State string `json:"state"`
	V1    string `json:"v1"`
	V2    string `json:"v2"`
}

type InterfaceComparison struct {
	Current  string             `json:"current"`
	Versions []InterfaceVersion `json:"versions"`
	Diff     []InterfaceDiffRow `json:"diff"`
}

func InterfaceVersions() InterfaceComparison {
	v1 := InterfaceVersion{
		Version: "v1",
		Title:   "Stable group API",
		Status:  "stable",
		Summary: "Group-level generation and retry with an immutable baseline.",
		Prefix:  "/api/v1",
		Endpoints: []EndpointSpec{
			{Method: "POST", Path: "/runs", Summary: "Generate a group of paraphrases"},
			{Method: "GET", Path: "/runs", Summary: "List generation groups"},
			{Method: "GET", Path: "/runs/{runId}", Summary: "Read a group and current branch outputs"},
			{Method: "POST", Path: "/runs/{runId}/retry", Summary: "Retry failed branches only"},
			{Method: "GET", Path: "/archive", Summary: "Read permission-scoped JSON archive"},
		},
		ResponseFields: []FieldSpec{
			{Name: "baseline", Type: "object", Summary: "Immutable source, variants, model and failure definitions"},
			{Name: "branches[].currentAnswer", Type: "string", Summary: "Latest successful branch output"},
			{Name: "validation", Type: "object", Summary: "Protected fragment checks"},
		},
		Guarantees: []string{
			"Protected entities, numbers and commitments are validated.",
			"Retries never replace the baseline snapshot.",
			"Failed branches can be retried independently in a group request.",
		},
	}
	v2 := InterfaceVersion{
		Version: "v2",
		Title:   "Branch history API",
		Status:  "current",
		Summary: "Adds branch-addressed retries, attempt history and snapshot export.",
		Prefix:  "/api/v2",
		Endpoints: []EndpointSpec{
			{Method: "POST", Path: "/runs", Summary: "Generate a group of paraphrases"},
			{Method: "GET", Path: "/runs", Summary: "List generation groups"},
			{Method: "GET", Path: "/runs/{runId}", Summary: "Read a group with attempts and snapshots"},
			{Method: "GET", Path: "/runs/{runId}/snapshots", Summary: "Read the append-only snapshot log"},
			{Method: "POST", Path: "/runs/{runId}/branches/{branchId}/retry", Summary: "Retry exactly one failed branch"},
			{Method: "GET", Path: "/archive/download", Summary: "Download the permission-scoped archive JSON"},
		},
		ResponseFields: []FieldSpec{
			{Name: "baseline", Type: "object", Summary: "Immutable source, variants, model and failure definitions"},
			{Name: "branches[].attempts[]", Type: "array", Summary: "Every attempt with processing state and validation"},
			{Name: "branches[].currentAttemptId", Type: "string", Summary: "Explicit pointer to the current branch attempt"},
			{Name: "snapshots[]", Type: "array", Summary: "Append-only group snapshot log"},
			{Name: "validation.checks[]", Type: "array", Summary: "Per-fragment expected/found counts"},
		},
		Guarantees: []string{
			"Protected entities, numbers and commitments are validated.",
			"One retry only appends attempts for addressed branches.",
			"Every attempt produces an immutable snapshot.",
			"Archive exports reflect the caller's current permissions.",
		},
	}
	return InterfaceComparison{
		Current:  "v2",
		Versions: []InterfaceVersion{v1, v2},
		Diff: []InterfaceDiffRow{
			{Key: "Group create", State: "same", V1: "POST /runs", V2: "POST /runs"},
			{Key: "Immutable baseline", State: "same", V1: "baseline", V2: "baseline"},
			{Key: "Group retry", State: "changed", V1: "POST /runs/{runId}/retry", V2: "branch-addressed retry preferred"},
			{Key: "Branch retry", State: "added", V1: "not available", V2: "POST /runs/{runId}/branches/{branchId}/retry"},
			{Key: "Attempt history", State: "added", V1: "current output only", V2: "branches[].attempts[]"},
			{Key: "Snapshot log", State: "added", V1: "not available", V2: "GET /runs/{runId}/snapshots"},
			{Key: "Archive download", State: "added", V1: "inline response", V2: "GET /archive/download"},
			{Key: "Failure definitions", State: "same", V1: "baseline.failureDefinitions", V2: "baseline.failureDefinitions"},
		},
	}
}
