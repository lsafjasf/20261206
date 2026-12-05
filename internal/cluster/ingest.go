package cluster

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"dedupcluster/internal/fingerprint"
	"dedupcluster/internal/model"
)

// IngestRequest is one sample entering the process-driven intake.
type IngestRequest struct {
	ID         string       `json:"id"`
	Text       string       `json:"text"`
	Lang       string       `json:"lang"`
	Perms      []string     `json:"perms"`
	Source     model.Source `json:"source"`
	Tags       []string     `json:"tags"`
	AutoDecide bool         `json:"autoDecide"`
	Actor      string       `json:"actor"`
}

// StageStep is one entry in the per-sample pipeline trace.
type StageStep struct {
	Stage  model.SampleStage `json:"stage"`
	At     time.Time         `json:"at"`
	Detail string            `json:"detail"`
}

// IngestResult reports where a sample landed and which clusters changed.
type IngestResult struct {
	Sample             model.Sample      `json:"sample"`
	ClusterID          string            `json:"clusterId"`
	AffectedClusterIDs []string          `json:"affectedClusterIds"`
	VariantKey         string            `json:"variantKey"`
	Role               model.MemberRole  `json:"role"`
	Disposition        model.Disposition `json:"disposition"`
	Reason             string            `json:"reason,omitempty"`
	Idempotent         bool              `json:"idempotent"`
	AutoDecided        bool              `json:"autoDecided"`
	StageTrace         []StageStep       `json:"stageTrace"`
	Cluster            *model.Cluster    `json:"cluster"`
}

type candidate struct {
	cluster         *model.Cluster
	match           fingerprint.Match
	matchedSampleID string
	signals         []string
	rank            float64
}

// Ingest runs the full intake pipeline for one sample.
func (s *Service) Ingest(req IngestRequest) (*IngestResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	req.ID = strings.TrimSpace(req.ID)
	req.Text = strings.TrimSpace(req.Text)
	if req.ID == "" {
		return nil, fmt.Errorf("%w: id is required", ErrInvalidIngest)
	}
	if req.Text == "" {
		return nil, fmt.Errorf("%w: text is required for sample %s", ErrInvalidIngest, req.ID)
	}

	lang := model.NormalizeLang(req.Lang)
	if lang == "" {
		lang = "unknown"
	}
	perms := model.NormalizePerms(req.Perms)
	vk := model.VariantKey(lang, perms)
	fp := fingerprint.Compute(req.Text)
	now := s.now()

	if existing, ok := s.samples[req.ID]; ok {
		existingVK := model.VariantKey(existing.Lang, existing.Perms)
		if existing.Fingerprint.ExactHash == fp.ExactHash && existingVK == vk {
			return s.idempotentResultLocked(existing), nil
		}
		return nil, fmt.Errorf("%w: sample %s", ErrDuplicateID, req.ID)
	}

	source := req.Source
	if source.At.IsZero() {
		source.At = now
	}
	if source.Kind == "" {
		source.Kind = model.SourceManual
	}
	if source.Ref == "" {
		source.Ref = "intake"
	}

	smp := &model.Sample{
		ID:     req.ID,
		Text:   req.Text,
		Lang:   lang,
		Perms:  perms,
		Source: source,
		Tags:   append([]string{}, req.Tags...),
		Stage:  model.StageFingerprinted,
		Fingerprint: model.FingerprintData{
			Normalized: fp.Normalized,
			ExactHash:  fp.ExactHash,
			SimHash:    fp.SimHash,
			TokenCount: len(fp.Features),
		},
		CreatedAt: now,
		UpdatedAt: now,
	}
	// Register before clustering so role/reason assignment can resolve the
	// incoming sample (e.g. exact-hash reason against the representative).
	s.samples[smp.ID] = smp

	trace := []StageStep{
		{Stage: model.StageReceived, At: now, Detail: "受理校验通过，进入流程化入口"},
		{Stage: model.StageFingerprinted, At: now, Detail: fmt.Sprintf(
			"语义指纹已计算 exact=%s simhash=%016x features=%d", fp.ExactHash[:12], fp.SimHash, len(fp.Features))},
	}

	cand := s.findCandidateLocked(smp, fp)
	var cluster *model.Cluster
	var role model.MemberRole
	var disp model.Disposition
	var reason string

	if cand == nil {
		cluster, role, disp = s.createClusterLocked(smp, req.Actor, req.AutoDecide, now)
		trace = append(trace, StageStep{Stage: model.StageClustered, At: now,
			Detail: "无匹配簇，创建新重复簇 " + cluster.ID + "（主变体 " + vk + "）"})
	} else {
		cluster, role, disp, reason = s.attachLocked(smp, cand, req.Actor, req.AutoDecide, now)
		trace = append(trace, StageStep{Stage: model.StageClustered, At: now, Detail: fmt.Sprintf(
			"命中受影响簇 %s（信号=%s 文本分=%.3f），变体组=%s",
			cluster.ID, strings.Join(cand.signals, "+"), cand.match.Score, vk)})
	}

	if req.AutoDecide {
		smp.Stage = model.StageFinalized
		trace = append(trace, StageStep{Stage: model.StageFinalized, At: now,
			Detail: "自动受理决策完成：保留代表并固化剔除理由与原始映射"})
	} else {
		smp.Stage = model.StageClustered
	}
	smp.UpdatedAt = now

	if err := s.persistLocked(); err != nil {
		return nil, fmt.Errorf("cluster: persist intake: %w", err)
	}

	outCluster := cloneViaJSON(*cluster)
	return &IngestResult{
		Sample:             cloneViaJSON(*smp),
		ClusterID:          cluster.ID,
		AffectedClusterIDs: []string{cluster.ID},
		VariantKey:         vk,
		Role:               role,
		Disposition:        disp,
		Reason:             reason,
		AutoDecided:        req.AutoDecide,
		StageTrace:         trace,
		Cluster:            &outCluster,
	}, nil
}

