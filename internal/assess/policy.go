package assess

import (
	"fmt"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func threshold(failOn string) int {
	switch failOn {
	case FailOnBlocker:
		return contract.SeverityBlocker.Rank()
	case FailOnWarning:
		return contract.SeverityWarning.Rank()
	}
	return contract.SeverityBlocker.Rank() + 1
}

func applyPolicy(r *contract.Report, opts Options) error {
	r.Policy = contract.PolicyResult{FailOn: opts.FailOn, UnknownPolicy: opts.UnknownPolicy, Passed: true}
	if opts.MaxAge > 0 {
		r.Policy.MaxEvidenceAge = opts.MaxAge.String()
	}
	known := map[string]contract.Finding{}
	var earlier, current map[string]string
	if opts.Baseline != nil {
		digest, err := evidence.Digest(opts.Baseline)
		if err != nil {
			return &InternalError{Reason: "baseline digest could not be computed"}
		}
		r.Baseline = &contract.BaselineResult{
			Digest:             digest,
			InputChanged:       opts.Baseline.Input.Digest != r.Input.Digest,
			ProfileChanged:     profilesChanged(opts.Baseline, r),
			RuleVersionChanges: RuleVersionChanges(opts.Baseline, r),
		}
		earlier, current = Requirements(opts.Baseline), Requirements(r)
		for _, f := range opts.Baseline.Findings {
			if f.Suppression == nil {
				known[f.ID] = f
			}
		}
	}
	limit := threshold(opts.FailOn)
	fails, unknowns := map[string]int{}, map[string]int{}
	for _, f := range r.Findings {
		if f.Suppression != nil {
			continue
		}
		before, inBaseline := known[f.ID]
		inBaseline = inBaseline && SameProblem(before, f, earlier, current)
		switch f.Outcome {
		case contract.OutcomeFail:
			old := inBaseline && before.Outcome == contract.OutcomeFail && before.Severity.Rank() >= f.Severity.Rank()
			if r.Baseline != nil {
				if old {
					r.Baseline.KnownFailures = append(r.Baseline.KnownFailures, f.ID)
				} else {
					r.Baseline.NewFailures = append(r.Baseline.NewFailures, f.ID)
				}
			}
			if !old && f.Severity.Rank() >= limit {
				fails[f.TargetProfile]++
			}
		case contract.OutcomeUnknown:
			old := inBaseline && before.Outcome == contract.OutcomeUnknown && before.Severity.Rank() >= f.Severity.Rank()
			if !old && f.Severity.Rank() >= contract.SeverityWarning.Rank() {
				unknowns[f.TargetProfile]++
			}
		}
	}
	qualifier := ""
	if opts.Baseline != nil {
		qualifier = " not in the baseline"
	}
	for _, t := range r.Targets {
		if n := fails[t.ProfileID]; n > 0 {
			r.Policy.Passed = false
			r.Policy.Reasons = append(r.Policy.Reasons, fmt.Sprintf("%s: confirmed findings at or above %s%s: %d", t.ProfileID, opts.FailOn, qualifier, n))
		}
		if n := unknowns[t.ProfileID]; n > 0 && opts.UnknownPolicy == UnknownFail {
			r.Policy.Passed = false
			r.Policy.Reasons = append(r.Policy.Reasons, fmt.Sprintf("%s: unknown findings of warning severity or higher%s: %d", t.ProfileID, qualifier, n))
		}
	}
	return nil
}

func Requirements(r *contract.Report) map[string]string {
	out := map[string]string{}
	for _, c := range r.RootCauses {
		for _, id := range c.FindingIDs {
			out[id] = c.Requirement
		}
	}
	return out
}

func SameProblem(before, after contract.Finding, earlier, current map[string]string) bool {
	x, y := earlier[before.ID], current[after.ID]
	if x != "" && y != "" && x != y {
		return false
	}
	if before.Outcome != after.Outcome {
		return true
	}
	known := map[string]bool{}
	for _, c := range before.Conditions {
		known[c] = true
	}
	for _, c := range after.Conditions {
		if !known[c] {
			return false
		}
	}
	return true
}

func profilesChanged(before, after *contract.Report) bool {
	if len(before.Targets) != len(after.Targets) {
		return true
	}
	digests := map[string]string{}
	for _, t := range before.Targets {
		digests[t.ProfileID] = t.ProfileDigest
	}
	for _, t := range after.Targets {
		if digests[t.ProfileID] != t.ProfileDigest {
			return true
		}
	}
	return false
}

func RuleVersionChanges(before, after *contract.Report) []string {
	versions := func(r *contract.Report) map[string]string {
		out := map[string]string{}
		for _, rule := range r.Rules {
			out[rule.RuleID] = rule.RuleVersion
		}
		return out
	}
	old, current := versions(before), versions(after)
	var out []string
	seen := map[string]bool{}
	for _, r := range [][]contract.RuleResult{before.Rules, after.Rules} {
		for _, rule := range r {
			id := rule.RuleID
			if seen[id] {
				continue
			}
			seen[id] = true
			a, inOld := old[id]
			b, inNew := current[id]
			switch {
			case !inOld:
				out = append(out, id+" added at version "+b)
			case !inNew:
				out = append(out, id+" removed, was version "+a)
			case a != b:
				out = append(out, id+" changed from version "+a+" to "+b)
			}
		}
	}
	return out
}
