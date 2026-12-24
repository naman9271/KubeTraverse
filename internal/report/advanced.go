package report

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const maxListed = 50

func (w *writer) items(title string, list []string) {
	if len(list) == 0 {
		return
	}
	w.line("%s", title)
	for i, s := range list {
		if i == maxListed {
			w.line("  and %d more", len(list)-i)
			return
		}
		w.wrap("  - ", s)
	}
}

func (w *writer) notes(list []string) {
	w.blank()
	for _, s := range list {
		w.wrap("note: ", s)
	}
}

func countsLine(c contract.OutcomeCounts) string {
	return fmt.Sprintf("%d blocker, %d warning, %d unknown", c.FailBlocker, c.FailWarning, c.UnknownBlocker+c.UnknownWarning+c.UnknownInformation)
}

func simulated(list []contract.SimulatedFinding) []string {
	out := make([]string, 0, len(list))
	for _, f := range list {
		out = append(out, label(f.Outcome, f.Severity)+" "+f.RuleID+" "+f.Resource.String()+" "+f.Field+": "+f.Message)
	}
	return out
}

func SimulationText(r *contract.SimulationReport) []byte {
	w := &writer{}
	w.line("SIMULATION for target %s. Nothing was applied or observed.", r.TargetProfile)
	w.line("Before  %s", countsLine(r.Before))
	w.line("After   %s", countsLine(r.After))
	w.blank()
	w.line("Changes")
	for _, c := range r.Changes {
		w.wrap("  - ", fmt.Sprintf("%s: %s (resolves %d, introduces %d)", c.ID, c.Description, len(c.Resolved), len(c.Introduced)))
		for _, a := range c.Assumptions {
			w.wrap("      assumes: ", a)
		}
	}
	w.items("\nResolved", simulated(r.Resolved))
	w.items("\nNewly introduced", simulated(r.Introduced))
	w.items("\nUnsettled", simulated(r.Unsettled))
	w.items("\nRemaining", simulated(r.Remaining))
	w.items("\nAssumptions", r.Assumptions)
	w.notes(r.Limitations)
	return w.bytes()
}

func ImpactText(r *contract.ImpactReport) []byte {
	w := &writer{}
	if len(r.Dependencies) == 0 {
		w.line("The input has no external dependency that this tool recognises.")
	}
	detailed := false
	for _, d := range r.Dependencies {
		if len(d.Affected) == 0 && len(d.DependsOn) == 0 {
			continue
		}
		detailed = true
		state := "not part of the input"
		if d.Supplied {
			state = "part of the input"
		}
		w.line("%s, %s", d.Dependency, state)
		w.line("  affects %s of %d (%d confirmed, %d potential resources)", plural(d.Workloads, "workload", "workloads"), r.TotalWorkloads, d.Confirmed, d.Potential)
		for i, a := range d.Affected {
			if i == maxListed {
				w.line("  and %d more", len(d.Affected)-i+d.Omitted)
				break
			}
			reach := "transitive"
			if a.Direct {
				reach = "direct"
			}
			w.wrap("  ", fmt.Sprintf("%-9s %-10s %s", a.Certainty, reach, strings.Join(a.Path, " -> ")))
		}
		w.items("  depends on", d.DependsOn)
		w.blank()
	}
	if !detailed && len(r.Dependencies) > 0 {
		w.line("External dependencies by the number of workloads that need them, of %d", r.TotalWorkloads)
		for i, d := range r.Dependencies {
			if i == maxListed {
				w.line("  and %d more", len(r.Dependencies)-i)
				break
			}
			w.line("  %4d  %s", d.Workloads, evidence.SafeText(d.Dependency))
		}
	}
	w.notes(r.Limitations)
	return w.bytes()
}

func mark(c contract.MatrixCell) string {
	switch c.Outcome {
	case contract.OutcomePass:
		return "ok"
	case contract.OutcomeFail, contract.OutcomeUnknown:
		return strings.ToLower(label(c.Outcome, c.Severity))
	}
	return "-"
}

