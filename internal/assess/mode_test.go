package assess_test

import (
	"context"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func TestModes(t *testing.T) {
	config := "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c, namespace: demo}\n"
	portable := config + "---\napiVersion: v1\nkind: Pod\nmetadata: {name: p, namespace: demo}\nspec: {volumes: [{name: c, configMap: {name: c}}], containers: [{name: main, image: \"nginx:1\"}]}\n"
	unknown := "apiVersion: v1\nkind: Pod\nmetadata: {name: p, namespace: demo}\nspec: {volumes: [{name: c, configMap: {name: gone}}], containers: [{name: main, image: \"nginx:1\"}]}\n"
	planned := "apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: fast}\nprovisioner: rancher.io/local-path\n---\napiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: c, namespace: demo}\nspec: {storageClassName: fast}\n"
	hidden := testkit.Cover(contract.SectionAdmissionPolicies, contract.CoverageForbidden)
	uncollected := testkit.Cover(contract.SectionAdmissionPolicies, contract.CoverageNotCollected)
	for _, c := range []struct {
		name, manifests  string
		mods             []testkit.Mod
		standard, strict bool
	}{
		{"portable", portable, nil, true, true},
		{"unknown reference", unknown, nil, true, false},
		{"confirmed blocker", claim("c", "gone"), nil, false, false},
		{"incomplete discovery", config, []testkit.Mod{hidden}, true, false},
		{"evidence that was never collected", config, []testkit.Mod{uncollected}, true, false},
		{"prerequisite in the bundle", planned, nil, true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			target := testkit.Profile(t, c.mods...)
			standard := testkit.Assess(t, c.manifests, assess.Options{}, target)
			strict := testkit.Assess(t, c.manifests, assess.Options{Mode: assess.ModeStrict}, target)
			if standard.Policy.Passed != c.standard || standard.Policy.Mode != assess.ModeStandard {
				t.Errorf("standard mode: want %t, got %+v", c.standard, standard.Policy)
			}
			if strict.Policy.Passed != c.strict || strict.Policy.Mode != assess.ModeStrict {
				t.Errorf("strict mode: want %t, got %+v", c.strict, strict.Policy)
			}
			if standard.Policy.Passed && !strings.Contains(strings.Join(standard.Policy.Notes, " "), "not proof of portability") {
				t.Error("a standard pass does not state its limits")
			}
			if standard.FindingsDigest != strict.FindingsDigest {
				t.Error("the mode changes the findings")
			}
		})
	}
	r := testkit.Assess(t, planned, assess.Options{Mode: assess.ModeStrict}, testkit.Profile(t))
	if !strings.Contains(strings.Join(r.Policy.Notes, " "), "supplied manifests themselves") {
		t.Errorf("the planned prerequisite is not mentioned: %v", r.Policy.Notes)
	}
}

func TestStrictModeCannotIgnoreUnknowns(t *testing.T) {
	b := testkit.Bundle(t, claim("c", "local-path"))
	for _, opts := range []assess.Options{
		{Mode: "loose"},
		{Mode: assess.ModeStrict, FailOn: assess.FailOnNever},
		{Mode: assess.ModeStrict, UnknownPolicy: assess.UnknownReport},
	} {
		opts.Bundle, opts.Targets = b, []*profile.Loaded{testkit.Profile(t)}
		if _, err := assess.Run(context.Background(), opts); err == nil {
			t.Errorf("accepted: %+v", opts.Mode)
		}
	}
}

func TestConfidence(t *testing.T) {
	declared := testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "io2", Available: true})
	unreadable := testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)
	for _, c := range []struct {
		name, class string
		mods        []testkit.Mod
		want        contract.Confidence
	}{
		{"observed", "gp3", nil, contract.ConfidenceHigh},
		{"declared", "io2", []testkit.Mod{declared, unreadable}, contract.ConfidenceMedium},
		{"unknown", "gp3", []testkit.Mod{unreadable}, contract.ConfidenceLow},
	} {
		f := testkit.One(t, testkit.Assess(t, claim("a", c.class), assess.Options{}, testkit.Profile(t, c.mods...)), "KT-STOR-001")
		if f.Confidence != c.want {
			t.Errorf("%s: want %s, got %s (%s)", c.name, c.want, f.Confidence, f.Message)
		}
	}
}

func TestExternalEvidenceIsChecked(t *testing.T) {
	x := &contract.ExternalEvidence{ID: "a", Scope: contract.ExternalScope{ProfileID: "elsewhere"}}
	b := testkit.Bundle(t, claim("c", "local-path"))
	for _, list := range [][]*contract.ExternalEvidence{{x}, {{ID: "a"}, {ID: "a"}}} {
		if _, err := assess.Run(context.Background(), assess.Options{Bundle: b, Targets: []*profile.Loaded{testkit.Profile(t)}, External: list}); err == nil {
			t.Error("inconsistent evidence was accepted")
		}
	}
}
