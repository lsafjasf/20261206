// Package cluster builds near-duplicate clusters from fingerprints and
// reconstructs evidence trees and training->online leak paths.
package cluster

import (
	"sort"

	"datasentinel/internal/diff"
	"datasentinel/internal/domain"
	"datasentinel/internal/fingerprint"
)

// HammingThreshold is the maximum SimHash bit distance considered a match.
const HammingThreshold = 12

// JaccardThreshold is the minimum normalized word-set overlap for a rewrite.
const JaccardThreshold = 0.15

type unionFind struct {
	parent map[string]string
}

func newUnionFind(ids []string) *unionFind {
	uf := &unionFind{parent: make(map[string]string, len(ids))}
	for _, id := range ids {
		uf.parent[id] = id
	}
	return uf
}

func (u *unionFind) find(x string) string {
	for u.parent[x] != x {
		u.parent[x] = u.parent[u.parent[x]]
		x = u.parent[x]
	}
	return x
}

func (u *unionFind) union(a, b string) {
	ra, rb := u.find(a), u.find(b)
	if ra != rb {
		u.parent[rb] = ra
	}
}

type pairLink struct {
	a, b          string
	relation      domain.RelationType
	hamming       int
	shared, total int
	diffRange     domain.DiffRange
}

// Build partitions samples into clusters. Singleton samples still get a
// cluster so every record is addressable through the same API.
func Build(samples []domain.Sample) []domain.Cluster {
	if len(samples) == 0 {
		return nil
	}
	ids := make([]string, len(samples))
	byID := make(map[string]*domain.Sample, len(samples))
	shingleSet := make(map[string][]uint64, len(samples))
	tokenSet := make(map[string][]string, len(samples))
	for i := range samples {
		s := &samples[i]
		ids[i] = s.ID
		byID[s.ID] = s
		tokens := fingerprint.Normalize(s.Content)
		shingleSet[s.ID] = fingerprint.Shingles(fingerprint.Normalize(s.Content))
		tokenSet[s.ID] = tokens
	}

	uf := newUnionFind(ids)
	var links []pairLink
	for i := 0; i < len(samples); i++ {
		for j := i + 1; j < len(samples); j++ {
			a, b := &samples[i], &samples[j]
			link, matched := evaluatePair(a, b, shingleSet[a.ID], shingleSet[b.ID], tokenSet[a.ID], tokenSet[b.ID])
			if matched {
				uf.union(a.ID, b.ID)
				links = append(links, link)
			}
		}
	}

	groups := make(map[string][]string)
	for _, id := range ids {
		root := uf.find(id)
		groups[root] = append(groups[root], id)
	}

	clusters := make([]domain.Cluster, 0, len(groups))
	for _, members := range groups {
		sort.Strings(members)
		rootID := pickRoot(members, byID)
		tree := buildTree(members, byID, links)
		c := domain.Cluster{
			ID:        "cluster-" + rootID,
			SampleIDs: members,
			Tree:      tree,
		}
		c.LeakPath, c.Contaminated = detectLeak(members, byID, links)
		clusters = append(clusters, c)
	}
	sort.Slice(clusters, func(i, j int) bool { return clusters[i].ID < clusters[j].ID })
	return clusters
}

func evaluatePair(a, b *domain.Sample, shA, shB []uint64, tokA, tokB []string) (pairLink, bool) {
	hamming := fingerprint.Hamming(a.Fingerprint.SimHash, b.Fingerprint.SimHash)
	shared, total := fingerprint.Jaccard(shA, shB)
	tokenOverlap := fingerprint.TokenJaccard(tokA, tokB)
	provenanceLinked := isProvenanceLinked(a, b)
	exact := a.Fingerprint.ContentSHA256 == b.Fingerprint.ContentSHA256

	matched := exact || hamming <= HammingThreshold || tokenOverlap >= JaccardThreshold || provenanceLinked
	if !matched {
		return pairLink{}, false
	}

	relation := domain.RelationRewrite
	switch {
	case exact:
		relation = domain.RelationExact
	case provenanceLinked:
		relation = domain.RelationTranslate
	}
	return pairLink{
		a: a.ID, b: b.ID, relation: relation, hamming: hamming,
		shared: shared, total: total,
		diffRange: diff.Compare(a.Content, b.Content),
	}, true
}

func isProvenanceLinked(a, b *domain.Sample) bool {
	return (a.Provenance.DerivedFromID == b.ID && a.Provenance.Relation == domain.RelationTranslate) ||
		(b.Provenance.DerivedFromID == a.ID && b.Provenance.Relation == domain.RelationTranslate)
}

// pickRoot prefers a training-origin record, then the earliest created one.
func pickRoot(members []string, byID map[string]*domain.Sample) string {
	sort.Slice(members, func(i, j int) bool {
		si, sj := byID[members[i]], byID[members[j]]
		// Original (non-derived) records outrank mock-generated copies.
		iDerived, jDerived := si.Provenance.DerivedFromID != "", sj.Provenance.DerivedFromID != ""
		if iDerived != jDerived {
			return !iDerived
		}
		ti, tj := si.Provenance.Origin != domain.OriginTraining, sj.Provenance.Origin != domain.OriginTraining
		if ti != tj {
			return !ti
		}
		if !si.CreatedAt.Equal(sj.CreatedAt) {
			return si.CreatedAt.Before(sj.CreatedAt)
		}
		return members[i] < members[j]
	})
	return members[0]
}
