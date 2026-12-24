package drift

import (
	"context"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	ChangedManifests    = "manifests"
	ChangedCapabilities = "target capabilities"
	ChangedRules        = "rules"
	ChangedSettings     = "settings"
	ChangedResult       = "result"
	FirstRun            = "first run"
)

func CapabilityDigest(p *contract.Profile) (string, error) {
	return evidence.Digest(struct {
		Scope        contract.ProfileScope                  `json:"scope"`
		Coverage     map[contract.Section]contract.Coverage `json:"coverage"`
		Capabilities contract.Capabilities                  `json:"capabilities"`
		Declarations []contract.Declaration                 `json:"declarations"`
	}{p.Scope, p.Coverage, p.Capabilities, p.Declarations})
}

func RulesDigest(list []rules.Rule, packs []contract.PassportPack) (string, error) {
	versions := map[string]string{"ruleset": version.Ruleset}
	for _, r := range list {
		versions[r.ID] = r.Version
	}
	for _, p := range packs {
		versions["pack "+p.Name] = p.Digest
	}
	return evidence.Digest(versions)
}

func LoadState(ctx context.Context, path string) (*contract.MonitorState, error) {
	body, err := input.ReadDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	var s contract.MonitorState
	if err := profile.DecodeInto(body, contract.KindMonitor, &s); err != nil {
		return nil, err
	}
	return &s, nil
}

func Changes(before, after *contract.MonitorState) []string {
	if before == nil {
		return []string{FirstRun}
	}
	var out []string
	for _, x := range []struct{ name, a, b string }{
		{ChangedManifests, before.InputDigest, after.InputDigest},
		{ChangedCapabilities, before.CapabilityDigest, after.CapabilityDigest},
		{ChangedRules, before.RulesDigest, after.RulesDigest},
		{ChangedSettings, before.SettingsDigest, after.SettingsDigest},
	} {
		if x.a != x.b {
			out = append(out, x.name)
		}
	}
	if len(out) == 0 && !sameResult(&before.Report, &after.Report) {
		out = append(out, ChangedResult)
	}
	return out
}

func sameResult(before, after *contract.Report) bool {
	digest := func(r *contract.Report) string {
		sum, err := evidence.Digest(struct {
			Findings     string
			Policy       contract.PolicyResult
			Suppressions []contract.SuppressionStatus
		}{r.FindingsDigest, r.Policy, r.Suppressions})
		if err != nil {
			return ""
		}
		return sum
	}
	a, b := digest(before), digest(after)
	return a != "" && a == b
}
