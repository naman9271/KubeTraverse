package compare

import (
	"context"
	"sort"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	New              = "new"
	Resolved         = "resolved"
	Unchanged        = "unchanged"
	EvidenceLost     = "evidence_lost"
	EvidenceGained   = "evidence_gained"
	RemovedFromInput = "removed_from_input"
	NoLongerApplies  = "no_longer_applicable"
	NotComparable    = "not_comparable"
)

func LoadReport(ctx context.Context, path string) (*contract.Report, error) {
	body, err := input.ReadDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	var r contract.Report
	if err := profile.DecodeInto(body, contract.KindReport, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func LoadValidation(ctx context.Context, path string) (*contract.ValidationReport, error) {
	body, err := input.ReadDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	var r contract.ValidationReport
	if err := profile.DecodeInto(body, contract.KindValidation, &r); err != nil {
		return nil, err
	}
	return &r, nil
}

func LoadExternal(ctx context.Context, path string) (*contract.ExternalEvidence, error) {
	body, err := input.ReadDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	var x contract.ExternalEvidence
	if err := profile.DecodeInto(body, contract.KindExternal, &x); err != nil {
		return nil, err
	}
	return &x, nil
}

func reportSide(r *contract.Report) (contract.ComparisonSide, error) {
	digest, err := evidence.ReportDigest(r)
	if err != nil {
		return contract.ComparisonSide{}, err
	}
	ids := make([]string, 0, len(r.Targets))
	for _, t := range r.Targets {
		ids = append(ids, t.ProfileID)
	}
	sort.Strings(ids)
	return contract.ComparisonSide{
		Kind: contract.KindReport, Digest: digest, Timestamp: r.AssessedAt, ProfileIDs: ids,
		ToolVersion: evidence.SafeText(r.Tool.Version), RulesetVersion: evidence.SafeText(r.Tool.RulesetVersion), InputDigest: r.Input.Digest,
	}, nil
}

type findingKey struct {
	rule, resource, field, target string
}

func keyOf(f contract.Finding, target string) findingKey {
	resource := canonical(f.Resource)
	if resource.Kind == contract.KindProfile {
		resource.Name = target
	}
	return findingKey{f.RuleID, resource.Identity(), f.Field, target}
}

type pair struct {
	key           findingKey
	before, after string
}

type reportIndex struct {
	findings  map[string]contract.Finding
	coverage  map[string]map[contract.Section]contract.Coverage
	resources map[string]bool
	excluded  map[string]bool
	rules     map[string]contract.RuleResult
	stale     map[string]bool
	causes    map[string]string
}

func canonical(k contract.ResourceKey) contract.ResourceKey {
	k.Group = input.CanonicalGroup(k.Group, k.Kind)
	return k
}

func index(r *contract.Report, target func(string) string) reportIndex {
	out := reportIndex{
		findings:  map[string]contract.Finding{},
		coverage:  map[string]map[contract.Section]contract.Coverage{},
		resources: map[string]bool{},
		excluded:  map[string]bool{},
		rules:     map[string]contract.RuleResult{},
		stale:     map[string]bool{},
		causes:    assess.Requirements(r),
	}
	for _, f := range r.Findings {
		out.findings[f.ID] = f
	}
	for _, item := range r.Input.Inventory {
		out.resources[canonical(item.Resource).Identity()] = true
	}
	for _, s := range r.Skipped {
		if s.Source == "exclusion" && s.Resource != nil {
			out.excluded[canonical(*s.Resource).Identity()] = true
		}
	}
	for _, rule := range r.Rules {
		out.rules[rule.RuleID+"|"+target(rule.TargetProfile)] = rule
	}
	for _, t := range r.Targets {
		out.stale[target(t.ProfileID)] = t.Stale
		out.coverage[target(t.ProfileID)] = t.Coverage
	}
	return out
}

func Reports(before, after *contract.Report) (*contract.ComparisonReport, error) {
	left, err := reportSide(before)
	if err != nil {
		return nil, err
	}
	right, err := reportSide(after)
	if err != nil {
		return nil, err
	}
	identity := func(s string) string { return s }
	oldTarget, newTarget := identity, identity
	retargeted := len(left.ProfileIDs) == 1 && len(right.ProfileIDs) == 1 && left.ProfileIDs[0] != right.ProfileIDs[0]
	if retargeted {
		oldTarget = func(string) string { return right.ProfileIDs[0] }
	}
	a, b := index(before, oldTarget), index(after, newTarget)
	out := &contract.ComparisonReport{
		SchemaVersion:      contract.SchemaVersion,
		Kind:               contract.KindComparison,
		Tool:               version.Tool(),
		Mode:               "reports",
		Before:             left,
		After:              right,
		InputChanged:       before.Input.Digest != after.Input.Digest,
		ProfileChanged:     !sameProfiles(before, after),
		RuleVersionChanges: assess.RuleVersionChanges(before, after),
		CoverageChanges:    []contract.CoverageChange{},
		CapabilityChanges:  []contract.CapabilityChange{},
		FindingChanges:     []contract.FindingChange{},
		Summary:            map[string]int{},
		Limitations: []string{
			"A finding counts as resolved only when the later report contains a passing result for the same check.",
			"Findings that changed because evidence is missing are reported as evidence_lost and not as resolved.",
		},
	}
	if retargeted {
		out.Limitations = append(out.Limitations, "The two reports assess different target profiles, so differences describe the targets rather than progress over time.")
	}
	if len(before.Targets) == 1 && len(after.Targets) == 1 {
		out.CoverageChanges = coverageChanges(before.Targets[0].Coverage, after.Targets[0].Coverage)
	}
	matched := assess.Match(before, after, oldTarget)
	pairs := make([]pair, 0, len(a.findings)+len(b.findings))
	used := map[string]bool{}
	for _, f := range after.Findings {
		was := matched[f.ID]
		used[was] = true
		pairs = append(pairs, pair{keyOf(f, f.TargetProfile), was, f.ID})
	}
	for _, f := range before.Findings {
		if !used[f.ID] {
			pairs = append(pairs, pair{keyOf(f, oldTarget(f.TargetProfile)), f.ID, ""})
		}
	}
	sort.SliceStable(pairs, func(i, j int) bool {
		x, y := pairs[i].key, pairs[j].key
		if x.target != y.target {
			return x.target < y.target
		}
		if x.rule != y.rule {
			return x.rule < y.rule
		}
		if x.resource != y.resource {
			return x.resource < y.resource
		}
		return x.field < y.field
	})
	same := !out.InputChanged
	for _, p := range pairs {
		if c, ok := transition(p, a, b, same); ok {
			out.FindingChanges = append(out.FindingChanges, c)
			out.Summary[c.Transition]++
		}
	}
	return out, nil
}

func sameProfiles(before, after *contract.Report) bool {
	if len(before.Targets) != len(after.Targets) {
		return false
	}
	digests := map[string]string{}
	for _, t := range before.Targets {
		digests[t.ProfileID] = t.ProfileDigest
	}
	for _, t := range after.Targets {
		if digests[t.ProfileID] != t.ProfileDigest {
			return false
		}
	}
	return true
}

func transition(p pair, a, b reportIndex, sameInput bool) (contract.FindingChange, bool) {
	k := p.key
	x, inA := a.findings[p.before]
	y, inB := b.findings[p.after]
	shown := y
	if !inB {
		shown = x
	}
	c := contract.FindingChange{RuleID: k.rule, Resource: shown.Resource, Field: shown.Field, TargetProfile: k.target, Severity: shown.Severity, Equivalent: true}
	if inA {
		c.BeforeID, c.BeforeOutcome, c.BeforeSeverity, c.BeforeConfidence, c.BeforeSuppressed = x.ID, x.Outcome, x.Severity, x.Confidence, x.Suppression != nil
	}
	if inB {
		c.AfterID, c.AfterOutcome, c.AfterConfidence, c.AfterSuppressed = y.ID, y.Outcome, y.Confidence, y.Suppression != nil
	}
	ruleBefore, ranBefore := a.rules[k.rule+"|"+k.target]
	ruleAfter, ranAfter := b.rules[k.rule+"|"+k.target]
	if ranBefore && ranAfter && ruleBefore.RuleVersion != ruleAfter.RuleVersion {
		c.Equivalent = false
	}
	switch {
	case inA && inB:
		if x.Outcome == contract.OutcomePass && y.Outcome == contract.OutcomePass {
			return c, false
		}
		c.Transition, c.Reason = both(x, y)
		if x.Outcome == y.Outcome && !assess.SameProblem(x, y, a.causes, b.causes) {
			c.Transition, c.Reason = New, "The same field has a different problem than before."
		}
		if c.Transition == Unchanged && x.Confidence != "" && y.Confidence != "" && x.Confidence != y.Confidence {
			c.Transition, c.Reason = Changed, "The confidence changed from "+string(x.Confidence)+" to "+string(y.Confidence)+"."
		}
		if c.Transition != Resolved && c.BeforeSuppressed != c.AfterSuppressed {
			if c.Transition == Unchanged {
				c.Transition, c.Reason = Changed, "Both reports have the same outcome and severity."
			}
			if c.AfterSuppressed {
				c.Reason += " The finding is now suppressed."
			} else {
				c.Reason += " The finding is no longer suppressed."
			}
		}
	case inB:
		if y.Outcome == contract.OutcomePass {
			return c, false
		}
		c.Transition = New
		switch {
		case !ranBefore:
			c.Equivalent = false
			c.Reason = "The earlier report did not evaluate this rule for this target."
		case !a.resources[k.resource] && y.Resource.Kind != contract.KindProfile:
			c.Reason = "The resource was not part of the earlier input."
		default:
			c.Reason = "The earlier report has no result for this field."
		}
	default:
		if x.Outcome == contract.OutcomePass {
			return c, false
		}
		c.Transition, c.Reason = gone(k, x, a, b, ranAfter, ruleAfter, sameInput)
		if c.Transition == NotComparable {
			c.Equivalent = false
		}
	}
	if !c.Equivalent && c.Transition != NotComparable && ranBefore && ranAfter {
		c.Reason += " The rule version differs, so the two results are not equivalent."
	}
	return c, true
}

func both(x, y contract.Finding) (string, string) {
	switch {
	case x.Outcome == y.Outcome && x.Severity == y.Severity:
		return Unchanged, "Both reports have the same outcome and severity."
	case y.Outcome == contract.OutcomePass:
		return Resolved, "The later report has a passing result for the same check."
	case x.Outcome == contract.OutcomePass && y.Outcome == contract.OutcomeFail:
		return New, "The check passed before and fails now."
	case y.Outcome == contract.OutcomeUnknown && x.Outcome == contract.OutcomeFail && suppliedLater(y):
		return Changed, "The later input supplies the missing prerequisite, which has not been observed on the target."
	case y.Outcome == contract.OutcomeUnknown && x.Outcome != contract.OutcomeUnknown:
		return EvidenceLost, "The later report cannot confirm the earlier result."
	case x.Outcome == contract.OutcomeUnknown && y.Outcome == contract.OutcomeFail:
		return EvidenceGained, "The later evidence confirms a mismatch that was unknown before."
	}
	return Changed, "The severity changed."
}

func suppliedLater(f contract.Finding) bool {
	for _, m := range f.MissingEvidence {
		if m == rules.PlannedEvidence {
			return true
		}
	}
	return false
}

func lost(target string, a, b reportIndex) bool {
	if b.stale[target] && !a.stale[target] {
		return true
	}
	for section, was := range a.coverage[target] {
		if was.Conclusive() && !b.coverage[target][section].Conclusive() {
			return true
		}
	}
	return false
}

func gone(k findingKey, x contract.Finding, a, b reportIndex, ran bool, rule contract.RuleResult, sameInput bool) (string, string) {
	switch {
	case !ran:
		return NotComparable, "The later report did not evaluate this rule for this target."
	case rule.Status == contract.OutcomeSkipped:
		return NotComparable, "The later report skipped this rule."
	case b.excluded[k.resource]:
		return NotComparable, "The resource is excluded from the later report."
	case x.Resource.Kind != contract.KindProfile && !b.resources[k.resource]:
		return RemovedFromInput, "The resource is no longer part of the input. This does not show that the problem was fixed."
	}
	if lost(k.target, a, b) {
		return EvidenceLost, "The later report has no result for this check, and evidence that the earlier one had is missing."
	}
	if sameInput {
		return NoLongerApplies, "The input is the same, but the target changed so that this requirement no longer exists."
	}
	return NoLongerApplies, "The resource is still present, but the later input no longer has the requirement at this field."
}

func NewFailures(r *contract.ComparisonReport, severity int) int {
	n := 0
	for _, c := range r.FindingChanges {
		if c.AfterOutcome != contract.OutcomeFail || c.AfterSuppressed || c.Severity.Rank() < severity {
			continue
		}
		worse := c.BeforeSuppressed || c.Severity.Rank() > c.BeforeSeverity.Rank()
		if c.Transition == New || c.Transition == EvidenceGained || c.Transition == Changed && worse {
			n++
		}
	}
	return n
}
