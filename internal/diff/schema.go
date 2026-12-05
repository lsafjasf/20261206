package diff

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"

	"reviewgate/internal/model"
)

// diffSchema walks the generic JSON representation of a schema and reports
// leaf-level changes with stable JSON paths.
func diffSchema(root string, before, after map[string]any) []model.SchemaChange {
	changes := diffValue(root, before, after, before != nil, after != nil)
	if changes == nil {
		changes = []model.SchemaChange{}
	}
	sort.Slice(changes, func(i, j int) bool {
		if changes[i].Path != changes[j].Path {
			return changes[i].Path < changes[j].Path
		}
		return changes[i].Kind < changes[j].Kind
	})
	return changes
}

func diffValue(path string, before, after any, hasBefore, hasAfter bool) []model.SchemaChange {
	switch {
	case !hasBefore && !hasAfter:
		return nil
	case !hasBefore:
		return []model.SchemaChange{{Path: path, Kind: model.ChangeAdded, After: after}}
	case !hasAfter:
		return []model.SchemaChange{{Path: path, Kind: model.ChangeRemoved, Before: before}}
	case reflect.DeepEqual(before, after):
		return nil
	}

	beforeMap, beforeIsMap := before.(map[string]any)
	afterMap, afterIsMap := after.(map[string]any)
	if beforeIsMap && afterIsMap {
		keys := make(map[string]struct{}, len(beforeMap)+len(afterMap))
		for key := range beforeMap {
			keys[key] = struct{}{}
		}
		for key := range afterMap {
			keys[key] = struct{}{}
		}
		ordered := make([]string, 0, len(keys))
		for key := range keys {
			ordered = append(ordered, key)
		}
		sort.Strings(ordered)

		var changes []model.SchemaChange
		for _, key := range ordered {
			bv, bok := beforeMap[key]
			av, aok := afterMap[key]
			changes = append(changes, diffValue(childPath(path, key), bv, av, bok, aok)...)
		}
		return changes
	}

	beforeList, beforeIsList := before.([]any)
	afterList, afterIsList := after.([]any)
	if beforeIsList && afterIsList {
		var changes []model.SchemaChange
		n := max(len(beforeList), len(afterList))
		for i := 0; i < n; i++ {
			child := fmt.Sprintf("%s[%d]", path, i)
			var bv, av any
			bok, aok := i < len(beforeList), i < len(afterList)
			if bok {
				bv = beforeList[i]
			}
			if aok {
				av = afterList[i]
			}
			changes = append(changes, diffValue(child, bv, av, bok, aok)...)
		}
		return changes
	}

	return []model.SchemaChange{{Path: path, Kind: model.ChangeModified, Before: before, After: after}}
}

func childPath(parent, key string) string {
	if isSimpleKey(key) {
		return parent + "." + key
	}
	return parent + "[" + strconv.Quote(key) + "]"
}

func isSimpleKey(key string) bool {
	if key == "" {
		return false
	}
	for _, r := range key {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '$' {
			continue
		}
		return false
	}
	return true
}
