// Package diff compares prompt-version instructions, examples, and output
// schemas, then maps changed anchors to affected review samples.
package diff

import (
	"sort"

	"reviewgate/internal/model"
)

// Compare builds a deterministic diff and sample-impact comparison.
func Compare(base, candidate model.PromptVersion, rubric model.Rubric, samples []model.Sample) (model.Comparison, error) {
	baseHash, err := model.HashVersion(base)
	if err != nil {
		return model.Comparison{}, err
	}
	candidateHash, err := model.HashVersion(candidate)
	if err != nil {
		return model.Comparison{}, err
	}

	instructions, err := compareInstructions(base.Instructions, candidate.Instructions)
	if err != nil {
		return model.Comparison{}, err
	}
	examples, err := compareExamples(base.Examples, candidate.Examples)
	if err != nil {
		return model.Comparison{}, err
	}
	schema := diffSchema("$", base.OutputSchema, candidate.OutputSchema)

	anchors := collectAnchors(instructions, examples, schema)
	affected, unaffected := mapSamples(samples, anchors)

	unchanged := base.RubricID == candidate.RubricID && base.RubricID == rubric.ID
	cmp := model.Comparison{
		Diff: model.Diff{
			BaseVersionID:      base.ID,
			CandidateVersionID: candidate.ID,
			BaseHash:           baseHash,
			CandidateHash:      candidateHash,
			RubricID:           rubric.ID,
			RubricUnchanged:    unchanged,
			Instructions:       instructions,
			Examples:           examples,
			OutputSchema:       schema,
			Anchors:            anchors,
			HasDifferences:     len(anchors) > 0,
		},
		AffectedSamples:     affected,
		UnaffectedSampleIDs: unaffected,
		HasDifferences:      len(anchors) > 0,
	}
	return cmp, nil
}

func emptySet() model.ChangeSet {
	return model.ChangeSet{
		Added:    []model.FieldChange{},
		Removed:  []model.FieldChange{},
		Modified: []model.FieldChange{},
	}
}

func compareInstructions(base, candidate []model.Instruction) (model.ChangeSet, error) {
	return compareFields(indexInstructions(base), indexInstructions(candidate))
}

func compareExamples(base, candidate []model.Example) (model.ChangeSet, error) {
	return compareFields(indexExamples(base), indexExamples(candidate))
}

func compareFields[T any](base, candidate map[string]T) (model.ChangeSet, error) {
	out := emptySet()
	ids := unionKeys(base, candidate)
	for _, id := range ids {
		b, inBase := base[id]
		c, inCandidate := candidate[id]
		switch {
		case !inBase:
			hash, err := model.HashJSON(c)
			if err != nil {
				return out, err
			}
			out.Added = append(out.Added, model.FieldChange{
				Kind: model.ChangeAdded, ID: id, After: c, AfterHash: hash,
			})
		case !inCandidate:
			hash, err := model.HashJSON(b)
			if err != nil {
				return out, err
			}
			out.Removed = append(out.Removed, model.FieldChange{
				Kind: model.ChangeRemoved, ID: id, Before: b, BeforeHash: hash,
			})
		default:
			beforeHash, err := model.HashJSON(b)
			if err != nil {
				return out, err
			}
			afterHash, err := model.HashJSON(c)
			if err != nil {
				return out, err
			}
			if beforeHash == afterHash {
				continue
			}
			out.Modified = append(out.Modified, model.FieldChange{
				Kind: model.ChangeModified, ID: id,
				Before: b, After: c, BeforeHash: beforeHash, AfterHash: afterHash,
			})
		}
	}
	return out, nil
}

func indexInstructions(items []model.Instruction) map[string]model.Instruction {
	out := make(map[string]model.Instruction, len(items))
	for _, item := range items {
		out[item.ID] = item
	}
	return out
}

func indexExamples(items []model.Example) map[string]model.Example {
	out := make(map[string]model.Example, len(items))
	for _, item := range items {
		out[item.ID] = item
	}
	return out
}

func unionKeys[T any](a, b map[string]T) []string {
	keys := make(map[string]struct{}, len(a)+len(b))
	for k := range a {
		keys[k] = struct{}{}
	}
	for k := range b {
		keys[k] = struct{}{}
	}
	out := make([]string, 0, len(keys))
	for k := range keys {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func collectAnchors(instructions, examples model.ChangeSet, schema []model.SchemaChange) []string {
	anchors := make([]string, 0, len(instructions.Added)+len(instructions.Removed)+len(instructions.Modified)+
		len(examples.Added)+len(examples.Removed)+len(examples.Modified)+len(schema))
	for _, c := range allFieldChanges(instructions) {
		anchors = append(anchors, "instruction:"+c.ID)
	}
	for _, c := range allFieldChanges(examples) {
		anchors = append(anchors, "example:"+c.ID)
	}
	for _, c := range schema {
		anchors = append(anchors, "output:"+c.Path)
	}
	sort.Strings(anchors)
	return anchors
}

func allFieldChanges(sets ...model.ChangeSet) []model.FieldChange {
	out := make([]model.FieldChange, 0)
	for _, set := range sets {
		out = append(out, set.Added...)
		out = append(out, set.Removed...)
		out = append(out, set.Modified...)
	}
	return out
}
