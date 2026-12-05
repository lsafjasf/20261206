package cluster

import (
	"testing"

	"datasentinel/internal/domain"
	"datasentinel/internal/fingerprint"
)

func sample(id, content string, origin domain.Origin, derived string, rel domain.RelationType) domain.Sample {
	return domain.Sample{
		ID: id, Content: content,
		Provenance: domain.Provenance{
			Origin: origin, Language: "en", DerivedFromID: derived, Relation: rel,
		},
		Fingerprint: fingerprint.Build(content),
		Status:      domain.StatusActive,
	}
}

func TestBuildClustersAndLeakPath(t *testing.T) {
	samples := []domain.Sample{
		sample("train-1", "the quick brown fox jumps over the lazy dog while the morning sun rises", domain.OriginTraining, "", ""),
		sample("online-1", "the rapid chestnut vixen leaps across the sluggish hound while the morning sun rises", domain.OriginOnline, "", ""),
		sample("online-2", "how do i configure dns records for a newly registered domain name", domain.OriginOnline, "", ""),
		sample("trans-1", "le rapide brun renard saute par-dessus le paresseux chien", domain.OriginOnline, "train-1", domain.RelationTranslate),
	}

	clusters := Build(samples)
	if len(clusters) != 2 {
		t.Fatalf("expected 2 clusters, got %d", len(clusters))
	}

	var contaminated *domain.Cluster
	for i := range clusters {
		if clusters[i].Contaminated {
			contaminated = &clusters[i]
		}
	}
	if contaminated == nil {
		t.Fatal("mixed-origin near-duplicate cluster must be flagged contaminated")
	}
	if contaminated.LeakPath == nil || contaminated.LeakPath.TrainingSampleID != "train-1" {
		t.Fatalf("leak path must point at training record, got %+v", contaminated.LeakPath)
	}
	if len(contaminated.Tree.Edges) == 0 {
		t.Fatal("evidence tree must contain edges with diff ranges")
	}
	if contaminated.Tree.RootID != "train-1" {
		t.Fatalf("root should prefer training origin, got %s", contaminated.Tree.RootID)
	}
}

func TestExactHashRelation(t *testing.T) {
	samples := []domain.Sample{
		sample("a", "exact same body of text here", domain.OriginTraining, "", ""),
		sample("b", "exact same body of text here", domain.OriginOnline, "", ""),
	}
	clusters := Build(samples)
	if len(clusters) != 1 {
		t.Fatalf("identical content must land in one cluster, got %d", len(clusters))
	}
	edge := clusters[0].Tree.Edges[0]
	if edge.Relation != domain.RelationExact || edge.Hamming != 0 {
		t.Fatalf("expected exact relation with zero hamming, got %+v", edge)
	}
}
