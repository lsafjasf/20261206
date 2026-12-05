package tool

import (
	"context"
	"testing"

	"tooltrace/internal/digest"
)

func TestConflictSourcesSameContentDifferentIdentity(t *testing.T) {
	alpha := NewMock("search", "3.2.0", "source-alpha")
	beta := NewMock("search", "3.2.0", "source-beta")
	params := map[string]any{"q": "conflict-key"}

	alphaOut, err := alpha.Call(context.Background(), params)
	if err != nil {
		t.Fatalf("alpha call: %v", err)
	}
	betaOut, err := beta.Call(context.Background(), params)
	if err != nil {
		t.Fatalf("beta call: %v", err)
	}

	if alphaOut.Hops[0].SourceID == betaOut.Hops[0].SourceID {
		t.Fatal("conflict sample requires distinct source identities")
	}
	alphaDigest, err := digest.Content(alphaOut.Content)
	if err != nil {
		t.Fatalf("alpha digest: %v", err)
	}
	betaDigest, err := digest.Content(betaOut.Content)
	if err != nil {
		t.Fatalf("beta digest: %v", err)
	}
	if alphaDigest != betaDigest {
		t.Fatal("identical content from two sources must share a content digest")
	}
}

func TestProxyAppendsHopWithoutDroppingOrigin(t *testing.T) {
	origin := NewMock("search", "3.2.0", "source-primary")
	proxy := NewProxy("edge-proxy", "1.4.1", "source-proxy", origin)

	out, err := proxy.Call(context.Background(), map[string]any{"q": "x"})
	if err != nil {
		t.Fatalf("proxy call: %v", err)
	}
	if len(out.Hops) != 2 {
		t.Fatalf("expected origin + proxy hops, got %d", len(out.Hops))
	}
	if out.Hops[0].Stage != KindOrigin || out.Hops[1].Stage != KindProxy {
		t.Fatalf("unexpected chain stages: %+v", out.Hops)
	}
	if out.Hops[0].SourceID != "source-primary" {
		t.Fatal("proxy must preserve the original source hop")
	}
}
