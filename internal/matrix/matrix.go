package matrix

import (
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	Assessed    = "assessed"
	Unavailable = "unavailable"
)

type Missing struct {
	Name   string
	Reason string
}

type key struct{ rule, resource, field string }

func Build(r *contract.Report, names map[string]string, missing []Missing) *contract.MatrixReport {
	out := &contract.MatrixReport{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindMatrix, Tool: r.Tool, AssessedAt: r.AssessedAt,
		InputDigest: r.Input.Digest, Objects: r.Input.Objects, Excluded: assess.Excluded(r), Targets: []contract.MatrixTarget{}, Requirements: []contract.MatrixRow{}, Policy: r.Policy,
		Limitations: append([]string{
			"No known blocker means that no check failed. It does not certify that the workload runs on the target.",
			"Each target is judged by its own evidence. Compare the coverage and the age of the profiles before you compare the results.",
		}, r.Limitations...),
	}
	for _, t := range r.Targets {
		out.Targets = append(out.Targets, target(r, t, names[t.ProfileID]))
	}
	for _, m := range missing {
		out.Targets = append(out.Targets, contract.MatrixTarget{Name: evidence.SafeText(m.Name), Status: Unavailable, Reason: evidence.SafeText(m.Reason), Verdict: assess.VerdictNotAssessed})
	}
	out.Requirements = rows(r)
	return out
}

func target(r *contract.Report, t contract.TargetSummary, name string) contract.MatrixTarget {
	counts := t.Counts
	out := contract.MatrixTarget{
		Name: evidence.SafeText(name), Status: Assessed, ProfileID: t.ProfileID, ProfileOrigin: t.ProfileOrigin, ProfileDigest: t.ProfileDigest, CollectedAt: t.CollectedAt,
		Stale: t.Stale, CoverageState: t.CoverageState, Verdict: assess.Verdict(counts), Counts: &counts, PolicyPassed: true,
	}
	if out.Name == "" {
		out.Name = t.ProfileID
	}
	for _, s := range contract.Sections() {
		if c, ok := t.Coverage[s]; !ok || !c.Conclusive() {
			out.MissingSections = append(out.MissingSections, s)
		}
	}
	for _, reason := range r.Policy.Reasons {
		if strings.HasPrefix(reason, t.ProfileID+":") {
			out.PolicyPassed = false
		}
	}
	touched := 0
	for _, c := range assess.ByResource(r, t.ProfileID) {
		switch assess.Verdict(c) {
		case assess.VerdictBlocked:
			out.BlockedResources++
		case assess.VerdictAtRisk:
			out.AtRiskResources++
		case assess.VerdictUndetermined:
			out.UndeterminedObjects++
		default:
			if c.UnknownInformation == 0 && c.Suppressed == 0 {
				continue
			}
			out.UndeterminedObjects++
		}
		touched++
	}
	out.WithoutFindings = max(0, r.Input.Objects-assess.Excluded(r)-touched)
	return out
}

func rows(r *contract.Report) []contract.MatrixRow {
	findings := make(map[string]*contract.Finding, len(r.Findings))
	outcome := map[string]map[key]contract.Outcome{}
	for i := range r.Findings {
		f := &r.Findings[i]
		findings[f.ID] = f
		if outcome[f.TargetProfile] == nil {
			outcome[f.TargetProfile] = map[key]contract.Outcome{}
		}
		outcome[f.TargetProfile][key{f.RuleID, f.Resource.Identity(), f.Field}] = f.Outcome
	}
	causes := map[string]map[string]contract.RootCause{}
	worst := map[string]int{}
	var order []string
	for _, c := range r.RootCauses {
		if causes[c.Requirement] == nil {
			causes[c.Requirement] = map[string]contract.RootCause{}
			order = append(order, c.Requirement)
		}
		causes[c.Requirement][c.TargetProfile] = c
		n := c.Severity.Rank()
		if c.Outcome == contract.OutcomeFail {
			n += 10
		}
		worst[c.Requirement] = max(worst[c.Requirement], n)
	}
	sort.Slice(order, func(i, j int) bool {
		if worst[order[i]] != worst[order[j]] {
			return worst[order[i]] > worst[order[j]]
		}
		return order[i] < order[j]
	})
	out := make([]contract.MatrixRow, 0, len(order))
	for _, requirement := range order {
		row := contract.MatrixRow{Requirement: requirement, Cells: make([]contract.MatrixCell, 0, len(r.Targets))}
		for _, t := range r.Targets {
			c, ok := causes[requirement][t.ProfileID]
			if !ok {
				row.Cells = append(row.Cells, contract.MatrixCell{ProfileID: t.ProfileID, Outcome: elsewhere(causes[requirement], findings, outcome[t.ProfileID])})
				continue
			}
			cell := contract.MatrixCell{ProfileID: t.ProfileID, Outcome: c.Outcome, Severity: c.Severity, Findings: len(c.FindingIDs)}
			for _, id := range c.FindingIDs {
				if f := findings[id]; f != nil && f.Outcome == c.Outcome && f.Severity == c.Severity {
					cell.Message, cell.Remediation = f.Message, f.Remediation
					break
				}
			}
			row.Cells = append(row.Cells, cell)
		}
		out = append(out, row)
	}
	return out
}

func elsewhere(causes map[string]contract.RootCause, findings map[string]*contract.Finding, here map[key]contract.Outcome) contract.Outcome {
	for _, c := range causes {
		for _, id := range c.FindingIDs {
			f := findings[id]
			if f == nil {
				continue
			}
			if o, ok := here[key{f.RuleID, f.Resource.Identity(), f.Field}]; !ok || o != contract.OutcomePass {
				return contract.OutcomeNotApplicable
			}
		}
	}
	return contract.OutcomePass
}
