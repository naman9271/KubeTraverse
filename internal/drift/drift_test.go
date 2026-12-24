package drift_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/drift"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/lockin"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func claim(name, class string) string {
	return "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: " + name + ", namespace: demo}\nspec: {storageClassName: " + class + ", accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}\n---\n"
}

const provider = "apiVersion: v1\nkind: Service\nmetadata: {name: a, namespace: demo, annotations: {service.beta.kubernetes.io/aws-load-balancer-type: nlb}}\nspec: {type: LoadBalancer}\n---\n"

var standard = testkit.StorageClasses(contract.StorageClass{Name: "standard", Provisioner: "x"})

func side(t *testing.T, manifests string, mods ...testkit.Mod) drift.Side {
	t.Helper()
	p := testkit.Profile(t, mods...)
	return drift.Side{Label: "side", Report: testkit.Assess(t, manifests, assess.Options{}, p), Profile: p, Providers: lockin.Of(graph.Build(testkit.Bundle(t, manifests)))}
}

func compare(t *testing.T, base, head drift.Side, failOn string) *contract.DriftReport {
	t.Helper()
	r, err := drift.Build(base, head, failOn, testkit.Now)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(contract.KindDrift, r); err != nil {
		t.Fatal(err)
	}
	if r.Passed != (len(r.Reasons) == 0) {
		t.Errorf("passed %t with reasons %v", r.Passed, r.Reasons)
	}
	return r
}

func TestOnlyNewProblemsFail(t *testing.T) {
	good, old, both := claim("a", "standard"), claim("b", "gp2"), claim("c", "gp3")
	cases := []struct {
		name          string
		base, head    string
		failOn        string
		passed        bool
		blockers, fix int
	}{
		{"nothing changed", good + old, good + old, assess.FailOnBlocker, true, 0, 0},
		{"a new blocker", good + old, good + old + both, assess.FailOnBlocker, false, 1, 0},
		{"a new blocker that is only reported", good + old, good + old + both, assess.FailOnNever, true, 1, 0},
		{"a class that broke", good, claim("a", "gp2"), assess.FailOnBlocker, false, 1, 0},
		{"a class that was fixed", old, claim("b", "standard"), assess.FailOnBlocker, true, 0, 1},
		{"a removed object is not a fix", good + old, good, assess.FailOnBlocker, true, 0, 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := compare(t, side(t, c.base, standard), side(t, c.head, standard), c.failOn)
			if r.Passed != c.passed || r.NewBlockers != c.blockers || r.Resolved != c.fix {
				t.Errorf("passed %t, new blockers %d, resolved %d", r.Passed, r.NewBlockers, r.Resolved)
			}
		})
	}
}

func TestWarningsAndProviders(t *testing.T) {
	base, head := side(t, claim("a", "standard"), standard), side(t, claim("a", "standard")+provider, standard)
	r := compare(t, base, head, assess.FailOnBlocker)
	if len(r.ProvidersAdded) != 1 || r.ProvidersAdded[0].Provider != "aws" || len(r.ProvidersRemoved) != 0 {
		t.Errorf("added %+v, removed %+v", r.ProvidersAdded, r.ProvidersRemoved)
	}
	if r = compare(t, head, base, assess.FailOnBlocker); len(r.ProvidersRemoved) != 1 {
		t.Errorf("removed %+v", r.ProvidersRemoved)
	}
}

func TestTargetChanges(t *testing.T) {
	manifests := claim("a", "standard")
	lost := compare(t, side(t, manifests, standard), side(t, manifests, testkit.StorageClasses()), assess.FailOnBlocker)
	if lost.Passed || lost.NewBlockers != 1 || len(lost.CapabilitiesLost) != 1 || lost.CapabilitiesLost[0].Subject != "standard" {
		t.Errorf("got %+v", lost)
	}
	changed := compare(t, side(t, manifests, standard), side(t, manifests, testkit.StorageClasses(contract.StorageClass{Name: "standard", Provisioner: "y"})), assess.FailOnBlocker)
	if len(changed.CapabilitiesLost) != 0 || len(changed.CapabilitiesChanged) == 0 {
		t.Errorf("got %+v", changed)
	}
}

