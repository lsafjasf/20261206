package cluster

import (
	"sort"

	"datasentinel/internal/domain"
)

func buildTree(members []string, byID map[string]*domain.Sample, links []pairLink) domain.EvidenceTree {
	memberSet := make(map[string]bool, len(members))
	for _, id := range members {
		memberSet[id] = true
	}

	nodes := make([]domain.EvidenceNode, 0, len(members))
	for _, id := range members {
		s := byID[id]
		nodes = append(nodes, domain.EvidenceNode{
			SampleID: id, Origin: s.Provenance.Origin,
			Language: s.Provenance.Language, Status: s.Status, Version: s.Version,
		})
	}

	edges := make([]domain.EvidenceEdge, 0)
	for _, l := range links {
		if !memberSet[l.a] || !memberSet[l.b] {
			continue
		}
		edges = append(edges, domain.EvidenceEdge{
			FromID: l.a, ToID: l.b, Relation: l.relation,
			Hamming: l.hamming, SharedShingles: l.shared,
			TotalShingles: l.total, DiffRange: l.diffRange,
		})
	}
	sort.Slice(edges, func(i, j int) bool {
		if edges[i].FromID != edges[j].FromID {
			return edges[i].FromID < edges[j].FromID
		}
		return edges[i].ToID < edges[j].ToID
	})

	return domain.EvidenceTree{RootID: members[0], Nodes: nodes, Edges: edges}
}

// detectLeak flags contamination only when a cluster spans both the training
// set and online Q&A; the leak path walks every connecting edge.
func detectLeak(members []string, byID map[string]*domain.Sample, links []pairLink) (*domain.LeakPath, bool) {
	var trainingIDs, onlineIDs []string
	for _, id := range members {
		switch byID[id].Provenance.Origin {
		case domain.OriginTraining:
			trainingIDs = append(trainingIDs, id)
		case domain.OriginOnline:
			onlineIDs = append(onlineIDs, id)
		}
	}
	if len(trainingIDs) == 0 || len(onlineIDs) == 0 {
		return nil, false
	}
	sort.Slice(trainingIDs, func(i, j int) bool {
		si, sj := byID[trainingIDs[i]], byID[trainingIDs[j]]
		iDerived, jDerived := si.Provenance.DerivedFromID != "", sj.Provenance.DerivedFromID != ""
		if iDerived != jDerived {
			return !iDerived
		}
		return trainingIDs[i] < trainingIDs[j]
	})
	sort.Strings(onlineIDs)

	path := make([]string, 0, len(links)+1)
	seen := make(map[string]bool)
	add := func(step string) {
		if !seen[step] {
			path = append(path, step)
			seen[step] = true
		}
	}
	for _, l := range links {
		add(l.a + " --[" + string(l.relation) + ",hamming=" + itoa(l.hamming) + "]--> " + l.b)
	}

	return &domain.LeakPath{
		TrainingSampleID: trainingIDs[0],
		OnlineSampleIDs:  onlineIDs,
		Path:             path,
		Reason:           "training-set record shares exact/near-duplicate content with online Q&A inside the same cluster",
	}, true
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