func (s *Service) idempotentResultLocked(existing *model.Sample) *IngestResult {
	m := s.mappings[existing.ID]
	c := s.clusters[m.ClusterID]
	cc := cloneViaJSON(*c)
	return &IngestResult{
		Sample:             cloneViaJSON(*existing),
		ClusterID:          m.ClusterID,
		AffectedClusterIDs: []string{m.ClusterID},
		VariantKey:         m.VariantKey,
		Role:               m.Role,
		Disposition:        m.Disposition,
		Reason:             m.Reason,
		Idempotent:         true,
		AutoDecided:        c.Status == model.ClusterFinalized,
		StageTrace: []StageStep{
			{Stage: existing.Stage, At: existing.UpdatedAt, Detail: "相同样本 ID 与内容重复提交，幂等返回既有映射"},
		},
		Cluster: &cc,
	}
}

func (s *Service) findCandidateLocked(smp *model.Sample, incoming fingerprint.Fingerprint) *candidate {
	var best *candidate
	for _, c := range s.clusters {
		cand := s.evaluateClusterLocked(smp, incoming, c)
		if cand != nil && (best == nil || cand.rank > best.rank) {
			best = cand
		}
	}
	return best
}

func (s *Service) evaluateClusterLocked(smp *model.Sample, incoming fingerprint.Fingerprint, c *model.Cluster) *candidate {
	var best fingerprint.Match
	bestScore := -1.0
	bestID := ""
	sameSourceRef := false
	for _, m := range c.Members {
		ms := s.samples[m.SampleID]
		if ms == nil {
			continue
		}
		mm := fingerprint.Compare(incoming, fingerprint.Compute(ms.Text))
		if mm.Score > bestScore {
			bestScore = mm.Score
			best = mm
			bestID = m.SampleID
		}
		if smp.Source.Ref != "" && ms.Source.Ref == smp.Source.Ref {
			sameSourceRef = true
		}
	}

	signals := make([]string, 0, 4)
	if best.Exact {
		signals = append(signals, "exact_hash")
	} else if fingerprint.IsNear(best) {
		signals = append(signals, "semantic_fingerprint")
	}

	parentLinked := false
	if smp.Source.ParentID != "" {
		if pm, ok := s.mappings[smp.Source.ParentID]; ok && pm.ClusterID == c.ID {
			parentLinked = true
			signals = append(signals, "source_parent")
		}
	}
	sourceRef := sameSourceRef && (best.Exact || best.Score >= fingerprint.SourceFloor)
	if sourceRef {
		signals = append(signals, "source_ref")
	}

	textQualified := best.Exact || fingerprint.IsNear(best)
	if !textQualified && !parentLinked && !sourceRef {
		return nil
	}

	rank := best.Score
	if best.Exact {
		rank = 1
	}
	if parentLinked {
		if r := 0.92 + 0.05*best.Score; r > rank {
			rank = r
		}
	}
	if sourceRef && !parentLinked {
		if r := 0.35 + 0.35*best.Score; r > rank {
			rank = r
		}
	}
	return &candidate{cluster: c, match: best, matchedSampleID: bestID, signals: signals, rank: rank}
}