func TestLostEvidenceIsNotAFix(t *testing.T) {
	manifests := claim("a", "gp2")
	r := compare(t, side(t, manifests, standard), side(t, manifests, testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)), assess.FailOnBlocker)
	if r.Resolved != 0 || r.EvidenceLost == 0 || !strings.Contains(strings.Join(r.Limitations, " "), "They are not resolved") {
		t.Errorf("resolved %d, lost %d, %v", r.Resolved, r.EvidenceLost, r.Limitations)
	}
	if len(r.CoverageChanges) == 0 {
		t.Error("the lost permission is not reported")
	}
}

func TestRuleVersionsAreCompared(t *testing.T) {
	base, head := side(t, claim("a", "gp2"), standard), side(t, claim("a", "gp2"), standard)
	for i := range base.Report.Rules {
		if base.Report.Rules[i].RuleID == "KT-STOR-001" {
			base.Report.Rules[i].RuleVersion = "0"
		}
	}
	if r := compare(t, base, head, assess.FailOnBlocker); len(r.RuleVersionChanges) != 1 || !r.Passed {
		t.Errorf("got %+v", r)
	}
}

func state(t *testing.T, manifests string, mods ...testkit.Mod) *contract.MonitorState {
	t.Helper()
	s := side(t, manifests, mods...)
	capabilities, err := drift.CapabilityDigest(s.Profile.Profile)
	if err != nil {
		t.Fatal(err)
	}
	set, err := drift.RulesDigest(catalog.All(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return &contract.MonitorState{SchemaVersion: contract.SchemaVersion, Kind: contract.KindMonitor, Tool: s.Report.Tool, RecordedAt: testkit.Collected, InputDigest: s.Report.Input.Digest, CapabilityDigest: capabilities, RulesDigest: set, SettingsDigest: set, Report: *s.Report, Profile: *s.Profile.Profile}
}

func TestMonitorChanges(t *testing.T) {
	base := state(t, claim("a", "standard"), standard)
	if got := drift.Changes(nil, base); len(got) != 1 || got[0] != drift.FirstRun {
		t.Errorf("first run: %v", got)
	}
	later := func(p *contract.Profile) { p.CollectedAt = "2026-12-20T11:00:00Z" }
	if got := drift.Changes(base, state(t, claim("a", "standard"), standard, later)); len(got) != 0 {
		t.Errorf("a new snapshot with the same facts counts as a change: %v", got)
	}
	if got := drift.Changes(base, state(t, claim("a", "gp2"), standard)); len(got) != 1 || got[0] != drift.ChangedManifests {
		t.Errorf("manifests: %v", got)
	}
	if got := drift.Changes(base, state(t, claim("a", "standard"))); len(got) != 1 || got[0] != drift.ChangedCapabilities {
		t.Errorf("capabilities: %v", got)
	}
	expired := *base
	expired.Report.Policy.Passed = !expired.Report.Policy.Passed
	if got := drift.Changes(base, &expired); len(got) != 1 || got[0] != drift.ChangedResult {
		t.Errorf("a different result from the same inputs: %v", got)
	}
	other := *base
	other.RulesDigest, other.SettingsDigest = "x", "y"
	if got := drift.Changes(base, &other); len(got) != 2 {
		t.Errorf("rules and settings: %v", got)
	}
}

func TestRulesDigestFollowsVersionsAndPacks(t *testing.T) {
	all := catalog.All()
	base, err := drift.RulesDigest(all, nil)
	if err != nil {
		t.Fatal(err)
	}
	changed := append([]rules.Rule{}, all...)
	changed[0].Version = "99"
	for name, x := range map[string]struct {
		list  []rules.Rule
		packs []contract.PassportPack
	}{"a version": {changed, nil}, "a removed rule": {all[1:], nil}, "a pack": {all, []contract.PassportPack{{Name: "a", Digest: "b"}}}} {
		if got, err := drift.RulesDigest(x.list, x.packs); err != nil || got == base {
			t.Errorf("%s did not change the digest: %v", name, err)
		}
	}
}

func TestStateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	raw, err := json.Marshal(state(t, claim("a", "standard"), standard))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := drift.LoadState(context.Background(), path); err != nil || s.Report.Input.Objects != 1 {
		t.Fatalf("got %+v, %v", s, err)
	}
	if err := os.WriteFile(path, []byte(`{"kind": "MonitorState"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{path, path + "x"} {
		if _, err := drift.LoadState(context.Background(), p); err == nil {
			t.Errorf("%s was accepted", p)
		}
	}
}
