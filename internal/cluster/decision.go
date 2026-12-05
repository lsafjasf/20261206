package cluster

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"dedupcluster/internal/model"
)

// DecisionRequest drives the process-driven intake decision on a cluster.
type DecisionRequest struct {
	Actor       string   `json:"actor"`
	Action      string   `json:"action"` // confirm | split_variants
	VariantKeys []string `json:"variantKeys,omitempty"`
	Notes       string   `json:"notes,omitempty"`
}

// DecisionResult returns the updated cluster and any clusters created by a
// split.
type DecisionResult struct {
	Cluster         *model.Cluster  `json:"cluster"`
	CreatedClusters []model.Cluster `json:"createdClusters,omitempty"`
}

// Decide applies an intake decision to a cluster.
func (s *Service) Decide(clusterID string, req DecisionRequest) (*DecisionResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, ok := s.clusters[clusterID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrClusterNotFound, clusterID)
	}
	now := s.now()
	action := strings.ToLower(strings.TrimSpace(req.Action))
	switch action {
	case "", "confirm", "keep_cluster", "keep":
		return s.confirmLocked(c, req, now)
	case "split", "split_variants", "split_difference":
		return s.splitVariantsLocked(c, req, now)
	default:
		return nil, fmt.Errorf("%w: %q", ErrUnknownAction, req.Action)
	}
}

func (s *Service) confirmLocked(c *model.Cluster, req DecisionRequest, now time.Time) (*DecisionResult, error) {
	for i := range c.Groups {
		g := &c.Groups[i]
		if g.SplitOut {
			continue
		}
		s.assignGroupRolesLocked(c, g, now)
	}
	c.Status = model.ClusterFinalized
	c.Version++
	detail := "受理决策确认：每个语言/权限变体组保留代表，其余样本按理由剔除"
	if req.Notes != "" {
		detail += "；备注：" + req.Notes
	}
	c.Events = append(c.Events, model.ClusterEvent{
		Version:   c.Version,
		At:        now,
		Action:    "decision_confirm",
		Actor:     req.Actor,
		Detail:    detail,
		SampleIDs: memberIDsOf(c),
	})
	c.UpdatedAt = now
	s.markSamplesFinalizedLocked(c)
	s.syncMappingsLocked(c)
	if err := s.persistLocked(); err != nil {
		return nil, fmt.Errorf("cluster: persist decision: %w", err)
	}
	cc := cloneViaJSON(*c)
	return &DecisionResult{Cluster: &cc}, nil
}

func (s *Service) splitVariantsLocked(c *model.Cluster, req DecisionRequest, now time.Time) (*DecisionResult, error) {
	wanted := map[string]bool{}
	for _, k := range req.VariantKeys {
		wanted[k] = true
	}

	targets := make([]*model.VariantGroup, 0)
	for i := range c.Groups {
		g := &c.Groups[i]
		if g.SplitOut || g.Key == c.PrimaryKey {
			continue
		}
		if len(wanted) > 0 && !wanted[g.Key] {
			continue
		}
		targets = append(targets, g)
	}
	if len(targets) == 0 {
		return nil, fmt.Errorf("%w: cluster %s has no unsplit difference variant", ErrNoSplitTarget, c.ID)
	}
	sort.Slice(targets, func(i, j int) bool { return targets[i].Key < targets[j].Key })

	created := make([]model.Cluster, 0, len(targets))
	splitPairs := make([]string, 0, len(targets))
	movedAll := make([]string, 0)
	for _, g := range targets {
		nc := s.splitGroupLocked(c, g, req.Actor, now)
		s.clusters[nc.ID] = nc
		created = append(created, cloneViaJSON(*nc))
		splitPairs = append(splitPairs, fmt.Sprintf("%s->%s", g.Key, nc.ID))
		movedAll = append(movedAll, g.MemberIDs...)
	}

	c.Differences = buildDifferencesLocked(c)
	c.Status = model.ClusterFinalized
	c.Version++
	c.Events = append(c.Events, model.ClusterEvent{
		Version:   c.Version,
		At:        now,
		Action:    "split_variants",
		Actor:     req.Actor,
		Detail:    "将差异变体组拆为独立簇：" + strings.Join(splitPairs, ", "),
		SampleIDs: movedAll,
	})
	c.UpdatedAt = now
	s.markSamplesFinalizedLocked(c)
	s.syncMappingsLocked(c)
	if err := s.persistLocked(); err != nil {
		return nil, fmt.Errorf("cluster: persist split: %w", err)
	}
	cc := cloneViaJSON(*c)
	return &DecisionResult{Cluster: &cc, CreatedClusters: created}, nil
}

