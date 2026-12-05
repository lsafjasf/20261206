package datacard

import (
	"fmt"
	"strings"
)

type SegmentPatchRequest struct {
	Actor  string     `json:"actor"`
	Value  string     `json:"value"`
	Reason string     `json:"reason"`
	Source *SourceRef `json:"source,omitempty"`
}

type ControlRequest struct {
	Version string     `json:"version"`
	Actor   string     `json:"actor"`
	Reason  string     `json:"reason"`
	Source  *SourceRef `json:"source,omitempty"`
}

func (s *Service) currentSegmentValue(field FieldSchema, key string, segment string, overrides map[string]Provenance) string {
	if override, ok := overrides[key]; ok {
		return override.Value
	}
	switch SegmentKey(segment) {
	case SegmentMeaning:
		return field.Meaning
	case SegmentSensitive:
		return string(field.Sensitivity)
	case SegmentOwner:
		return field.Owner
	case SegmentManualNote:
		return ""
	default:
		return ""
	}
}

func (s *Service) PatchSegment(datasetName, versionName, fieldName, segmentName string,
	request SegmentPatchRequest) (DataCard, SegmentRevision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if !ValidSegment(segmentName) {
		return DataCard{}, SegmentRevision{}, NewAPIError(400, "INVALID_SEGMENT",
			fmt.Sprintf("segment %q is not patchable", segmentName))
	}
	actor := strings.TrimSpace(request.Actor)
	if actor == "" {
		return DataCard{}, SegmentRevision{}, NewAPIError(400, "ACTOR_REQUIRED", "actor is required")
	}
	value := strings.TrimSpace(request.Value)
	if value == "" {
		return DataCard{}, SegmentRevision{}, NewAPIError(400, "VALUE_REQUIRED", "segment value is required")
	}
	if SegmentKey(segmentName) == SegmentSensitive && !ValidSensitivity(value) {
		return DataCard{}, SegmentRevision{}, NewAPIError(400, "INVALID_SENSITIVITY",
			"sensitivity must be one of public, internal, pii, financial, restricted")
	}

	_, version, err := s.requireVersionLocked(datasetName, versionName)
	if err != nil {
		return DataCard{}, SegmentRevision{}, err
	}
	var field *FieldSchema
	for i := range version.Fields {
		if version.Fields[i].Name == fieldName {
			field = &version.Fields[i]
			break
		}
	}
	if field == nil {
		return DataCard{}, SegmentRevision{}, NewAPIError(404, "FIELD_NOT_FOUND",
			fmt.Sprintf("field %q not found in %s/%s", fieldName, datasetName, versionName))
	}

	key := OverrideKey(datasetName, versionName, fieldName, segmentName)
	previousValue := s.currentSegmentValue(*field, key, segmentName, s.archive.Overrides)
	now := s.now()
	source := request.Source
	if source == nil {
		source = &SourceRef{
			Type:       "manual_control",
			ID:         s.nextIDLocked("manual-source"),
			URI:        "internal://datacard/control/segments",
			Note:       request.Reason,
			RecordedAt: now,
		}
	}
	if source.RecordedAt.IsZero() {
		source.RecordedAt = now
	}

	revisionID := s.nextIDLocked("rev")
	provenance := Provenance{
		Value:      value,
		Manual:     true,
		Source:     *source,
		UpdatedBy:  actor,
		UpdatedAt:  now,
		RevisionID: revisionID,
		Reason:     request.Reason,
	}
	s.archive.Overrides[key] = provenance

	card, err := s.rebuildCardLocked(datasetName, versionName,
		"segment_revision:"+segmentName, "segment_revised", true)
	if err != nil {
		return DataCard{}, SegmentRevision{}, err
	}

	revision := SegmentRevision{
		ID:            revisionID,
		Dataset:       datasetName,
		SchemaVersion: versionName,
		Field:         fieldName,
		Segment:       segmentName,
		Value:         value,
		PreviousValue: previousValue,
		Actor:         actor,
		Reason:        request.Reason,
		Source:        *source,
		CreatedAt:     now,
		Generation:    card.Generation,
	}
	s.archive.Revisions = append(s.archive.Revisions, revision)

	event := ControlEvent{
		ID:        s.nextIDLocked("evt"),
		Type:      "segment_revision",
		Dataset:   datasetName,
		Version:   versionName,
		Actor:     actor,
		Reason:    request.Reason,
		CreatedAt: now,
		Details: map[string]any{
			"field":       fieldName,
			"segment":     segmentName,
			"revision_id": revisionID,
			"generation":  card.Generation,
		},
		Source: *source,
	}
	s.archive.Events = append(s.archive.Events, event)

	card.Sources = appendUniqueSources(card.Sources, *source)
	s.archive.Cards[card.CardID] = card
	if err := s.persistLocked(); err != nil {
		return DataCard{}, SegmentRevision{}, err
	}
	return card, revision, nil
}

