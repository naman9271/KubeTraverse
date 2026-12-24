package report

import (
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const maxShownPaths = 5

type TextOptions struct {
	Verbose bool
}

func Text(r *contract.Report, opts TextOptions) []byte {
	w := &writer{}
	w.line("KubeTraverse %s, ruleset %s", evidence.SafeText(r.Tool.Version), evidence.SafeText(r.Tool.RulesetVersion))
	w.line("Input   %s from %s, digest %s", plural(r.Input.Objects, "object", "objects"), plural(len(r.Input.Files), "file", "files"), short(r.Input.Digest))
	if r.Source != nil {
		w.line("Source  %s, collected %s", r.Source.ProfileID, r.Source.CollectedAt)
	}
	findings := byID(r)
	for _, t := range r.Targets {
		w.blank()
		textTarget(w, r, t, findings, opts)
	}
	textSkipped(w, r)
	textSuppressions(w, r)
	textMatrix(w, r)
	w.blank()
	if r.Baseline != nil {
		w.line("Baseline: %s, %s", plural(len(r.Baseline.NewFailures), "new failure", "new failures"), plural(len(r.Baseline.KnownFailures), "known failure", "known failures"))
		for _, c := range r.Baseline.RuleVersionChanges {
			w.line("  rule change: %s", evidence.SafeText(c))
		}
		if r.Baseline.InputChanged {
			w.line("  the assessed input differs from the baseline")
		}
		if r.Baseline.ProfileChanged {
			w.line("  the target evidence differs from the baseline")
		}
	}
	verdict := "passed"
	if !r.Policy.Passed {
		verdict = "failed"
	}
	w.line("Policy: %s (%sfail on %s, unknown results: %s)", verdict, mode(r), r.Policy.FailOn, r.Policy.UnknownPolicy)
	for _, reason := range r.Policy.Reasons {
		w.line("  %s", evidence.SafeText(reason))
	}
	for _, note := range r.Policy.Notes {
		w.line("  note: %s", evidence.SafeText(note))
	}
	w.wrap("", "Results describe the supplied manifests and evidence only. They do not certify that a workload will run.")
	return w.bytes()
}

func mode(r *contract.Report) string {
	if r.Policy.Mode == "" {
		return ""
	}
	return evidence.SafeText(r.Policy.Mode) + " mode, "
}

func textTarget(w *writer, r *contract.Report, t contract.TargetSummary, findings map[string]contract.Finding, opts TextOptions) {
	state := "coverage " + string(t.CoverageState)
	if t.Stale {
		state += ", STALE"
	}
	if t.ProfileOrigin == contract.OriginExample {
		state += ", ILLUSTRATIVE EXAMPLE"
	}
	if !t.IntegrityVerified {
		state += ", no integrity digest"
	}
	w.line("Target  %s, collected %s, %s", t.ProfileID, t.CollectedAt, state)
	for _, c := range causesFor(r, t.ProfileID) {
		f := lead(c, findings)
		w.blank()
		w.line("%-8s %s  %s", label(c.Outcome, c.Severity), f.RuleID, evidence.SafeText(c.Requirement))
		w.wrap("  ", f.Message)
		if at := location(f.Origin); at != "" {
			w.line("  at    %s %s", at, evidence.SafeText(f.Field))
		}
		for i, p := range c.ImpactPaths {
			if i == maxShownPaths && !opts.Verbose {
				w.line("        and %d more", len(c.ImpactPaths)-i)
				break
			}
			prefix := "path  "
			if i > 0 {
				prefix = "      "
			}
			w.line("  %s%s", prefix, evidence.SafeText(p))
		}
		if len(f.EvidenceIDs) > 0 && opts.Verbose {
			w.line("  from  %s", evidence.SafeText(strings.Join(f.EvidenceIDs, ", ")))
		}
		if f.Confidence != "" && f.Outcome != contract.OutcomeUnknown && f.Confidence != contract.ConfidenceHigh {
			w.line("  confidence %s", f.Confidence)
		}
		if len(f.MissingEvidence) > 0 {
			w.wrap("  gap   ", strings.Join(f.MissingEvidence, "; "))
		}
		if f.Remediation != "" {
			w.wrap("  next  ", f.Remediation)
		}
		if opts.Verbose {
			for _, l := range f.Limitations {
				w.wrap("  note  ", l)
			}
			for _, id := range c.FindingIDs {
				other := findings[id]
				w.line("  id    %s %s %s", id, other.RuleID, evidence.SafeText(other.Resource.String()))
			}
		} else if n := others(c, f, findings); n != "" {
			w.line("  also  %s", n)
		}
	}
	if opts.Verbose {
		w.blank()
		for _, f := range r.Findings {
			if f.TargetProfile == t.ProfileID && f.Outcome == contract.OutcomePass {
				w.line("PASS     %s  %s", f.RuleID, evidence.SafeText(f.Resource.String()+" "+f.Field))
			}
		}
	}
	w.blank()
	n := t.Counts
	w.line("Summary %s", t.ProfileID)
	w.line("  blocker root causes  %d", t.BlockerRootCauses)
	w.line("  confirmed findings   %d blocker, %d warning, %d information", n.FailBlocker, n.FailWarning, n.FailInformation)
	w.line("  unknown              %d blocker, %d warning, %d information", n.UnknownBlocker, n.UnknownWarning, n.UnknownInformation)
	w.line("  passed checks        %d", n.Pass)
	if n.Suppressed > 0 {
		w.line("  suppressed           %d", n.Suppressed)
	}
}

func others(c contract.RootCause, shown contract.Finding, findings map[string]contract.Finding) string {
	seen := map[string]bool{shown.RuleID: true}
	var out []string
	for _, id := range c.FindingIDs {
		if rule := findings[id].RuleID; !seen[rule] {
			seen[rule] = true
			out = append(out, rule)
		}
	}
	sort.Strings(out)
	return strings.Join(out, ", ")
}

func textSkipped(w *writer, r *contract.Report) {
	if len(r.Skipped) == 0 {
		return
	}
	w.blank()
	w.line("Not assessed")
	for i, s := range r.Skipped {
		if i == 20 {
			w.line("  and %d more", len(r.Skipped)-i)
			break
		}
		subject := s.Path
		if s.Resource != nil {
			subject = s.Resource.String()
		}
		w.wrap("  ", subject+": "+s.Reason)
	}
}

func textSuppressions(w *writer, r *contract.Report) {
	if len(r.Suppressions) == 0 {
		return
	}
	w.blank()
	w.line("Suppressions")
	for _, s := range r.Suppressions {
		w.wrap("  ", strings.ToUpper(s.State)+" "+s.RuleID+" "+s.Resource.String()+": "+s.Reason)
	}
}

func categories(r *contract.Report) []string {
	seen := map[string]bool{}
	var out []string
	for _, t := range r.Targets {
		for c := range t.Categories {
			if !seen[c] {
				seen[c] = true
				out = append(out, c)
			}
		}
	}
	sort.Strings(out)
	return out
}

func cell(n contract.OutcomeCounts) string {
	var parts []string
	if n.FailBlocker > 0 {
		parts = append(parts, plural(n.FailBlocker, "blocker", "blockers"))
	}
	if n.FailWarning > 0 {
		parts = append(parts, plural(n.FailWarning, "warning", "warnings"))
	}
	if n.FailInformation > 0 {
		parts = append(parts, plural(n.FailInformation, "notice", "notices"))
	}
	if u := n.UnknownBlocker + n.UnknownWarning + n.UnknownInformation; u > 0 {
		parts = append(parts, plural(u, "unknown", "unknown"))
	}
	if n.Suppressed > 0 {
		parts = append(parts, plural(n.Suppressed, "suppressed", "suppressed"))
	}
	if len(parts) == 0 {
		if n.Pass == 0 {
			return "not applicable"
		}
		return plural(n.Pass, "check passed", "checks passed")
	}
	return strings.Join(parts, ", ")
}

func textMatrix(w *writer, r *contract.Report) {
	if len(r.Targets) < 2 {
		return
	}
	w.blank()
	w.line("Matrix")
	width := 12
	for _, t := range r.Targets {
		width = max(width, len(t.ProfileID))
	}
	for _, c := range categories(r) {
		w.line("  %s", c)
		for _, t := range r.Targets {
			w.line("    %-*s  %s", width, t.ProfileID, cell(t.Categories[c]))
		}
	}
}
