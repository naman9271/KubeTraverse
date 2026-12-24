package report

import (
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var markdownEscaper = strings.NewReplacer(
	"\\", "\\\\", "`", "\\`", "*", "\\*", "_", "\\_", "[", "\\[", "]", "\\]", "<", "&lt;", ">", "&gt;", "&", "&amp;", "|", "\\|", "#", "\\#", "!", "\\!", "~", "\\~", "@", "&#64;",
)

func md(s string) string { return markdownEscaper.Replace(evidence.SafeText(s)) }

func Markdown(r *contract.Report) []byte {
	w := &writer{}
	w.line("# Portability assessment")
	w.blank()
	verdict := "passed"
	if !r.Policy.Passed {
		verdict = "failed"
	}
	w.line("Policy %s: %sfail on %s, unknown results %s.", verdict, md(mode(r)), md(r.Policy.FailOn), md(r.Policy.UnknownPolicy))
	w.blank()
	for _, reason := range r.Policy.Reasons {
		w.line("- %s", md(reason))
	}
	for _, note := range r.Policy.Notes {
		w.line("- Note: %s", md(note))
	}
	if len(r.Policy.Reasons)+len(r.Policy.Notes) > 0 {
		w.blank()
	}
	w.line("This report describes the supplied manifests and evidence only. It does not certify that a workload will run, and unknown results are not successes.")
	w.blank()
	w.line("| Item | Value |")
	w.line("|---|---|")
	w.line("| Tool | KubeTraverse %s, ruleset %s |", md(r.Tool.Version), md(r.Tool.RulesetVersion))
	w.line("| Assessed at | %s |", md(r.AssessedAt))
	w.line("| Input | %s, digest %s |", plural(r.Input.Objects, "object", "objects"), md(r.Input.Digest))
	if r.Source != nil {
		w.line("| Source profile | %s, collected %s |", md(r.Source.ProfileID), md(r.Source.CollectedAt))
	}
	w.blank()
	w.line("## Matrix")
	w.blank()
	header, rule := "| Category |", "|---|"
	for _, t := range r.Targets {
		header += " " + md(t.ProfileID) + " |"
		rule += "---|"
	}
	w.line("%s", header)
	w.line("%s", rule)
	for _, c := range categories(r) {
		row := "| " + md(c) + " |"
		for _, t := range r.Targets {
			row += " " + cell(t.Categories[c]) + " |"
		}
		w.line("%s", row)
	}
	findings := byID(r)
	for _, t := range r.Targets {
		w.blank()
		w.line("## Target %s", md(t.ProfileID))
		w.blank()
		w.line("Collected %s. Coverage %s.", md(t.CollectedAt), md(string(t.CoverageState)))
		if t.Stale {
			w.line("The evidence is stale, so observations from it are treated as unknown.")
		}
		if t.ProfileOrigin == contract.OriginExample {
			w.line("This profile is an illustrative example and does not describe a real cluster.")
		}
		w.blank()
		w.line("| Evidence section | Coverage |")
		w.line("|---|---|")
		for _, s := range contract.Sections() {
			c, ok := t.Coverage[s]
			if !ok {
				c = contract.CoverageNotCollected
			}
			w.line("| %s | %s |", md(string(s)), md(string(c)))
		}
		causes := causesFor(r, t.ProfileID)
		if len(causes) == 0 {
			w.blank()
			w.line("No confirmed or unknown findings.")
			continue
		}
		for _, c := range causes {
			f := lead(c, findings)
			w.blank()
			w.line("### %s: %s", label(c.Outcome, c.Severity), md(c.Requirement))
			w.blank()
			w.line("%s", md(f.Message))
			w.blank()
			rulesSeen := f.RuleID
			if also := others(c, f, findings); also != "" {
				rulesSeen += ", " + also
			}
			w.line("- Rules: %s", md(rulesSeen))
			if at := location(f.Origin); at != "" {
				w.line("- Location: %s, field %s", md(at), md(f.Field))
			}
			if f.Confidence != "" {
				w.line("- Confidence: %s", md(string(f.Confidence)))
			}
			w.line("- Evidence: %s", md(strings.Join(f.EvidenceIDs, ", ")))
			if len(f.MissingEvidence) > 0 {
				w.line("- Missing evidence: %s", md(strings.Join(f.MissingEvidence, "; ")))
			}
			if f.Remediation != "" {
				w.line("- Next step: %s", md(f.Remediation))
			}
			for _, l := range f.Limitations {
				w.line("- Limitation: %s", md(l))
			}
			w.line("- Affected paths:")
			for i, p := range c.ImpactPaths {
				if i == 20 {
					w.line("  - and %d more", len(c.ImpactPaths)-i)
					break
				}
				w.line("  - %s", md(p))
			}
		}
	}
	if len(r.Skipped) > 0 {
		w.blank()
		w.line("## Not assessed")
		w.blank()
		for _, s := range r.Skipped {
			subject := s.Path
			if s.Resource != nil {
				subject = s.Resource.String()
			}
			w.line("- %s: %s", md(subject), md(s.Reason))
		}
	}
	if len(r.Suppressions) > 0 {
		w.blank()
		w.line("## Suppressions")
		w.blank()
		for _, s := range r.Suppressions {
			w.line("- %s %s on %s: %s", md(s.State), md(s.RuleID), md(s.Resource.String()), md(s.Reason))
		}
	}
	w.blank()
	w.line("## Limitations")
	w.blank()
	for _, l := range r.Limitations {
		w.line("- %s", md(l))
	}
	return w.bytes()
}