func (s *Service) ActivateVersion(datasetName, targetVersion string, request ControlRequest) (DataCard, ControlEvent, error) {
	return s.changeActiveVersion(datasetName, targetVersion, request, "schema_activation", false)
}

func (s *Service) RollbackVersion(datasetName, targetVersion string, request ControlRequest) (DataCard, ControlEvent, error) {
	return s.changeActiveVersion(datasetName, targetVersion, request, "schema_rollback", true)
}

func versionIndex(dataset DatasetSeed, version string) int {
	for i := range dataset.Versions {
		if dataset.Versions[i].Version == version {
			return i
		}
	}
	return -1
}

func (s *Service) changeActiveVersion(datasetName, targetVersion string, request ControlRequest,
	eventType string, requireOlder bool) (DataCard, ControlEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	actor := strings.TrimSpace(request.Actor)
	if actor == "" {
		return DataCard{}, ControlEvent{}, NewAPIError(400, "ACTOR_REQUIRED", "actor is required")
	}
	dataset, ok := s.archive.Datasets[datasetName]
	if !ok {
		return DataCard{}, ControlEvent{}, NewAPIError(404, "DATASET_NOT_FOUND",
			fmt.Sprintf("dataset %q not found", datasetName))
	}
	currentVersion := dataset.ActiveVersion
	if targetVersion == currentVersion {
		return DataCard{}, ControlEvent{}, NewAPIError(409, "ACTIVE_VERSION_UNCHANGED",
			fmt.Sprintf("version %q is already active", targetVersion))
	}
	targetIndex := versionIndex(dataset, targetVersion)
	if targetIndex < 0 {
		return DataCard{}, ControlEvent{}, NewAPIError(404, "SCHEMA_VERSION_NOT_FOUND",
			fmt.Sprintf("schema version %q not found", targetVersion))
	}
	currentIndex := versionIndex(dataset, currentVersion)
	if requireOlder && currentIndex >= 0 && targetIndex >= currentIndex {
		return DataCard{}, ControlEvent{}, NewAPIError(400, "ROLLBACK_TARGET_NOT_OLDER",
			"rollback target must be an earlier historical version")
	}

	now := s.now()
	source := request.Source
	if source == nil {
		source = &SourceRef{
			Type:       eventType,
			ID:         s.nextIDLocked("event-source"),
			URI:        "internal://datacard/control/schema-versions",
			Note:       request.Reason,
			RecordedAt: now,
		}
	}
	if source.RecordedAt.IsZero() {
		source.RecordedAt = now
	}

	var currentSchema *SchemaVersion
	for i := range dataset.Versions {
		if dataset.Versions[i].Version == currentVersion {
			currentSchema = &dataset.Versions[i]
			break
		}
	}
	details := map[string]any{"from_version": currentVersion, "to_version": targetVersion}
	if currentSchema != nil {
		targetSchema, _ := dataset.Version(targetVersion)
		diff := CompareSchemas(*currentSchema, *targetSchema, now)
		details["removed_fields"] = diff.RemovedFields
		details["unit_changes"] = diff.UnitChanges
		details["breaking_changes"] = diff.BreakingChanges
	}

	dataset.ActiveVersion = targetVersion
	s.archive.Datasets[datasetName] = dataset

	reason := eventType + ":" + currentVersion + "->" + targetVersion
	card, err := s.rebuildCardLocked(datasetName, targetVersion, reason, "recomputed", true)
	if err != nil {
		return DataCard{}, ControlEvent{}, err
	}
	s.applyActiveFlagsLocked(datasetName, targetVersion)

	event := ControlEvent{
		ID:        s.nextIDLocked("evt"),
		Type:      eventType,
		Dataset:   datasetName,
		Version:   targetVersion,
		Actor:     actor,
		Reason:    request.Reason,
		CreatedAt: now,
		Details:   details,
		Source:    *source,
	}
	s.archive.Events = append(s.archive.Events, event)
	card.Sources = appendUniqueSources(card.Sources, *source)
	s.archive.Cards[card.CardID] = card

	if err := s.persistLocked(); err != nil {
		return DataCard{}, ControlEvent{}, err
	}
	return card, event, nil
}

