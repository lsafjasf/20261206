package planner

import (
	"fmt"
	"math"
	"sort"
	"strings"

	"toolplan/internal/domain"
)

type Input struct {
	Request     domain.PlanRequest
	Actor       string
	Permissions []string
	Tools       []domain.Tool
}

type Result struct {
	Candidates  []domain.Candidate
	Comparisons []domain.Comparison
	Decision    domain.Decision
}

func Plan(input Input) Result {
	granted := uniqueSorted(input.Permissions)
	grantedSet := toSet(granted)
	tools := matchingTools(input.Tools, input.Request.Capability)

	candidates := make([]domain.Candidate, 0, len(tools))
	for _, tool := range tools {
		c := candidateFor(tool, input.Request, granted, grantedSet)
		candidates = append(candidates, c)
	}
	sort.Slice(candidates, func(i, j int) bool {
		return candidates[i].ToolID < candidates[j].ToolID
	})

	selected := selectCandidate(candidates, input.Request.PreferredTool)
	if selected >= 0 {
		candidates[selected].Selected = true
	}

	comparisons := compareTools(tools)
	decision := buildDecision(candidates, selected, input.Request.PreferredTool)
	return Result{Candidates: candidates, Comparisons: comparisons, Decision: decision}
}

func ValidateRequest(request domain.PlanRequest) error {
	if strings.TrimSpace(request.Goal) == "" {
		return fmt.Errorf("goal is required")
	}
	if strings.TrimSpace(request.Capability) == "" {
		return fmt.Errorf("capability is required")
	}
	if request.Budget != nil && *request.Budget < 0 {
		return fmt.Errorf("budget must not be negative")
	}
	return nil
}

func candidateFor(tool domain.Tool, request domain.PlanRequest, granted []string, grantedSet map[string]bool) domain.Candidate {
	missing := make([]string, 0)
	for _, permission := range uniqueSorted(tool.Permissions) {
		if !grantedSet[permission] {
			missing = append(missing, permission)
		}
	}
	withinBudget := request.Budget == nil || tool.EstimatedCost <= *request.Budget
	reasons := make([]string, 0, 3)
	if len(missing) > 0 {
		reasons = append(reasons, "missing permissions: "+strings.Join(missing, ", "))
	}
	if !withinBudget {
		reasons = append(reasons, fmt.Sprintf("estimated cost %.2f exceeds budget %.2f", tool.EstimatedCost, *request.Budget))
	}
	if tool.Mode != domain.ModeNormal {
		reasons = append(reasons, "tool mode is "+string(tool.Mode))
	}

	return domain.Candidate{
		ToolID:             tool.ID,
		ToolVersion:        tool.Version,
		Capabilities:       append([]string(nil), tool.Capabilities...),
		Permissions:        append([]string(nil), uniqueSorted(tool.Permissions)...),
		GrantedPermissions: append([]string(nil), granted...),
		MissingPermissions: missing,
		EstimatedCost:      tool.EstimatedCost,
		WithinBudget:       withinBudget,
		SideEffectScope:    tool.SideEffect.Scope,
		Targets:            append([]string(nil), tool.SideEffect.Targets...),
		Irreversible:       tool.SideEffect.Irreversible,
		Mode:               tool.Mode,
		Eligible:           len(reasons) == 0,
		IneligibleReasons:  reasons,
	}
}

func selectCandidate(candidates []domain.Candidate, preferred string) int {
	if preferred != "" {
		for i := range candidates {
			if candidates[i].ToolID == preferred && candidates[i].Eligible {
				return i
			}
		}
	}
	best := -1
	for i := range candidates {
		if !candidates[i].Eligible {
			continue
		}
		if best == -1 || safer(candidates[i], candidates[best]) {
			best = i
		}
	}
	return best
}

