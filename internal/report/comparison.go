package report

import (
	"fmt"
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func summary(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, plural(m[k], strings.ReplaceAll(k, "_", " "), strings.ReplaceAll(k, "_", " ")))
	}
	if len(parts) == 0 {
		return "no differences"
	}
	return strings.Join(parts, ", ")
}

func ComparisonText(r *contract.ComparisonReport) []byte {
	w := &writer{}
	w.line("Comparison of %s", r.Mode)
	w.line("Before  %s, %s, %s", evidence.SafeText(strings.Join(r.Before.ProfileIDs, ", ")), r.Before.Timestamp, short(r.Before.Digest))
	w.line("After   %s, %s, %s", evidence.SafeText(strings.Join(r.After.ProfileIDs, ", ")), r.After.Timestamp, short(r.After.Digest))
	if r.InputChanged {
		w.line("The assessed input changed between the two reports.")
	}
	if r.Mode == "reports" && r.ProfileChanged {
		w.line("The target evidence changed between the two reports.")
	}
	for _, c := range r.RuleVersionChanges {
		w.line("Rule change: %s", evidence.SafeText(c))
	}
	if len(r.CoverageChanges) > 0 {
		w.blank()
		w.line("Coverage")
		for _, c := range r.CoverageChanges {
			w.line("  %s: %s -> %s", c.Section, c.Before, c.After)
		}
	}
	if len(r.CapabilityChanges) > 0 {
		w.blank()
		w.line("Capabilities")
		for _, c := range r.CapabilityChanges {
			w.line("  %-8s %s %s", c.Change, c.Section, evidence.SafeText(c.Subject))
			if c.Before != "" || c.After != "" {
				w.wrap("           before ", c.Before)
				w.wrap("           after  ", c.After)
			}
			if c.Reason != "" {
				w.wrap("           ", c.Reason)
			}
		}
	}
	if len(r.FindingChanges) > 0 {
		w.blank()
		w.line("Findings")
		for _, c := range r.FindingChanges {
			w.line("  %-20s %s %s %s", strings.ReplaceAll(c.Transition, "_", " "), c.RuleID, evidence.SafeText(c.Resource.String()), evidence.SafeText(c.Field))
			if c.Transition != "unchanged" || !c.Equivalent {
				w.wrap("    ", c.Reason)
			}
		}
	}
	w.blank()
	w.line("Summary: %s", summary(r.Summary))
	for _, l := range r.Limitations {
		w.wrap("", l)
	}
	return w.bytes()
}

func ComparisonMarkdown(r *contract.ComparisonReport) []byte {
	w := &writer{}
	w.line("# Comparison of %s", md(r.Mode))
	w.blank()
	w.line("| Side | Profiles | Time | Digest |")
	w.line("|---|---|---|---|")
	w.line("| Before | %s | %s | %s |", md(strings.Join(r.Before.ProfileIDs, ", ")), md(r.Before.Timestamp), md(r.Before.Digest))
	w.line("| After | %s | %s | %s |", md(strings.Join(r.After.ProfileIDs, ", ")), md(r.After.Timestamp), md(r.After.Digest))
	w.blank()
	w.line("Summary: %s.", md(summary(r.Summary)))
	if len(r.RuleVersionChanges) > 0 {
		w.blank()
		for _, c := range r.RuleVersionChanges {
			w.line("- Rule change: %s", md(c))
		}
	}
	if len(r.CoverageChanges) > 0 {
		w.blank()
		w.line("| Evidence section | Before | After |")
		w.line("|---|---|---|")
		for _, c := range r.CoverageChanges {
			w.line("| %s | %s | %s |", md(c.Section), md(string(c.Before)), md(string(c.After)))
		}
	}
	if len(r.CapabilityChanges) > 0 {
		w.blank()
		w.line("| Change | Section | Subject | Before | After |")
		w.line("|---|---|---|---|---|")
		for _, c := range r.CapabilityChanges {
			w.line("| %s | %s | %s | %s | %s |", md(c.Change), md(c.Section), md(c.Subject), md(c.Before), md(c.After))
		}
	}
	if len(r.FindingChanges) > 0 {
		w.blank()
		w.line("| Transition | Rule | Resource | Field | Reason |")
		w.line("|---|---|---|---|---|")
		for _, c := range r.FindingChanges {
			w.line("| %s | %s | %s | %s | %s |", md(strings.ReplaceAll(c.Transition, "_", " ")), md(c.RuleID), md(c.Resource.String()), md(c.Field), md(c.Reason))
		}
	}
	w.blank()
	for _, l := range r.Limitations {
		w.line("- %s", md(l))
	}
	return w.bytes()
}

func ValidationText(r *contract.ValidationReport) []byte {
	w := &writer{}
	w.line("Server-side dry run for profile %s at %s", evidence.SafeText(r.ProfileID), r.ValidatedAt)
	counts := map[string]int{}
	for _, v := range r.Results {
		counts[string(v.Outcome)]++
		w.blank()
		w.line("%-12s %s", strings.ToUpper(string(v.Outcome)), evidence.SafeText(v.Resource.String()))
		if v.Category != "" {
			w.line("  category  %s", evidence.SafeText(v.Category))
		}
		if v.HTTPStatus > 0 {
			w.wrap("  response  ", strings.TrimSpace(fmt.Sprintf("HTTP %d %s", v.HTTPStatus, v.StatusReason)))
		}
		for _, f := range v.FieldPaths {
			w.line("  field     %s", evidence.SafeText(f))
		}
		if v.Reason != "" {
			w.wrap("  reason    ", v.Reason)
		}
		unattributed := 0
		for _, m := range v.Mutations {
			if m.Attribution != "api-default" {
				unattributed++
				w.line("  %-9s %s", m.Change, evidence.SafeText(m.Path))
			}
		}
		if n := len(v.Mutations) - unattributed; n > 0 {
			w.line("  defaults  %s added by known API defaulting", plural(n, "field", "fields"))
		}
		for _, l := range v.Limitations {
			w.wrap("  note      ", l)
		}
	}
	w.blank()
	w.line("Summary: %s", summary(counts))
	for _, l := range r.Limitations {
		w.wrap("", l)
	}
	return w.bytes()
}
