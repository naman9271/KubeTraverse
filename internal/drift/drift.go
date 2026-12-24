package drift

import (
	"fmt"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/lockin"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type Side struct {
	Label     string
	Revision  string
	Report    *contract.Report
	Profile   *profile.Loaded
	Providers []contract.ProviderDependency
}

func (s Side) summary() contract.DriftSide {
	t := s.Report.Targets[0]
	return contract.DriftSide{
		Label: evidence.SafeText(s.Label), Revision: evidence.SafeText(s.Revision), InputDigest: s.Report.Input.Digest,
		ProfileID: t.ProfileID, ProfileDigest: t.ProfileDigest, Ruleset: evidence.SafeText(s.Report.Tool.RulesetVersion), Blockers: t.Counts.FailBlocker,
	}
}

func Build(base, head Side, failOn string, now time.Time) (*contract.DriftReport, error) {
	diff, err := compare.Reports(base.Report, head.Report)
	if err != nil {
		return nil, err
	}
	r := &contract.DriftReport{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindDrift, Tool: version.Tool(), ComparedAt: now.UTC().Format(assess.TimeLayout),
		Base: base.summary(), Head: head.summary(), FailOn: failOn, Passed: true,
		Changes: []contract.FindingChange{}, CapabilitiesLost: []contract.CapabilityChange{}, CapabilitiesChanged: []contract.CapabilityChange{},
		CoverageChanges: diff.CoverageChanges, RuleVersionChanges: diff.RuleVersionChanges,
		Limitations: append([]string{"Only newly confirmed findings affect the result. Findings that both sides have are still open and are counted as unchanged."}, diff.Limitations...),
	}
	r.ProvidersAdded, r.ProvidersRemoved = lockin.Diff(base.Providers, head.Providers)
	for _, c := range diff.FindingChanges {
		if c.Transition == compare.Unchanged {
			r.Unchanged++
			continue
		}
		r.Changes = append(r.Changes, c)
	}
	r.Resolved, r.EvidenceLost = diff.Summary[compare.Resolved], diff.Summary[compare.EvidenceLost]
	r.NewBlockers = compare.NewFailures(diff, contract.SeverityBlocker.Rank())
	r.NewWarnings = compare.NewFailures(diff, contract.SeverityWarning.Rank()) - r.NewBlockers
	if base.Profile != nil && head.Profile != nil && base.Profile.Digest != head.Profile.Digest {
		for _, c := range compare.Profiles(base.Profile, head.Profile).CapabilityChanges {
			if c.Change == compare.Removed {
				r.CapabilitiesLost = append(r.CapabilitiesLost, c)
			} else {
				r.CapabilitiesChanged = append(r.CapabilitiesChanged, c)
			}
		}
	}
	if r.EvidenceLost > 0 {
		r.Limitations = append(r.Limitations, "Some earlier results can no longer be confirmed, because evidence is missing. They are not resolved.")
	}
	count := 0
	switch failOn {
	case assess.FailOnBlocker:
		count = r.NewBlockers
	case assess.FailOnWarning:
		count = r.NewBlockers + r.NewWarnings
	}
	if count > 0 {
		r.Passed = false
		r.Reasons = []string{fmt.Sprintf("new confirmed findings at or above %s: %d", failOn, count)}
	}
	return r, nil
}