func safer(a, b domain.Candidate) bool {
	if a.Irreversible != b.Irreversible {
		return !a.Irreversible
	}
	if len(a.Permissions) != len(b.Permissions) {
		return len(a.Permissions) < len(b.Permissions)
	}
	if a.EstimatedCost != b.EstimatedCost {
		return a.EstimatedCost < b.EstimatedCost
	}
	return a.ToolID < b.ToolID
}

func buildDecision(candidates []domain.Candidate, selected int, preferred string) domain.Decision {
	decision := domain.Decision{
		Policy:           "prefer the explicitly requested eligible tool; otherwise choose the eligible tool with no irreversible effects, then fewer permissions, then lower cost, then stable tool id",
		RequiresApproval: false,
		ApprovalReasons:  []string{},
	}
	if selected < 0 {
		decision.Rationale = noCandidateRationale(candidates, preferred)
		return decision
	}

	chosen := candidates[selected]
	decision.SelectedToolID = chosen.ToolID
	decision.SelectedToolVersion = chosen.ToolVersion
	decision.RequiresApproval = true
	decision.ApprovalReasons = append(decision.ApprovalReasons, "explicit operator approval is required before execution")
	if chosen.Irreversible {
		decision.ApprovalReasons = append(decision.ApprovalReasons, "selected tool declares an irreversible side effect and requires acknowledgement")
	}
	decision.Rationale = selectionRationale(chosen, candidates, preferred)
	return decision
}

func selectionRationale(chosen domain.Candidate, candidates []domain.Candidate, preferred string) string {
	var reason strings.Builder
	fmt.Fprintf(&reason, "Selected %s %s: ", chosen.ToolID, chosen.ToolVersion)
	if preferred == chosen.ToolID {
		reason.WriteString("it was explicitly requested and is eligible; ")
	} else if preferred != "" {
		fmt.Fprintf(&reason, "requested tool %s was not eligible, so the safest eligible candidate was selected; ", preferred)
	}
	fmt.Fprintf(&reason, "it needs %d permission(s), estimated cost is %.2f, and the side-effect scope is %s",
		len(chosen.Permissions), chosen.EstimatedCost, chosen.SideEffectScope)
	if chosen.Irreversible {
		reason.WriteString(" with irreversible effects")
	} else {
		reason.WriteString(" without irreversible effects")
	}
	reason.WriteString(".")

	others := make([]string, 0)
	for _, candidate := range candidates {
		if candidate.ToolID == chosen.ToolID {
			continue
		}
		if candidate.Eligible {
			others = append(others, fmt.Sprintf("%s %s was also eligible", candidate.ToolID, candidate.ToolVersion))
			continue
		}
		others = append(others, fmt.Sprintf("%s %s was excluded (%s)",
			candidate.ToolID, candidate.ToolVersion, strings.Join(candidate.IneligibleReasons, "; ")))
	}
	if len(others) > 0 {
		reason.WriteString(" Alternatives: ")
		reason.WriteString(strings.Join(others, "; "))
		reason.WriteString(".")
	}
	return reason.String()
}

func noCandidateRationale(candidates []domain.Candidate, preferred string) string {
	if len(candidates) == 0 {
		return "No tool declares the requested capability; the plan requires a new capability or tool catalog."
	}
	parts := make([]string, 0, len(candidates))
	for _, candidate := range candidates {
		parts = append(parts, fmt.Sprintf("%s %s: %s",
			candidate.ToolID, candidate.ToolVersion, strings.Join(candidate.IneligibleReasons, "; ")))
	}
	prefix := "No candidate is currently eligible"
	if preferred != "" {
		prefix += fmt.Sprintf(" (preferred %s unavailable)", preferred)
	}
	return prefix + ". " + strings.Join(parts, " | ")
}

