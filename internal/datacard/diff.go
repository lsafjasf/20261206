package datacard

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"time"
)

func SchemaHash(version SchemaVersion) string {
	payload, _ := json.Marshal(version.Fields)
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])[:16]
}

func FieldHash(field FieldSchema) string {
	payload, _ := json.Marshal(field)
	sum := sha256.Sum256(payload)
	return "sha256:" + hex.EncodeToString(sum[:])[:12]
}

func CompareSchemas(from, to SchemaVersion, now time.Time) SchemaDiff {
	diff := SchemaDiff{
		Dataset:         to.Dataset,
		FromVersion:     from.Version,
		ToVersion:       to.Version,
		GeneratedAt:     now,
		AddedFields:     []string{},
		RemovedFields:   []string{},
		ChangedFields:   []FieldChange{},
		UnitChanges:     []UnitChange{},
		BreakingChanges: []string{},
		Sources:         []SourceRef{from.ChangeSource, to.ChangeSource},
	}

	fromFields := make(map[string]FieldSchema, len(from.Fields))
	for _, field := range from.Fields {
		fromFields[field.Name] = field
	}
	toFields := make(map[string]FieldSchema, len(to.Fields))
	for _, field := range to.Fields {
		toFields[field.Name] = field
	}

	for _, field := range to.Fields {
		old, exists := fromFields[field.Name]
		if !exists {
			diff.AddedFields = append(diff.AddedFields, field.Name)
			continue
		}
		change := FieldChange{Name: field.Name, Change: "updated", Details: map[string]string{}}
		if old.Meaning != field.Meaning {
			change.Details["meaning"] = "changed"
		}
		if old.DataType != field.DataType {
			change.Details["data_type"] = fmt.Sprintf("%s -> %s", old.DataType, field.DataType)
		}
		if old.Sensitivity != field.Sensitivity {
			change.Details["sensitivity"] = fmt.Sprintf("%s -> %s", old.Sensitivity, field.Sensitivity)
		}
		if old.Owner != field.Owner {
			change.Details["owner"] = fmt.Sprintf("%s -> %s", old.Owner, field.Owner)
		}
		if old.Unit != field.Unit {
			unitChange := UnitChange{
				Field:    field.Name,
				FromUnit: old.Unit,
				ToUnit:   field.Unit,
				FromType: old.DataType,
				ToType:   field.DataType,
			}
			diff.UnitChanges = append(diff.UnitChanges, unitChange)
			change.Details["unit"] = fmt.Sprintf("%q -> %q", old.Unit, field.Unit)
			diff.BreakingChanges = append(diff.BreakingChanges,
				fmt.Sprintf("unit_changed:%s:%s->%s", field.Name, old.Unit, field.Unit))
		}
		if len(change.Details) > 0 {
			diff.ChangedFields = append(diff.ChangedFields, change)
		}
	}

	for _, field := range from.Fields {
		if _, exists := toFields[field.Name]; !exists {
			diff.RemovedFields = append(diff.RemovedFields, field.Name)
			diff.BreakingChanges = append(diff.BreakingChanges, "field_removed:"+field.Name)
		}
	}

	sort.Strings(diff.AddedFields)
	sort.Strings(diff.RemovedFields)
	sort.Slice(diff.ChangedFields, func(i, j int) bool { return diff.ChangedFields[i].Name < diff.ChangedFields[j].Name })
	sort.Slice(diff.UnitChanges, func(i, j int) bool { return diff.UnitChanges[i].Field < diff.UnitChanges[j].Field })
	sort.Strings(diff.BreakingChanges)
	return diff
}

func UnitChangeMap(diff *SchemaDiff) map[string]UnitChange {
	if diff == nil {
		return map[string]UnitChange{}
	}
	result := make(map[string]UnitChange, len(diff.UnitChanges))
	for _, change := range diff.UnitChanges {
		result[change.Field] = change
	}
	return result
}
