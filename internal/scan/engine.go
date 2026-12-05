// Package scan turns validated caller snapshots into grouped deprecation
// call sites and reminders.
package scan

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"deprecatedapi/internal/callsnapshot"
	"deprecatedapi/internal/catalog"
	"deprecatedapi/internal/model"
)

type Engine struct {
	catalog *catalog.Catalog
	loader  *callsnapshot.Loader
}

func New(store *catalog.Catalog, loader *callsnapshot.Loader) *Engine {
	return &Engine{catalog: store, loader: loader}
}

func GroupID(language, pkg, packageVersion, releaseBatch string) string {
	return stableID("grp", language+"\x00"+pkg+"\x00"+packageVersion+"\x00"+releaseBatch)
}

func ReminderID(callSiteID string) string {
	return stableID("rem", callSiteID)
}

func stableID(prefix, value string) string {
	sum := sha256.Sum256([]byte(value))
	return prefix + "-" + hex.EncodeToString(sum[:])[:16]
}

type Result struct {
	CallSites map[string]model.CallSite
	Groups    map[string]model.Group
	Reminders map[string]model.Reminder
}

// Scan expects callerID -> caller version. It returns no data for calls that
// do not resolve to a deprecated symbol.
func (e *Engine) Scan(callerVersions map[string]string) (Result, error) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	result := Result{
		CallSites: map[string]model.CallSite{},
		Groups:    map[string]model.Group{},
		Reminders: map[string]model.Reminder{},
	}
	if len(callerVersions) == 0 {
		return result, nil
	}
	callerIDs := make([]string, 0, len(callerVersions))
	for id := range callerVersions {
		callerIDs = append(callerIDs, id)
	}
	sort.Strings(callerIDs)
	for _, callerID := range callerIDs {
		version := callerVersions[callerID]
		snapshotID, ok := e.loader.SnapshotID(callerID, version)
		if !ok {
			return Result{}, fmt.Errorf("caller %q has no snapshot for version %q", callerID, version)
		}
		validation, ok := e.loader.Validation(snapshotID)
		if !ok || !validation.Validated {
			return Result{}, fmt.Errorf("call snapshot %q was not validated", snapshotID)
		}
		snapshot, ok := e.loader.Snapshot(snapshotID)
		if !ok {
			return Result{}, fmt.Errorf("call snapshot %q is unavailable", snapshotID)
		}
		for _, call := range snapshot.Calls {
			if err := e.addCall(result, callerID, version, snapshot, call, now); err != nil {
				return Result{}, err
			}
		}
	}
	finalizeGroups(result.Groups)
	return result, nil
}

func (e *Engine) addCall(
	result Result,
	callerID, callerVersion string,
	snapshot model.CallSnapshot,
	call model.Call,
	now string,
) error {
	version, ok := e.catalog.VersionByPackage(call.Package, call.PackageVersion)
	if !ok {
		return fmt.Errorf("call %q references unknown repository version %s@%s",
			call.ID, call.Package, call.PackageVersion)
	}
	symbol, ok := e.catalog.Symbol(version.ID, call.SymbolID)
	if !ok {
		return fmt.Errorf("call %q references symbol %q missing from %s",
			call.ID, call.SymbolID, version.ID)
	}
	if !symbol.Deprecated() {
		return nil
	}
	releaseBatch := snapshot.ReleaseBatch
	if releaseBatch == "" {
		releaseBatch = version.ReleaseBatch
	}
	groupID := GroupID(call.Language, call.Package, call.PackageVersion, releaseBatch)
	callSiteID := callerID + "/" + call.ID
	resolved := symbol.Definition
	relocated := call.Definition.Key() != resolved.Key()
	callSite := model.CallSite{
		ID:                  callSiteID,
		GroupID:             groupID,
		CallSnapshotID:      snapshot.SnapshotID,
		CallerID:            callerID,
		CallerVersion:       callerVersion,
		Language:            call.Language,
		Package:             call.Package,
		PackageVersion:      call.PackageVersion,
		ReleaseBatch:        releaseBatch,
		SymbolID:            symbol.ID,
		SymbolQualifiedName: symbol.QualifiedName,
		File:                call.File,
		Line:                call.Line,
		Column:              call.Column,
		SnapshotDefinition:  call.Definition,
		ResolvedDefinition:  &resolved,
		DefinitionRelocated: relocated,
		Arguments:           append([]model.CallArgument(nil), call.Arguments...),
		Suggestion:          Suggest(version, symbol, call.Arguments),
	}
	result.CallSites[callSiteID] = callSite
	group, exists := result.Groups[groupID]
	if !exists {
		group = model.Group{
			ID:              groupID,
			Language:        call.Language,
			Package:         call.Package,
			PackageVersion:  call.PackageVersion,
			ReleaseBatch:    releaseBatch,
			MigrationStatus: model.StatusPending,
			CreatedAt:       now,
			UpdatedAt:       now,
		}
	}
	group.CallSiteIDs = append(group.CallSiteIDs, callSiteID)
	group.SymbolIDs = append(group.SymbolIDs, symbol.ID)
	reminderID := ReminderID(callSiteID)
	group.ReminderIDs = append(group.ReminderIDs, reminderID)
	group.ActiveReminderIDs = append(group.ActiveReminderIDs, reminderID)
	result.Groups[groupID] = group
	result.Reminders[reminderID] = model.Reminder{
		ID:         reminderID,
		CallSiteID: callSiteID,
		GroupID:    groupID,
		CallerID:   callerID,
		SymbolID:   symbol.ID,
		State:      model.ReminderActive,
		Message:    reminderMessage(symbol),
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	return nil
}

func reminderMessage(symbol model.Symbol) string {
	message := "deprecated API referenced"
	if symbol.Deprecation != nil && symbol.Deprecation.Message != "" {
		message = symbol.Deprecation.Message
	}
	if symbol.ReplacementSymbolID != "" {
		message += "; migrate before removal"
	}
	return message
}

func finalizeGroups(groups map[string]model.Group) {
	for id, group := range groups {
		group.CallSiteIDs = uniqueSorted(group.CallSiteIDs)
		group.SymbolIDs = uniqueSorted(group.SymbolIDs)
		group.ReminderIDs = uniqueSorted(group.ReminderIDs)
		group.ActiveReminderIDs = uniqueSorted(group.ActiveReminderIDs)
		groups[id] = group
	}
}

func uniqueSorted(values []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(values))
	for _, value := range values {
		if value == "" || seen[value] {
			continue
		}
		seen[value] = true
		out = append(out, value)
	}
	sort.Strings(out)
	return out
}