// splitGroupLocked moves one non-primary variant group into a brand-new
// cluster whose primary key is that variant signature.
func (s *Service) splitGroupLocked(parent *model.Cluster, g *model.VariantGroup, actor string, now time.Time) *model.Cluster {
	newID := s.newClusterIDLocked()
	repSample := s.samples[g.RepresentativeID]
	var seedHash uint64
	if repSample != nil {
		seedHash = repSample.Fingerprint.SimHash
	}
	nc := &model.Cluster{
		ID:               newID,
		Version:          1,
		Status:           model.ClusterFinalized,
		PrimaryKey:       g.Key,
		RepresentativeID: g.RepresentativeID,
		SeedSimHash:      seedHash,
		CreatedAt:        now,
		UpdatedAt:        now,
		Groups: []model.VariantGroup{{
			Key:              g.Key,
			Lang:             g.Lang,
			Perms:            append([]string{}, g.Perms...),
			RepresentativeID: g.RepresentativeID,
			MemberIDs:        append([]string{}, g.MemberIDs...),
		}},
	}

	moved := make([]model.ClusterMember, 0, len(g.MemberIDs))
	remaining := make([]model.ClusterMember, 0, len(parent.Members))
	for _, m := range parent.Members {
		if m.VariantKey == g.Key {
			m.Perms = append([]string{}, m.Perms...)
			moved = append(moved, m)
			if smp := s.samples[m.SampleID]; smp != nil {
				smp.Stage = model.StageFinalized
				smp.UpdatedAt = now
			}
		} else {
			remaining = append(remaining, m)
		}
	}
	nc.Members = moved
	parent.Members = remaining

	s.assignGroupRolesLocked(nc, &nc.Groups[0], now)
	nc.Events = []model.ClusterEvent{{
		Version:   1,
		At:        now,
		Action:    "split_created",
		Actor:     actor,
		Detail:    fmt.Sprintf("从簇 %s 拆出差异变体组 %s，代表 %s；语言/权限差异独立成簇保留", parent.ID, g.Key, g.RepresentativeID),
		SampleIDs: append([]string{}, g.MemberIDs...),
	}}

	for i := range parent.Groups {
		if parent.Groups[i].Key == g.Key {
			parent.Groups[i].SplitOut = true
			parent.Groups[i].SplitClusterID = newID
			break
		}
	}
	s.syncMappingsLocked(nc)
	return nc
}

// ReassignRepresentative changes the retained representative of the member's
// variant group and records the previous representative as superseded.
func (s *Service) ReassignRepresentative(clusterID, sampleID, actor string) (*model.Cluster, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	c, ok := s.clusters[clusterID]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrClusterNotFound, clusterID)
	}
	memberIdx := -1
	for i := range c.Members {
		if c.Members[i].SampleID == sampleID {
			memberIdx = i
			break
		}
	}
	if memberIdx == -1 {
		// The sample may live in a split-out cluster; callers should use the
		// current cluster id from the mapping.
		return nil, fmt.Errorf("%w: sample %s in cluster %s", ErrMemberNotFound, sampleID, clusterID)
	}
	vk := c.Members[memberIdx].VariantKey
	groupIdx := -1
	for i := range c.Groups {
		if c.Groups[i].Key == vk && !c.Groups[i].SplitOut {
			groupIdx = i
			break
		}
	}
	if groupIdx == -1 {
		return nil, fmt.Errorf("%w: variant group %s", ErrMemberNotFound, vk)
	}
	g := &c.Groups[groupIdx]
	if g.RepresentativeID == sampleID {
		cc := cloneViaJSON(*c)
		return &cc, nil
	}
	oldRep := g.RepresentativeID
	now := s.now()
	g.RepresentativeID = sampleID
	if g.Key == c.PrimaryKey {
		c.RepresentativeID = sampleID
	}
	s.assignGroupRolesLocked(c, g, now)
	for i := range c.Members {
		if c.Members[i].SampleID == oldRep {
			c.Members[i].Role = model.RoleDuplicate
			c.Members[i].Disposition = model.DispExcluded
			c.Members[i].Reason = model.ReasonSuperseded
		}
	}
	c.Status = model.ClusterFinalized
	c.Version++
	c.Events = append(c.Events, model.ClusterEvent{
		Version:   c.Version,
		At:        now,
		Action:    "representative_changed",
		Actor:     actor,
		Detail:    fmt.Sprintf("代表样本由 %s 改选为 %s（变体组 %s），旧代表按 %s 剔除", oldRep, sampleID, vk, model.ReasonSuperseded),
		SampleIDs: []string{oldRep, sampleID},
	})
	c.UpdatedAt = now
	s.markSamplesFinalizedLocked(c)
	s.syncMappingsLocked(c)
	if err := s.persistLocked(); err != nil {
		return nil, fmt.Errorf("cluster: persist reassign: %w", err)
	}
	cc := cloneViaJSON(*c)
	return &cc, nil
}

func (s *Service) markSamplesFinalizedLocked(c *model.Cluster) {
	for _, m := range c.Members {
		if smp, ok := s.samples[m.SampleID]; ok {
			smp.Stage = model.StageFinalized
			smp.UpdatedAt = s.now()
		}
	}
}

func memberIDsOf(c *model.Cluster) []string {
	ids := make([]string, 0, len(c.Members))
	for _, m := range c.Members {
		ids = append(ids, m.SampleID)
	}
	sort.Strings(ids)
	return ids
}