func (s *Service) RebuildCard(datasetName, versionName, actor string) (DataCard, ControlEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(actor) == "" {
		actor = "data-steward"
	}
	card, err := s.rebuildCardLocked(datasetName, versionName, "manual_rebuild", "recomputed", true)
	if err != nil {
		return DataCard{}, ControlEvent{}, err
	}
	now := s.now()
	source := SourceRef{Type: "manual_rebuild", ID: s.nextIDLocked("rebuild-source"),
		URI: "internal://datacard/control/rebuild", RecordedAt: now, Note: "人工触发重算"}
	event := ControlEvent{
		ID: s.nextIDLocked("evt"), Type: "card_rebuild", Dataset: datasetName, Version: versionName,
		Actor: actor, Reason: "recompute data card from current schema and local mock", CreatedAt: now,
		Details: map[string]any{"generation": card.Generation}, Source: source,
	}
	s.archive.Events = append(s.archive.Events, event)
	card.Sources = appendUniqueSources(card.Sources, source)
	s.archive.Cards[card.CardID] = card
	if err := s.persistLocked(); err != nil {
		return DataCard{}, ControlEvent{}, err
	}
	return card, event, nil
}

func (s *Service) PublishSchema(version SchemaVersion, actor string) (SchemaVersion, DataCard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if strings.TrimSpace(version.Dataset) == "" || strings.TrimSpace(version.Version) == "" {
		return SchemaVersion{}, DataCard{}, NewAPIError(400, "SCHEMA_IDENTITY_REQUIRED", "dataset and version are required")
	}
	if len(version.Fields) == 0 {
		return SchemaVersion{}, DataCard{}, NewAPIError(400, "FIELDS_REQUIRED", "schema must contain at least one field")
	}
	names := map[string]struct{}{}
	for _, field := range version.Fields {
		if strings.TrimSpace(field.Name) == "" {
			return SchemaVersion{}, DataCard{}, NewAPIError(400, "FIELD_NAME_REQUIRED", "field name is required")
		}
		if _, duplicate := names[field.Name]; duplicate {
			return SchemaVersion{}, DataCard{}, NewAPIError(400, "DUPLICATE_FIELD", "duplicate field name: "+field.Name)
		}
		names[field.Name] = struct{}{}
		if !ValidSensitivity(string(field.Sensitivity)) {
			return SchemaVersion{}, DataCard{}, NewAPIError(400, "INVALID_SENSITIVITY",
				"field "+field.Name+" has invalid sensitivity")
		}
		if strings.TrimSpace(field.Owner) == "" {
			return SchemaVersion{}, DataCard{}, NewAPIError(400, "OWNER_REQUIRED", "field "+field.Name+" requires owner")
		}
		if strings.TrimSpace(field.Meaning) == "" {
			return SchemaVersion{}, DataCard{}, NewAPIError(400, "MEANING_REQUIRED", "field "+field.Name+" requires meaning")
		}
	}

	dataset, exists := s.archive.Datasets[version.Dataset]
	if !exists {
		dataset = DatasetSeed{Dataset: version.Dataset, DisplayName: version.Dataset, ActiveVersion: version.Version}
	}
	if versionIndex(dataset, version.Version) >= 0 {
		return SchemaVersion{}, DataCard{}, NewAPIError(409, "SCHEMA_VERSION_EXISTS",
			fmt.Sprintf("version %q already exists", version.Version))
	}
	now := s.now()
	if version.PublishedAt.IsZero() {
		version.PublishedAt = now
	}
	if version.ChangeSource.Type == "" {
		version.ChangeSource = SourceRef{Type: "schema_publish", ID: s.nextIDLocked("schema-source"),
			URI: "internal://datacard/control/schemas", RecordedAt: now, Note: "控制接口发布"}
	}
	if version.ChangeSource.RecordedAt.IsZero() {
		version.ChangeSource.RecordedAt = now
	}
	if version.Status == "" {
		version.Status = "published"
	}
	dataset.Versions = append(dataset.Versions, version)
	if dataset.ActiveVersion == "" {
		dataset.ActiveVersion = version.Version
	}
	s.archive.Datasets[version.Dataset] = dataset

	key := CardKey(version.Dataset, version.Version)
	s.archive.CardGenerations[key] = 1
	card := BuildCard(dataset, version, 1, dataset.ActiveVersion == version.Version,
		"schema_published", "generated", s.seed, now, s.archive.Overrides)
	s.archive.Cards[key] = card

	event := ControlEvent{
		ID: s.nextIDLocked("evt"), Type: "schema_published", Dataset: version.Dataset,
		Version: version.Version, Actor: strings.TrimSpace(actor), Reason: version.ChangeSummary,
		CreatedAt: now, Details: map[string]any{"field_count": len(version.Fields)},
		Source: version.ChangeSource,
	}
	if event.Actor == "" {
		event.Actor = "data-steward"
	}
	s.archive.Events = append(s.archive.Events, event)
	if err := s.persistLocked(); err != nil {
		return SchemaVersion{}, DataCard{}, err
	}
	return version, card, nil
}