// Suggest never invents an argument mapping. A parameter is mapped only when
// its name exists in the replacement signature or carries an explicit MapsTo
// annotation in reviewed catalog metadata.
func Suggest(version model.RepositoryVersion, symbol model.Symbol, arguments []model.CallArgument) model.ReplacementSuggestion {
	if symbol.ReplacementSymbolID == "" {
		return model.ReplacementSuggestion{
			Available: false,
			Reason:    "no_replacement",
			Message:   "no replacement symbol is published; manual migration is required",
		}
	}
	replacement, ok := symbolIn(version.Symbols, symbol.ReplacementSymbolID)
	if !ok {
		return model.ReplacementSuggestion{
			Available:           true,
			ReplacementSymbolID: symbol.ReplacementSymbolID,
			Automatic:           false,
			Reason:              "replacement_not_found",
			Message:             "replacement symbol is not present in this repository version",
		}
	}
	result := model.ReplacementSuggestion{
		Available:                true,
		ReplacementSymbolID:      replacement.ID,
		ReplacementQualifiedName: replacement.QualifiedName,
		Automatic:                false,
		Reason:                   "safe_mapping",
	}
	oldParams := map[string]model.Parameter{}
	oldOrder := make([]model.Parameter, 0, len(symbol.Signature.Parameters))
	for _, parameter := range symbol.Signature.Parameters {
		oldParams[parameter.Name] = parameter
		oldOrder = append(oldOrder, parameter)
	}
	replacementParams := map[string]model.Parameter{}
	for _, parameter := range replacement.Signature.Parameters {
		replacementParams[parameter.Name] = parameter
	}
	used := map[string]bool{}
	for index, argument := range arguments {
		oldName := argument.Name
		if oldName == "" {
			if index < len(oldOrder) {
				oldName = oldOrder[index].Name
			}
		}
		if oldName == "" {
			result.UnknownArguments = append(result.UnknownArguments, "argument["+strconv.Itoa(index)+"]")
			continue
		}
		oldParam, known := oldParams[oldName]
		if !known {
			result.UnknownArguments = append(result.UnknownArguments, oldName)
			continue
		}
		targetName := oldParam.MapsTo
		if targetName == "" {
			if _, direct := replacementParams[oldName]; direct {
				targetName = oldName
			}
		}
		if targetName == "" {
			result.UnknownArguments = append(result.UnknownArguments, oldName)
			continue
		}
		if _, exists := replacementParams[targetName]; !exists {
			result.UnknownArguments = append(result.UnknownArguments, oldName)
			continue
		}
		result.MappedArguments = append(result.MappedArguments, model.ArgumentMapping{
			FromName: oldName,
			ToName:   targetName,
			Value:    argument.Value,
		})
		used[targetName] = true
	}
	for name, parameter := range replacementParams {
		if parameter.Required && !used[name] {
			result.MissingRequiredArguments = append(result.MissingRequiredArguments, name)
		}
	}
	sort.Strings(result.UnknownArguments)
	sort.Strings(result.MissingRequiredArguments)
	if len(result.UnknownArguments) > 0 || len(result.MissingRequiredArguments) > 0 {
		result.Reason = "manual_argument_mapping_required"
		result.Message = "unknown or missing arguments must be reviewed; no automatic replacement is available"
		return result
	}
	result.Automatic = true
	result.Message = "all arguments have reviewed one-to-one mappings"
	return result
}

func symbolIn(symbols []model.Symbol, id string) (model.Symbol, bool) {
	for _, symbol := range symbols {
		if symbol.ID == id {
			return symbol, true
		}
	}
	return model.Symbol{}, false
}

// ValidateCallSnapshotForGroups checks that every requested group still has
// at least one call in the validated call snapshot.
func ValidateCallSnapshotForGroups(snapshot model.CallSnapshot, callSites map[string]model.CallSite, groupIDs []string) error {
	if len(groupIDs) == 0 {
		return errors.New("at least one group is required")
	}
	groupCalls := map[string]bool{}
	for _, callSite := range callSites {
		if callSite.CallSnapshotID == snapshot.SnapshotID {
			for _, groupID := range groupIDs {
				if groupID == callSite.GroupID {
					groupCalls[groupID] = true
				}
			}
		}
	}
	for _, groupID := range groupIDs {
		if !groupCalls[groupID] {
			return fmt.Errorf("group %q has no call site in snapshot %q", groupID, snapshot.SnapshotID)
		}
	}
	return nil
}

func ArgumentsSummary(arguments []model.CallArgument) string {
	parts := make([]string, 0, len(arguments))
	for _, argument := range arguments {
		name := argument.Name
		if name == "" {
			name = "arg" + strconv.Itoa(argument.Position)
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, ",")
}
