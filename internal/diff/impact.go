package diff

import (
	"sort"

	"reviewgate/internal/model"
)

// mapSamples intersects each sample's declared references with the changed
// anchors. Samples with no intersection are explicitly listed as unaffected.
func mapSamples(samples []model.Sample, anchors []string) ([]model.AffectedSample, []string) {
	anchorSet := make(map[string]struct{}, len(anchors))
	for _, anchor := range anchors {
		anchorSet[anchor] = struct{}{}
	}

	affected := make([]model.AffectedSample, 0)
	unaffected := make([]string, 0)
	for _, sample := range samples {
		reasons := make([]string, 0, len(sample.References))
		for _, ref := range sample.References {
			if _, ok := anchorSet[ref]; ok {
				reasons = append(reasons, ref)
			}
		}
		sort.Strings(reasons)
		if len(reasons) == 0 {
			unaffected = append(unaffected, sample.ID)
			continue
		}
		affected = append(affected, model.AffectedSample{
			SampleID: sample.ID,
			Title:    sample.Title,
			Reasons:  reasons,
		})
	}
	return affected, unaffected
}
