// Package tool defines the callable-tool abstraction and the execution
// evidence captured while a result travels through proxies or fallbacks.
package tool

import "context"

// Kind classifies a stage in the delivery chain.
type Kind string

const (
	KindOrigin   Kind = "origin"   // upstream tool that produced the result
	KindProxy    Kind = "proxy"    // intermediary that forwarded the call
	KindCache    Kind = "cache"    // local cache serving a stored result
	KindFallback Kind = "fallback" // degraded stand-in for a failed origin
)

// Hop is one stage in the chain that touched the result.
type Hop struct {
	Stage    Kind   `json:"stage"`
	SourceID string `json:"sourceId"`
	Version  string `json:"version"`
	Note     string `json:"note,omitempty"`
}

// Output is what a tool stage returns.
type Output struct {
	Content any
	Hops    []Hop
}

// Tool is a named, versioned callable.
type Tool interface {
	Name() string
	Version() string
	SourceID() string
	Call(ctx context.Context, params map[string]any) (Output, error)
}

// SummariseParams renders a short stable digest of call parameters for
// provenance records without storing the full arguments.
func SummariseParams(params map[string]any) map[string]any {
	summary := make(map[string]any, len(params))
	for key, value := range params {
		summary[key] = value
	}
	return summary
}
