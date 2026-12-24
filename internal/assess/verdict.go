package assess

import (
	"fmt"
	"strings"

	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	VerdictBlocked      = "blocked"
	VerdictAtRisk       = "at_risk"
	VerdictUndetermined = "undetermined"
	VerdictNone         = "no_known_blocker"
	VerdictNotAssessed  = "not_assessed"
)

func Verdict(c contract.OutcomeCounts) string {
	switch {
	case c.FailBlocker > 0:
		return VerdictBlocked
	case c.UnknownBlocker > 0:
		return VerdictUndetermined
	case c.FailWarning > 0:
		return VerdictAtRisk
	case c.UnknownWarning > 0:
		return VerdictUndetermined
	}
	return VerdictNone
}

func VerdictText(v string) string {
	switch v {
	case VerdictBlocked:
		return "blocked"
	case VerdictAtRisk:
		return "at risk"
	case VerdictUndetermined:
		return "undetermined"
	case VerdictNotAssessed:
		return "not assessed"
	}
	return "no known blocker"
}

func ByResource(r *contract.Report, target string) map[string]contract.OutcomeCounts {
	out := map[string]contract.OutcomeCounts{}
	for _, f := range r.Findings {
		if f.TargetProfile != target || f.Resource.Kind == contract.KindProfile {
			continue
		}
		id := f.Resource.Identity()
		c := out[id]
		add(&c, f)
		out[id] = c
	}
	return out
}

func Count(c *contract.OutcomeCounts, f contract.Finding) { add(c, f) }

func Excluded(r *contract.Report) int {
	n := 0
	for _, s := range r.Skipped {
		if s.Source == "exclusion" {
			n++
		}
	}
	return n
}

func SetAside(suppressed, excluded int) string {
	var parts []string
	if suppressed > 0 {
		parts = append(parts, fmt.Sprintf("%d suppressed", suppressed))
	}
	if excluded > 0 {
		parts = append(parts, fmt.Sprintf("%d excluded", excluded))
	}
	return strings.Join(parts, ", ")
}