func (s *Service) createClusterLocked(smp *model.Sample, actor string, autoDecide bool, now time.Time) (*model.Cluster, model.MemberRole, model.Disposition) {
	vk := model.VariantKey(smp.Lang, smp.Perms)
	c := &model.Cluster{
		ID:               s.newClusterIDLocked(),
		Version:          1,
		Status:           model.ClusterProposed,
		PrimaryKey:       vk,
		RepresentativeID: smp.ID,
		SeedSimHash:      smp.Fingerprint.SimHash,
		CreatedAt:        now,
		UpdatedAt:        now,
		Members: []model.ClusterMember{{
			SampleID:    smp.ID,
			VariantKey:  vk,
			Lang:        smp.Lang,
			Perms:       append([]string{}, smp.Perms...),
			Role:        model.RoleRepresentative,
			Disposition: model.DispRetained,
			LinkedBy:    []string{"cluster_seed"},
			JoinedAt:    now,
		}},
		Groups: []model.VariantGroup{{
			Key:              vk,
			Lang:             smp.Lang,
			Perms:            append([]string{}, smp.Perms...),
			RepresentativeID: smp.ID,
			MemberIDs:        []string{smp.ID},
		}},
		Events: []model.ClusterEvent{{
			Version:   1,
			At:        now,
			Action:    "created",
			Actor:     actor,
			Detail:    "首个样本创建重复簇，代表样本 " + smp.ID,
			SampleIDs: []string{smp.ID},
		}},
	}
	if autoDecide {
		c.Status = model.ClusterFinalized
		t := now
		c.Members[0].DecidedAt = &t
		c.Events[0].Detail += "；自动受理决策完成"
	}
	s.clusters[c.ID] = c
	s.syncMappingsLocked(c)
	return c, model.RoleRepresentative, model.DispRetained
}