func matchingTools(tools []domain.Tool, capability string) []domain.Tool {
	out := make([]domain.Tool, 0, len(tools))
	for _, tool := range tools {
		has := false
		for _, candidateCapability := range tool.Capabilities {
			if candidateCapability == capability {
				has = true
				break
			}
		}
		if has {
			out = append(out, cloneTool(tool))
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func compareTools(tools []domain.Tool) []domain.Comparison {
	var comparisons []domain.Comparison
	for i := 0; i < len(tools); i++ {
		for j := i + 1; j < len(tools); j++ {
			comparisons = append(comparisons, comparePair(tools[i], tools[j]))
		}
	}
	return comparisons
}

func comparePair(a, b domain.Tool) domain.Comparison {
	permsA := uniqueSorted(a.Permissions)
	permsB := uniqueSorted(b.Permissions)
	diffs := []domain.Difference{
		{
			Field:   "permissions",
			ToolA:   a.ID,
			ToolB:   b.ID,
			A:       permsA,
			B:       permsB,
			OnlyInA: setDifference(permsA, permsB),
			OnlyInB: setDifference(permsB, permsA),
			Changed: !equalStrings(permsA, permsB),
		},
		{
			Field:   "estimated_cost",
			ToolA:   a.ID,
			ToolB:   b.ID,
			A:       a.EstimatedCost,
			B:       b.EstimatedCost,
			Delta:   round2(b.EstimatedCost - a.EstimatedCost),
			Changed: a.EstimatedCost != b.EstimatedCost,
		},
		{
			Field:   "irreversible",
			ToolA:   a.ID,
			ToolB:   b.ID,
			A:       a.SideEffect.Irreversible,
			B:       b.SideEffect.Irreversible,
			Changed: a.SideEffect.Irreversible != b.SideEffect.Irreversible,
		},
		{
			Field:   "side_effect_scope",
			ToolA:   a.ID,
			ToolB:   b.ID,
			A:       a.SideEffect.Scope,
			B:       b.SideEffect.Scope,
			Changed: a.SideEffect.Scope != b.SideEffect.Scope,
		},
		{
			Field:   "side_effect_targets",
			ToolA:   a.ID,
			ToolB:   b.ID,
			A:       a.SideEffect.Targets,
			B:       b.SideEffect.Targets,
			OnlyInA: setDifference(a.SideEffect.Targets, b.SideEffect.Targets),
			OnlyInB: setDifference(b.SideEffect.Targets, a.SideEffect.Targets),
			Changed: !equalStrings(a.SideEffect.Targets, b.SideEffect.Targets),
		},
	}
	if b.EstimatedCost == a.EstimatedCost {
		diffs[1].Delta = nil
	}
	if !diffs[0].Changed {
		diffs[0].OnlyInA = nil
		diffs[0].OnlyInB = nil
	}
	if !diffs[4].Changed {
		diffs[4].OnlyInA = nil
		diffs[4].OnlyInB = nil
	}

	return domain.Comparison{
		ToolA:                   a.ID,
		ToolVersionA:            a.Version,
		ToolB:                   b.ID,
		ToolVersionB:            b.Version,
		OverlappingCapabilities: intersection(a.Capabilities, b.Capabilities),
		Differences:             diffs,
	}
}

func cloneTool(tool domain.Tool) domain.Tool {
	tool.Capabilities = append([]string(nil), tool.Capabilities...)
	tool.Permissions = append([]string(nil), tool.Permissions...)
	tool.SideEffect.Targets = append([]string(nil), tool.SideEffect.Targets...)
	return tool
}

func uniqueSorted(values []string) []string {
	seen := make(map[string]bool, len(values))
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

func toSet(values []string) map[string]bool {
	out := make(map[string]bool, len(values))
	for _, value := range values {
		out[value] = true
	}
	return out
}

func setDifference(a, b []string) any {
	bSet := toSet(b)
	out := make([]string, 0)
	for _, value := range uniqueSorted(a) {
		if !bSet[value] {
			out = append(out, value)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func intersection(a, b []string) []string {
	bSet := toSet(b)
	out := make([]string, 0)
	for _, value := range uniqueSorted(a) {
		if bSet[value] {
			out = append(out, value)
		}
	}
	return out
}

func round2(value float64) float64 {
	return math.Round(value*100) / 100
}