func aside(c *contract.OutcomeCounts, excluded int) string {
	if c == nil {
		return ""
	}
	if text := assess.SetAside(c.Suppressed, excluded); text != "" {
		return " (" + text + ")"
	}
	return ""
}

func MatrixText(r *contract.MatrixReport) []byte {
	w := &writer{}
	w.line("Matrix  %s against %s", plural(r.Objects, "object", "objects"), plural(len(r.Targets), "target", "targets"))
	w.blank()
	for _, t := range r.Targets {
		w.line("%-24s %s", t.Name, strings.ToUpper(assess.VerdictText(t.Verdict))+aside(t.Counts, r.Excluded))
		if t.Counts == nil {
			w.wrap("  ", t.Reason)
			continue
		}
		stale := ""
		if t.Stale {
			stale = ", STALE"
		}
		if t.ProfileOrigin == contract.OriginExample {
			stale += ", ILLUSTRATIVE EXAMPLE"
		}
		w.line("  %s", countsLine(*t.Counts))
		w.line("  resources: %d blocked, %d at risk, %d undetermined, %d with no open result", t.BlockedResources, t.AtRiskResources, t.UndeterminedObjects, t.WithoutFindings)
		w.line("  evidence:  %s, coverage %s%s", t.CollectedAt, t.CoverageState, stale)
		if len(t.MissingSections) > 0 {
			names := make([]string, 0, len(t.MissingSections))
			for _, s := range t.MissingSections {
				names = append(names, string(s))
			}
			w.wrap("  missing:   ", strings.Join(names, ", "))
		}
	}
	if len(r.Requirements) > 0 {
		w.blank()
		w.line("Requirements")
	}
	for i, row := range r.Requirements {
		if i == maxListed {
			w.line("  and %d more", len(r.Requirements)-i)
			break
		}
		cells := make([]string, 0, len(row.Cells))
		for _, c := range row.Cells {
			cells = append(cells, c.ProfileID+" "+mark(c))
		}
		w.wrap("  ", evidence.SafeText(row.Requirement)+": "+strings.Join(cells, ", "))
	}
	w.blank()
	policyLine(w, r.Policy)
	w.notes(r.Limitations[:2])
	return w.bytes()
}

func policyLine(w *writer, p contract.PolicyResult) {
	verdict := "passed"
	if !p.Passed {
		verdict = "failed"
	}
	w.line("Policy: %s (fail on %s, unknown results: %s)", verdict, p.FailOn, p.UnknownPolicy)
	for _, reason := range p.Reasons {
		w.line("  %s", evidence.SafeText(reason))
	}
	for _, note := range p.Notes {
		w.line("  note: %s", evidence.SafeText(note))
	}
}

func MatrixMarkdown(r *contract.MatrixReport) []byte {
	w := &writer{}
	w.line("# Portability matrix")
	w.blank()
	w.line("| Target | Result | Blockers | Warnings | Unknown | Evidence |")
	w.line("| --- | --- | --- | --- | --- | --- |")
	for _, t := range r.Targets {
		if t.Counts == nil {
			w.line("| %s | %s | | | | %s |", md(t.Name), assess.VerdictText(t.Verdict), md(t.Reason))
			continue
		}
		c := t.Counts
		w.line("| %s | %s | %d | %d | %d | %s, %s |", md(t.Name), assess.VerdictText(t.Verdict)+aside(c, r.Excluded), c.FailBlocker, c.FailWarning, c.UnknownBlocker+c.UnknownWarning+c.UnknownInformation, t.CollectedAt, t.CoverageState)
	}
	if len(r.Requirements) > 0 {
		w.blank()
		head, rule := "| Requirement |", "| --- |"
		for _, c := range r.Requirements[0].Cells {
			head, rule = head+" "+md(c.ProfileID)+" |", rule+" --- |"
		}
		w.line("%s", head)
		w.line("%s", rule)
		for i, row := range r.Requirements {
			if i == 200 {
				break
			}
			line := "| " + md(row.Requirement) + " |"
			for _, c := range row.Cells {
				line += " " + mark(c) + " |"
			}
			w.line("%s", line)
		}
	}
	w.blank()
	for _, s := range r.Limitations[:2] {
		w.line("%s", md(s))
	}
	return w.bytes()
}