func (s *Service) attachLocked(smp *model.Sample, cand *candidate, actor string, autoDecide bool, now time.Time) (*model.Cluster, model.MemberRole, model.Disposition, string) {
	c := cand.cluster
	vk := model.VariantKey(smp.Lang, smp.Perms)
	linkedBy := append([]string{}, cand.signals...)
	if len(linkedBy) == 0 {
		linkedBy = []string{"semantic_fingerprint"}
	}
	c.Members = append(c.Members, model.ClusterMember{
		SampleID:   smp.ID,
		VariantKey: vk,
		Lang:       smp.Lang,
		Perms:      append([]string{}, smp.Perms...),
		Similarity: round3(cand.match.Score),
		LinkedBy:   linkedBy,
		JoinedAt:   now,
	})

	groupIdx := -1
	for i := range c.Groups {
		if c.Groups[i].Key == vk {
			groupIdx = i
			break
		}
	}

	var role model.MemberRole
	var disp model.Disposition
	var reason string

	if groupIdx == -1 {
		c.Groups = append(c.Groups, model.VariantGroup{
			Key:              vk,
			Lang:             smp.Lang,
			Perms:            append([]string{}, smp.Perms...),
			RepresentativeID: smp.ID,
			MemberIDs:        []string{smp.ID},
		})
		role = model.RoleVariantRepresentative
		disp = model.DispRetainedVariant
		for i := range c.Members {
			if c.Members[i].SampleID == smp.ID {
				c.Members[i].Role = role
				c.Members[i].Disposition = disp
				break
			}
		}
	} else {
		g := &c.Groups[groupIdx]
		g.MemberIDs = append(g.MemberIDs, smp.ID)
		if current, ok := s.samples[g.RepresentativeID]; ok && compareRepresentative(smp, current) > 0 {
			g.RepresentativeID = smp.ID
		}
		s.assignGroupRolesLocked(c, g, now)
		if g.Key == c.PrimaryKey {
			c.RepresentativeID = g.RepresentativeID
		}
		for i := range c.Members {
			if c.Members[i].SampleID == smp.ID {
				role = c.Members[i].Role
				disp = c.Members[i].Disposition
				reason = c.Members[i].Reason
				break
			}
		}
	}

	c.Differences = buildDifferencesLocked(c)

	c.Version++
	detail := fmt.Sprintf("样本 %s 经 [%s] 加入簇；变体组 %s", smp.ID, strings.Join(linkedBy, "+"), vk)
	if groupIdx == -1 {
		detail += "；检测到语言/权限差异，拆为独立变体组并保留代表"
	}
	c.Events = append(c.Events, model.ClusterEvent{
		Version:   c.Version,
		At:        now,
		Action:    "member_added",
		Actor:     actor,
		Detail:    detail,
		SampleIDs: []string{smp.ID},
	})
	c.UpdatedAt = now

	if autoDecide {
		c.Status = model.ClusterFinalized
		t := now
		for i := range c.Members {
			if c.Members[i].DecidedAt == nil {
				c.Members[i].DecidedAt = &t
			}
		}
	} else {
		c.Status = model.ClusterProposed
	}
	s.syncMappingsLocked(c)
	return c, role, disp, reason
}

// assignGroupRolesLocked sets roles/dispositions/reasons for every member of
// one variant group: the group representative is retained, everyone else is
// excluded with an explicit reason.
func (s *Service) assignGroupRolesLocked(c *model.Cluster, g *model.VariantGroup, now time.Time) {
	for i := range c.Members {
		m := &c.Members[i]
		if m.VariantKey != g.Key {
			continue
		}
		if m.SampleID == g.RepresentativeID {
			if g.Key == c.PrimaryKey {
				m.Role = model.RoleRepresentative
				m.Disposition = model.DispRetained
			} else {
				m.Role = model.RoleVariantRepresentative
				m.Disposition = model.DispRetainedVariant
			}
			m.Reason = ""
			if m.DecidedAt == nil {
				t := now
				m.DecidedAt = &t
			}
			continue
		}
		m.Role = model.RoleDuplicate
		m.Disposition = model.DispExcluded
		repSample := s.samples[g.RepresentativeID]
		memSample := s.samples[m.SampleID]
		m.Reason = s.reasonBetweenLocked(memSample, repSample)
		if m.DecidedAt == nil {
			t := now
			m.DecidedAt = &t
		}
	}
}

