package tool

import "context"

// Proxy forwards calls to a downstream tool while appending its own hop to
// the evidence chain. The downstream origin hop is preserved untouched.
type Proxy struct {
	name     string
	version  string
	sourceID string
	next     Tool
}

func NewProxy(name, version, sourceID string, next Tool) *Proxy {
	return &Proxy{name: name, version: version, sourceID: sourceID, next: next}
}

func (p *Proxy) Name() string     { return p.name }
func (p *Proxy) Version() string  { return p.version }
func (p *Proxy) SourceID() string { return p.sourceID }

func (p *Proxy) Call(ctx context.Context, params map[string]any) (Output, error) {
	out, err := p.next.Call(ctx, params)
	if err != nil {
		return Output{}, err
	}
	hops := append([]Hop(nil), out.Hops...)
	hops = append(hops, Hop{
		Stage:    KindProxy,
		SourceID: p.sourceID,
		Version:  p.version,
		Note:     "forwarded from " + p.next.SourceID(),
	})
	return Output{
		Content: out.Content,
		Hops:    hops,
	}, nil
}