func RemediationText(r *contract.RemediationReport) []byte {
	w := &writer{}
	w.line("Suggestions for target %s. Nothing was applied.", r.TargetProfile)
	if r.Before != nil && r.After != nil {
		w.line("Calculated effect: from %s to %s", countsLine(*r.Before), countsLine(*r.After))
	}
	for _, s := range r.Suggestions {
		w.blank()
		w.line("%s  %s  %s", s.ID, s.RuleID, evidence.SafeText(s.Resource.String()))
		w.wrap("  problem      ", s.Problem)
		w.wrap("  why          ", s.Rationale)
		for _, c := range s.Changes {
			for _, op := range c.Patch {
				text := op.Op + " " + op.Path
				if op.From != "" {
					text = op.Op + " " + op.From + " to " + op.Path
				} else if op.Value != nil {
					text += " = " + inline(op.Value)
				}
				w.wrap("  change       ", text)
			}
		}
		for _, x := range s.Preconditions {
			w.wrap("  check first  ", x)
		}
		for _, x := range s.SideEffects {
			w.wrap("  side effect  ", x)
		}
		for _, x := range s.Unsupported {
			w.wrap("  not checked  ", x)
		}
		w.wrap("  expected     ", s.Expected)
		w.line("  simulation   %s", strings.ReplaceAll(s.Simulation, "_", " "))
	}
	if len(r.Manual) > 0 {
		w.blank()
		w.line("For a person")
	}
	for i, m := range r.Manual {
		if i == maxListed {
			w.line("  and %d more", len(r.Manual)-i)
			break
		}
		w.wrap("  - ", m.RuleID+" "+m.Resource.String()+": "+m.Problem)
		w.wrap("    ", m.Reason)
	}
	w.notes(r.Limitations)
	return w.bytes()
}

func PassportText(p *contract.Passport) []byte {
	w := &writer{}
	w.line("Passport  %s", evidence.SafeText(p.Subject))
	w.line("  made      %s with kubetraverse %s, ruleset %s", p.CreatedAt, evidence.SafeText(p.Tool.Version), evidence.SafeText(p.Tool.RulesetVersion))
	w.line("  input     %s, %s", plural(p.Objects, "object", "objects"), p.InputDigest)
	for _, t := range p.Report.Targets {
		w.line("  target    %s, collected %s, coverage %s", t.ProfileID, t.CollectedAt, t.CoverageState)
		w.line("            %s: %s", assess.VerdictText(assess.Verdict(t.Counts)), countsLine(t.Counts))
		w.line("            %s", t.ProfileDigest)
	}
	w.line("  findings  %s", p.FindingsDigest)
	for _, k := range p.RulePacks {
		w.line("  pack      %s %s, %s", evidence.SafeText(k.Name), evidence.SafeText(k.Version), k.Digest)
	}
	w.line("  digest    %s", p.Integrity.Digest)
	w.blank()
	policyLine(w, p.Policy)
	w.blank()
	w.wrap("", p.Statement)
	return w.bytes()
}

func VerificationText(v *contract.PassportVerification) []byte {
	w := &writer{}
	state := "VALID"
	if !v.Valid {
		state = "NOT VALID"
	}
	w.line("%s  %s", state, v.PassportDigest)
	for _, c := range v.Checks {
		w.wrap("  ", fmt.Sprintf("%-8s %-13s %s", c.Status, c.Name, c.Detail))
	}
	w.notes(v.Limitations)
	return w.bytes()
}

