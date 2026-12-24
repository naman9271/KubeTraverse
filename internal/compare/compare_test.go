package compare_test

import (
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/config"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const claim = "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: a}\nspec: {accessModes: [ReadWriteOnce], storageClassName: gp3}\n"

const other = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: other}\n"

var (
	gp3       = testkit.StorageClasses(contract.StorageClass{Name: "gp3", Provisioner: "x"})
	forbidden = testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)
)

func reports(t *testing.T, before, after *contract.Report) *contract.ComparisonReport {
	t.Helper()
	r, err := compare.Reports(before, after)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(contract.KindComparison, r); err != nil {
		t.Fatal(err)
	}
	return r
}

func change(r *contract.ComparisonReport, rule string) *contract.FindingChange {
	for _, c := range r.FindingChanges {
		if c.RuleID == rule {
			return &c
		}
	}
	return nil
}

func TestTransitions(t *testing.T) {
	run := func(manifests string, opts assess.Options, mods ...testkit.Mod) *contract.Report {
		return testkit.Assess(t, manifests, opts, testkit.Profile(t, mods...))
	}
	failing := run(claim, assess.Options{})
	passing := run(claim, assess.Options{}, gp3)
	hidden := run(claim, assess.Options{}, forbidden)
	excluded := run(claim, assess.Options{Exclusions: []config.Exclusion{{Resource: config.Selector{Kind: "PersistentVolumeClaim", Namespace: "demo", Name: "a"}, Reason: "x"}}})
	cases := []struct {
		name          string
		before, after *contract.Report
		want          string
	}{
		{"fixed", failing, passing, compare.Resolved},
		{"broken", passing, failing, compare.New},
		{"same", failing, failing, compare.Unchanged},
		{"evidence disappears", failing, hidden, compare.EvidenceLost},
		{"evidence appears", hidden, failing, compare.EvidenceGained},
		{"object removed", failing, run(other, assess.Options{}), compare.RemovedFromInput},
		{"object added", run(other, assess.Options{}), failing, compare.New},
		{"object excluded", failing, excluded, compare.NotComparable},
		{"requirement removed", failing, run("apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: a}\nspec: {accessModes: [ReadWriteOnce]}\n", assess.Options{}), compare.NoLongerApplies},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := change(reports(t, c.before, c.after), "KT-STOR-001")
			if got == nil || got.Transition != c.want {
				t.Fatalf("want %s, got %+v", c.want, got)
			}
		})
	}
	if c := change(reports(t, passing, passing), "KT-STOR-001"); c != nil {
		t.Errorf("two passing results are listed as a change: %+v", c)
	}
}

func TestRuleVersionChangeIsNotEquivalent(t *testing.T) {
	before := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t))
	after := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t, gp3))
	for i := range after.Rules {
		if after.Rules[i].RuleID == "KT-STOR-001" {
			after.Rules[i].RuleVersion = "2"
		}
	}
	r := reports(t, before, after)
	if c := change(r, "KT-STOR-001"); c == nil || c.Equivalent {
		t.Fatalf("the change is labelled equivalent: %+v", c)
	}
	if len(r.RuleVersionChanges) != 1 {
		t.Errorf("got rule version changes %v", r.RuleVersionChanges)
	}
}

func TestNewFailures(t *testing.T) {
	before := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t, gp3))
	after := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t))
	if n := compare.NewFailures(reports(t, before, after), contract.SeverityBlocker.Rank()); n != 1 {
		t.Errorf("want 1 new failure, got %d", n)
	}
	if n := compare.NewFailures(reports(t, after, before), contract.SeverityWarning.Rank()); n != 0 {
		t.Errorf("want no new failures after a fix, got %d", n)
	}
}

func TestSeverityAndSuppressionChanges(t *testing.T) {
	entry := config.Suppression{RuleID: "KT-STOR-001", Resource: config.Selector{Kind: "PersistentVolumeClaim", Namespace: "demo", Name: "a"}, Reason: "x"}
	mapped := assess.Options{Mappings: []config.Mapping{{From: "gp3", To: "local-path", Reason: "x"}}}
	blocker := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t))
	warning := testkit.Assess(t, claim, mapped, testkit.Profile(t))
	suppressed := testkit.Assess(t, claim, assess.Options{Suppressions: []config.Suppression{entry}}, testkit.Profile(t))
	passing := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t, gp3))
	for _, c := range []struct {
		name          string
		before, after *contract.Report
		transition    string
		failures      int
	}{
		{"less severe", blocker, warning, compare.Changed, 0},
		{"more severe", warning, blocker, compare.Changed, 1},
		{"suppressed", blocker, suppressed, compare.Changed, 0},
		{"no longer suppressed", suppressed, blocker, compare.Changed, 1},
		{"another problem", blocker, testkit.Assess(t, strings.Replace(claim, "gp3", "io2", 1), assess.Options{}, testkit.Profile(t)), compare.New, 1},
		{"new and suppressed", passing, suppressed, compare.New, 0},
		{"same", blocker, blocker, compare.Unchanged, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := reports(t, c.before, c.after)
			if got := change(r, "KT-STOR-001"); got == nil || got.Transition != c.transition {
				t.Errorf("want %s, got %+v", c.transition, got)
			}
			if n := compare.NewFailures(r, contract.SeverityWarning.Rank()); n != c.failures {
				t.Errorf("want %d new failures, got %d", c.failures, n)
			}
		})
	}
}

func TestPlannedPrerequisiteIsNotLostEvidence(t *testing.T) {
	before := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t))
	after := testkit.Assess(t, claim+"---\napiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: gp3}\nprovisioner: x\n", assess.Options{}, testkit.Profile(t))
	if c := change(reports(t, before, after), "KT-STOR-001"); c == nil || c.Transition != compare.Changed {
		t.Errorf("got %+v", c)
	}
}

func TestProfiles(t *testing.T) {
	r := compare.Profiles(testkit.Profile(t, testkit.ID("a"), gp3), testkit.Profile(t, testkit.ID("b")))
	if err := schema.Validate(contract.KindComparison, r); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, c := range r.CapabilityChanges {
		got[c.Section+" "+c.Subject] = c.Change
	}
	if got["storageClasses gp3"] != compare.Removed || got["storageClasses local-path"] != compare.Added {
		t.Fatalf("got %v", got)
	}
}

func TestMissingEvidenceIsNotARemoval(t *testing.T) {
	r := compare.Profiles(testkit.Profile(t, testkit.ID("a"), gp3), testkit.Profile(t, testkit.ID("b"), forbidden))
	for _, c := range r.CapabilityChanges {
		if c.Section == string(contract.SectionStorageClasses) && c.Change == compare.Removed {
			t.Fatalf("a forbidden inventory is reported as a removal: %+v", c)
		}
	}
	if len(r.CoverageChanges) != 1 {
		t.Errorf("the coverage change is not listed: %+v", r.CoverageChanges)
	}
}