func (s *Service) reasonBetweenLocked(a, b *model.Sample) string {
	if a == nil || b == nil {
		return model.ReasonNearSemantic
	}
	if a.Fingerprint.ExactHash != "" && a.Fingerprint.ExactHash == b.Fingerprint.ExactHash {
		return model.ReasonExactText
	}
	if a.Source.ParentID == b.ID || b.Source.ParentID == a.ID {
		return model.ReasonSourceRewrite
	}
	mm := fingerprint.Compare(fingerprint.Compute(a.Text), fingerprint.Compute(b.Text))
	if fingerprint.IsNear(mm) {
		return model.ReasonNearSemantic
	}
	if a.Source.Ref != "" && a.Source.Ref == b.Source.Ref && mm.Score >= fingerprint.SourceFloor {
		return model.ReasonSourceSameDoc
	}
	return model.ReasonNearSemantic
}

// compareRepresentative orders candidates for the retained representative.
// Original curated sources outrank mock rewrites; then earlier ingestion,
// then richer (longer normalized) text, then lexicographic ID.
func compareRepresentative(a, b *model.Sample) int {
	if wa, wb := sourceWeight(a), sourceWeight(b); wa != wb {
		if wa > wb {
			return 1
		}
		return -1
	}
	if !a.CreatedAt.Equal(b.CreatedAt) {
		if a.CreatedAt.Before(b.CreatedAt) {
			return 1
		}
		return -1
	}
	if la, lb := len(a.Fingerprint.Normalized), len(b.Fingerprint.Normalized); la != lb {
		if la > lb {
			return 1
		}
		return -1
	}
	if a.ID != b.ID {
		if a.ID < b.ID {
			return 1
		}
		return -1
	}
	return 0
}

func sourceWeight(s *model.Sample) int {
	switch s.Source.Kind {
	case model.SourceDataset, model.SourceImport, model.SourceManual:
		return 30
	case model.SourceAPI:
		return 20
	case model.SourceMock:
		return 10
	default:
		return 5
	}
}

func buildDifferencesLocked(c *model.Cluster) []model.DimensionDiff {
	var primary *model.VariantGroup
	for i := range c.Groups {
		if c.Groups[i].Key == c.PrimaryKey {
			primary = &c.Groups[i]
			break
		}
	}
	if primary == nil {
		return nil
	}
	diffs := make([]model.DimensionDiff, 0)
	for i := range c.Groups {
		g := &c.Groups[i]
		if g.Key == c.PrimaryKey || g.SplitOut {
			continue
		}
		if g.Lang != primary.Lang {
			diffs = append(diffs, model.DimensionDiff{
				Dimension: "language", SampleA: primary.RepresentativeID, SampleB: g.RepresentativeID,
				From: primary.Lang, To: g.Lang,
			})
		}
		added, removed := stringDiff(primary.Perms, g.Perms), stringDiff(g.Perms, primary.Perms)
		if len(added) > 0 || len(removed) > 0 || !samePermSet(primary.Perms, g.Perms) {
			diffs = append(diffs, model.DimensionDiff{
				Dimension: "permissions", SampleA: primary.RepresentativeID, SampleB: g.RepresentativeID,
				From: strings.Join(primary.Perms, ","), To: strings.Join(g.Perms, ","),
				Detail: fmt.Sprintf("added=%s removed=%s", strings.Join(added, "+"), strings.Join(removed, "+")),
			})
		}
	}
	sort.Slice(diffs, func(i, j int) bool {
		if diffs[i].Dimension != diffs[j].Dimension {
			return diffs[i].Dimension < diffs[j].Dimension
		}
		return diffs[i].SampleB < diffs[j].SampleB
	})
	return diffs
}

func stringDiff(a, b []string) []string {
	set := make(map[string]struct{}, len(b))
	for _, x := range b {
		set[x] = struct{}{}
	}
	out := make([]string, 0)
	for _, x := range a {
		if _, ok := set[x]; !ok {
			out = append(out, x)
		}
	}
	sort.Strings(out)
	return out
}

func samePermSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, x := range a {
		seen[x]++
	}
	for _, x := range b {
		seen[x]--
		if seen[x] < 0 {
			return false
		}
	}
	return true
}

func round3(v float64) float64 {
	return float64(int(v*1000+0.5)) / 1000
}