func PlanText(p *contract.MigrationPlan) []byte {
	w := &writer{}
	w.line("Plan for a move to %s", p.Target)
	if p.Source != "" {
		w.line("Source  %s", p.Source)
	}
	w.line("State   %s: %s", assess.VerdictText(p.Status), countsLine(p.Counts))
	for i, wave := range p.Waves {
		w.blank()
		w.line("Step %d, %s", i+1, plural(len(wave), "task", "tasks that can run side by side"))
		for _, t := range p.Tasks {
			if t.Wave != i+1 {
				continue
			}
			flags := t.Phase
			if t.Blocking {
				flags += ", required"
			}
			if t.Manual {
				flags += ", by hand"
			}
			w.wrap("  ", t.ID+"  "+t.Title+" ("+flags+")")
			w.wrap("       ", t.Why)
			if len(t.Resources) > 0 {
				more := ""
				if t.Omitted > 0 {
					more = fmt.Sprintf(" and %d more", t.Omitted)
				}
				w.wrap("       for: ", strings.Join(t.Resources, ", ")+more)
			}
			if len(t.DependsOn) > 0 {
				w.wrap("       after: ", strings.Join(t.DependsOn, ", "))
			}
			if len(t.Tools) > 0 {
				w.wrap("       tools: ", strings.Join(t.Tools, ", "))
			}
		}
	}
	providers(w, "\nProvider dependencies", p.ProviderDependencies)
	w.notes(p.Limitations[:3])
	return w.bytes()
}

func PlanMarkdown(p *contract.MigrationPlan) []byte {
	w := &writer{}
	w.line("# Migration plan for %s", md(p.Target))
	w.blank()
	w.line("State: %s, %s", assess.VerdictText(p.Status), countsLine(p.Counts))
	for i := range p.Waves {
		w.blank()
		w.line("## Step %d", i+1)
		w.blank()
		for _, t := range p.Tasks {
			if t.Wave != i+1 {
				continue
			}
			after := ""
			if len(t.DependsOn) > 0 {
				after = " After " + strings.Join(t.DependsOn, ", ") + "."
			}
			w.line("- [ ] **%s** %s (%s). %s%s", t.ID, md(t.Title), t.Phase, md(t.Why), after)
		}
	}
	w.blank()
	for _, s := range p.Limitations[:3] {
		w.line("%s", md(s))
	}
	return w.bytes()
}

func providers(w *writer, title string, list []contract.ProviderDependency) {
	lines := make([]string, 0, len(list))
	for _, d := range list {
		lines = append(lines, d.Provider+" "+d.Category+": "+d.Value+" in "+d.Resource.String()+" "+d.Field)
	}
	w.items(title, lines)
}

func capabilities(list []contract.CapabilityChange) []string {
	out := make([]string, 0, len(list))
	for _, c := range list {
		text := c.Section + " " + c.Subject + ": " + c.Change
		if len(c.Fields) > 0 {
			text += " (" + strings.Join(c.Fields, ", ") + ")"
		}
		out = append(out, text)
	}
	return out
}

func DriftText(r *contract.DriftReport) []byte {
	w := &writer{}
	side := func(name string, s contract.DriftSide) {
		at := ""
		if s.Revision != "" {
			at = " at " + s.Revision[:min(12, len(s.Revision))]
		}
		w.line("%s  %s%s, input %s, target %s %s", name, evidence.SafeText(s.Label), at, short(s.InputDigest), s.ProfileID, short(s.ProfileDigest))
	}
	side("Base", r.Base)
	side("Head", r.Head)
	w.blank()
	w.line("new blockers %d, new warnings %d, resolved %d, evidence lost %d, unchanged %d", r.NewBlockers, r.NewWarnings, r.Resolved, r.EvidenceLost, r.Unchanged)
	lines := make([]string, 0, len(r.Changes))
	for _, c := range r.Changes {
		lines = append(lines, strings.ReplaceAll(c.Transition, "_", " ")+": "+label(shownOutcome(c), c.Severity)+" "+c.RuleID+" "+c.Resource.String()+" "+c.Field+". "+c.Reason)
	}
	w.items("\nFindings", lines)
	providers(w, "\nNew provider dependencies", r.ProvidersAdded)
	providers(w, "\nRemoved provider dependencies", r.ProvidersRemoved)
	w.items("\nCapabilities that the target lost", capabilities(r.CapabilitiesLost))
	w.items("\nOther capability changes", capabilities(r.CapabilitiesChanged))
	w.items("\nRule changes", r.RuleVersionChanges)
	w.blank()
	verdict := "passed"
	if !r.Passed {
		verdict = "failed"
	}
	w.line("Drift policy: %s (fail on new %s)", verdict, r.FailOn)
	for _, s := range r.Reasons {
		w.line("  %s", evidence.SafeText(s))
	}
	w.notes(r.Limitations)
	return w.bytes()
}

func shownOutcome(c contract.FindingChange) contract.Outcome {
	if c.AfterOutcome != "" {
		return c.AfterOutcome
	}
	return c.BeforeOutcome
}

func DriftMarkdown(r *contract.DriftReport) []byte {
	w := &writer{}
	w.line("# Portability drift")
	w.blank()
	w.line("| New blockers | New warnings | Resolved | Evidence lost | Unchanged |")
	w.line("| --- | --- | --- | --- | --- |")
	w.line("| %d | %d | %d | %d | %d |", r.NewBlockers, r.NewWarnings, r.Resolved, r.EvidenceLost, r.Unchanged)
	if len(r.Changes) > 0 {
		w.blank()
		w.line("| Change | Result | Rule | Resource | Field |")
		w.line("| --- | --- | --- | --- | --- |")
		for i, c := range r.Changes {
			if i == 200 {
				break
			}
			w.line("| %s | %s | %s | %s | %s |", strings.ReplaceAll(c.Transition, "_", " "), strings.ToLower(label(shownOutcome(c), c.Severity)), c.RuleID, md(c.Resource.String()), md(c.Field))
		}
	}
	if len(r.ProvidersAdded) > 0 {
		w.blank()
		w.line("New provider dependencies:")
		w.blank()
		for _, d := range r.ProvidersAdded {
			w.line("- %s: %s in %s", md(d.Provider), md(d.Value), md(d.Resource.String()))
		}
	}
	return w.bytes()
}

func SandboxText(r *contract.SandboxReport) []byte {
	w := &writer{}
	w.line("Sandbox %s, Kubernetes %s, waited %d seconds", r.Cluster.Name, r.Cluster.KubernetesVersion, r.WaitedSeconds)
	for _, item := range r.Results {
		w.wrap("  ", fmt.Sprintf("%-10s %s (predicted: %s, %s)", strings.ReplaceAll(item.Actual, "_", " "), item.Resource.String(), assess.VerdictText(item.Predicted), item.Agreement))
		for _, s := range item.Reasons {
			w.wrap("             ", s)
		}
	}
	w.blank()
	w.line("%d agree, %d disagree, %d undetermined, %d failed", r.Agreements, r.Disagreements, r.Undetermined, r.Failed)
	removed := "The sandbox cluster was removed."
	if !r.Removed {
		removed = "The sandbox cluster was NOT removed: " + r.Cluster.Name
	}
	w.line("%s", removed)
	w.notes(r.Limitations)
	return w.bytes()
}

func ScanText(r *contract.ScanReport) []byte {
	w := &writer{}
	w.line("Scan of %s, digest %s", plural(r.Objects, "object", "objects"), short(r.InputDigest))
	if len(r.ProviderDependencies) == 0 {
		w.line("No provider dependency was recognised.")
	}
	providers(w, "\nProvider dependencies", r.ProviderDependencies)
	lines := []string{}
	passed := 0
	for _, f := range r.Findings {
		if f.Outcome == contract.OutcomePass {
			passed++
			continue
		}
		lines = append(lines, label(f.Outcome, f.Severity)+" "+f.RuleID+" "+f.Resource.String()+" "+f.Field+": "+f.Message)
	}
	if len(r.RulePacks) > 0 {
		w.items("\nCustom rules", lines)
		w.line("%s", plural(passed, "check of a custom rule passed", "checks of custom rules passed"))
		w.blank()
		policyLine(w, r.Policy)
	}
	w.notes(r.Limitations)
	return w.bytes()
}

func inline(v any) string {
	encoded, err := json.Marshal(v)
	if err != nil {
		return "(value cannot be shown)"
	}
	return evidence.SafeText(string(encoded))
}
