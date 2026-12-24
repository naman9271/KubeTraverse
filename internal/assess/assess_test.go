package assess_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/config"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func claim(name, class string) string {
	return fmt.Sprintf("---\napiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: %s}\nspec: {accessModes: [ReadWriteOnce], storageClassName: %s}\n", name, class)
}

var forbidden = testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)

func TestThresholds(t *testing.T) {
	blocker := claim("a", "gp3")
	warning := "apiVersion: v1\nkind: PersistentVolume\nmetadata: {name: p}\nspec: {hostPath: {path: /x}}\n"
	cases := []struct {
		name, manifests, failOn, unknown string
		mods                             []testkit.Mod
		passed                           bool
	}{
		{"blocker fails blocker", blocker, "blocker", "report", nil, false},
		{"blocker with never", blocker, "never", "report", nil, true},
		{"warning passes blocker", warning, "blocker", "report", nil, true},
		{"warning fails warning", warning, "warning", "report", nil, false},
		{"unknown is reported", blocker, "blocker", "report", []testkit.Mod{forbidden}, true},
		{"unknown fails when asked", blocker, "blocker", "fail", []testkit.Mod{forbidden}, false},
		{"unknown fails even with never", blocker, "never", "fail", []testkit.Mod{forbidden}, false},
		{"information never gates", claim("a", "local-path"), "warning", "fail", nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := testkit.Assess(t, c.manifests, assess.Options{FailOn: c.failOn, UnknownPolicy: c.unknown}, testkit.Profile(t, c.mods...))
			if r.Policy.Passed != c.passed {
				t.Fatalf("passed is %v: %v", r.Policy.Passed, r.Policy.Reasons)
			}
			if !c.passed && len(r.Policy.Reasons) == 0 {
				t.Error("a failed policy has no reason")
			}
		})
	}
}

func TestSharedRootCause(t *testing.T) {
	r := testkit.Assess(t, claim("a", "gp3")+claim("b", "gp3")+claim("c", "io2"), assess.Options{}, testkit.Profile(t))
	if got := r.Targets[0].BlockerRootCauses; got != 2 {
		t.Fatalf("want 2 blocker root causes, got %d", got)
	}
	for _, c := range r.RootCauses {
		if c.Requirement == "StorageClass/gp3" {
			want := []string{"PersistentVolumeClaim/demo/a -> StorageClass/gp3", "PersistentVolumeClaim/demo/b -> StorageClass/gp3"}
			if !reflect.DeepEqual(c.ImpactPaths, want) || len(c.FindingIDs) != 2 {
				t.Fatalf("unexpected root cause %+v", c)
			}
			return
		}
	}
	t.Fatal("no root cause for gp3")
}

func TestSuppressions(t *testing.T) {
	entry := config.Suppression{RuleID: "KT-STOR-001", Resource: config.Selector{Kind: "PersistentVolumeClaim", Namespace: "demo", Name: "a"}, Reason: "volume is created by hand"}
	run := func(s config.Suppression) *contract.Report {
		return testkit.Assess(t, claim("a", "gp3"), assess.Options{Suppressions: []config.Suppression{s}}, testkit.Profile(t))
	}
	active := run(entry)
	f := testkit.One(t, active, "KT-STOR-001")
	if !active.Policy.Passed || f.Suppression == nil || f.Outcome != contract.OutcomeFail {
		t.Errorf("a suppressed finding must stay visible as a failure and not gate: %+v", f)
	}
	if active.Targets[0].Counts.Suppressed != 1 || active.Suppressions[0].State != "active" {
		t.Errorf("suppression is not accounted for: %+v", active.Suppressions)
	}
	old := entry
	old.Expires = "2026-01-01T00:00:00Z"
	if r := run(old); r.Policy.Passed || r.Suppressions[0].State != "expired" {
		t.Errorf("an expired suppression still applies: %+v", r.Suppressions)
	}
	other := entry
	other.Resource.Name = "elsewhere"
	if r := run(other); r.Policy.Passed || r.Suppressions[0].State != "unused" {
		t.Errorf("an unused suppression is not reported: %+v", r.Suppressions)
	}
	scoped := entry
	scoped.TargetProfile = "another"
	if run(scoped).Policy.Passed {
		t.Error("a suppression for another target applies")
	}
}

func TestExclusions(t *testing.T) {
	x := config.Exclusion{Resource: config.Selector{Kind: "PersistentVolumeClaim", Namespace: "demo", Name: "a"}, Reason: "handled elsewhere"}
	r := testkit.Assess(t, claim("a", "gp3")+claim("b", "local-path"), assess.Options{Exclusions: []config.Exclusion{x}}, testkit.Profile(t))
	if !r.Policy.Passed {
		t.Error("an excluded object gates the run")
	}
	found := false
	for _, s := range r.Skipped {
		found = found || s.Source == "exclusion" && s.Reason == "handled elsewhere"
	}
	if !found {
		t.Errorf("the exclusion is not disclosed: %+v", r.Skipped)
	}
}

func TestBaseline(t *testing.T) {
	target := testkit.Profile(t)
	first := testkit.Assess(t, claim("a", "gp3"), assess.Options{}, target)
	same := testkit.Assess(t, claim("a", "gp3"), assess.Options{Baseline: first}, target)
	if !same.Policy.Passed || len(same.Baseline.KnownFailures) == 0 || len(same.Baseline.NewFailures) != 0 {
		t.Errorf("known failures gate: %+v", same.Baseline)
	}
	more := testkit.Assess(t, claim("a", "gp3")+claim("b", "io2"), assess.Options{Baseline: first}, target)
	if more.Policy.Passed || len(more.Baseline.NewFailures) != 1 || !more.Baseline.InputChanged {
		t.Errorf("a new failure does not gate: %+v", more.Baseline)
	}
	hidden := testkit.Assess(t, claim("a", "gp3"), assess.Options{}, testkit.Profile(t, forbidden))
	worse := testkit.Assess(t, claim("a", "gp3"), assess.Options{Baseline: hidden}, target)
	if worse.Policy.Passed {
		t.Error("a failure that was unknown in the baseline must gate")
	}
}

func TestSuppressedBaselineFindingsAreNotKnown(t *testing.T) {
	target := testkit.Profile(t)
	entry := config.Suppression{RuleID: "KT-STOR-001", Resource: config.Selector{Kind: "PersistentVolumeClaim", Namespace: "demo", Name: "a"}, Reason: "volume is created by hand"}
	first := testkit.Assess(t, claim("a", "gp3"), assess.Options{Suppressions: []config.Suppression{entry}}, target)
	later := testkit.Assess(t, claim("a", "gp3"), assess.Options{Baseline: first}, target)
	if later.Policy.Passed || len(later.Baseline.NewFailures) != 1 {
		t.Errorf("a failure whose suppression ended does not gate: %+v", later.Baseline)
	}
}

func TestWorseUnknownsAreNew(t *testing.T) {
	target := testkit.Profile(t, forbidden)
	first := testkit.Assess(t, claim("a", "gp3"), assess.Options{UnknownPolicy: assess.UnknownFail}, target)
	if again := testkit.Assess(t, claim("a", "gp3"), assess.Options{UnknownPolicy: assess.UnknownFail, Baseline: first}, target); !again.Policy.Passed {
		t.Errorf("a known unknown gates: %v", again.Policy.Reasons)
	}
	for i := range first.Findings {
		first.Findings[i].Severity = contract.SeverityInformation
	}
	if worse := testkit.Assess(t, claim("a", "gp3"), assess.Options{UnknownPolicy: assess.UnknownFail, Baseline: first}, target); worse.Policy.Passed {
		t.Error("an unknown result that became more severe does not gate")
	}
}

func TestSeveralTargets(t *testing.T) {
	other := testkit.Profile(t, testkit.ID("other"), testkit.StorageClasses(contract.StorageClass{Name: "gp3", Provisioner: "x"}))
	r := testkit.Assess(t, claim("a", "gp3"), assess.Options{}, testkit.Profile(t), other)
	verdicts := map[string]string{}
	for _, f := range testkit.Findings(r, "KT-STOR-001") {
		verdicts[f.TargetProfile] = testkit.Verdict(f)
	}
	if want := map[string]string{"target": "fail/blocker", "other": "pass"}; !reflect.DeepEqual(verdicts, want) {
		t.Fatalf("got %v", verdicts)
	}
}

func TestInvalidOptions(t *testing.T) {
	p := testkit.Profile(t)
	b := testkit.Bundle(t, claim("a", "x"))
	for name, opts := range map[string]assess.Options{
		"no target":          {Bundle: b},
		"no bundle":          {Targets: []*profile.Loaded{p}},
		"same target twice":  {Bundle: b, Targets: []*profile.Loaded{p, p}},
		"bad threshold":      {Bundle: b, Targets: []*profile.Loaded{p}, FailOn: "critical"},
		"bad unknown policy": {Bundle: b, Targets: []*profile.Loaded{p}, UnknownPolicy: "ignore"},
		"foreign validation": {Bundle: b, Targets: []*profile.Loaded{p}, Validation: &contract.ValidationReport{ProfileID: "elsewhere"}},
	} {
		var invalid *assess.InputError
		if _, err := assess.Run(context.Background(), opts); !errors.As(err, &invalid) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestBrokenRulesAreInternalErrors(t *testing.T) {
	for name, evaluate := range map[string]func(*rules.Context) []rules.Result{
		"panic": func(*rules.Context) []rules.Result { panic("boom") },
		"unknown without a gap": func(c *rules.Context) []rules.Result {
			return []rules.Result{rules.Unknown(rules.Warning, c.Graph.Objects[0], "/x", "why")}
		},
		"same field twice": func(c *rules.Context) []rules.Result {
			r := rules.Pass(c.Graph.Objects[0], "/x", "fine")
			return []rules.Result{r, r}
		},
	} {
		opts := assess.Options{Bundle: testkit.Bundle(t, claim("a", "x")), Targets: []*profile.Loaded{testkit.Profile(t)}, Rules: []rules.Rule{{ID: "KT-TEST-001", Version: "1", Evaluate: evaluate}}}
		if _, err := assess.Run(context.Background(), opts); !assess.IsInternal(err) {
			t.Errorf("%s: got %v", name, err)
		}
	}
}

func TestReportMatchesItsSchema(t *testing.T) {
	r := testkit.Assess(t, claim("a", "gp3")+claim("b", "local-path"), assess.Options{
		IncludeGraph: true,
		MaxAge:       time.Hour,
		Source:       testkit.Profile(t, testkit.ID("source")),
		Suppressions: []config.Suppression{{RuleID: "KT-STOR-001", Resource: config.Selector{Kind: "PersistentVolumeClaim", Namespace: "demo", Name: "a"}, Reason: "x"}},
	}, testkit.Profile(t))
	if err := schema.Validate(contract.KindReport, r); err != nil {
		t.Fatal(err)
	}
}

func TestEveryCitedEvidenceIsIncluded(t *testing.T) {
	r := testkit.Assess(t, claim("a", "gp3")+claim("b", "local-path"), assess.Options{Source: testkit.Profile(t, testkit.ID("source"))}, testkit.Profile(t))
	known := map[string]bool{}
	for _, e := range r.Evidence {
		known[e.ID] = true
	}
	for _, f := range r.Findings {
		for _, id := range f.EvidenceIDs {
			if !known[id] {
				t.Errorf("%s cites %s, which is not in the report", f.RuleID, id)
			}
		}
	}
}

func TestStableOutput(t *testing.T) {
	forward := claim("a", "gp3") + claim("b", "io2")
	backward := claim("b", "io2") + claim("a", "gp3")
	x := testkit.Assess(t, forward, assess.Options{}, testkit.Profile(t))
	y := testkit.Assess(t, backward, assess.Options{Now: testkit.Now.Add(time.Minute)}, testkit.Profile(t))
	if x.Input.Digest != y.Input.Digest {
		t.Error("document order changes the input digest")
	}
	ids := func(r *contract.Report) string {
		var out []string
		for _, f := range r.Findings {
			out = append(out, f.ID)
		}
		return strings.Join(out, " ")
	}
	if ids(x) != ids(y) {
		t.Error("document order changes finding IDs or their order")
	}
}

func TestDifferentProblemAtTheSameFieldIsNew(t *testing.T) {
	target := testkit.Profile(t)
	first := testkit.Assess(t, claim("a", "gp3"), assess.Options{}, target)
	if r := testkit.Assess(t, claim("a", "io2"), assess.Options{Baseline: first}, target); r.Policy.Passed || len(r.Baseline.NewFailures) != 1 {
		t.Errorf("another missing class is treated as known: %+v", r.Baseline)
	}
	pod := func(extra string) string {
		return "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: main, image: x" + extra + "}]}\n"
	}
	port, privileged := ", ports: [{containerPort: 1, hostPort: 1}]", ", securityContext: {privileged: true}"
	run := func(manifests string, baseline *contract.Report) *contract.Report {
		return testkit.Assess(t, manifests, assess.Options{Baseline: baseline, UnknownPolicy: assess.UnknownFail}, target)
	}
	base := run(pod(port), nil)
	if r := run(pod(privileged), base); r.Policy.Passed {
		t.Error("another Pod Security violation is treated as known")
	}
	if r := run(pod(port), run(pod(port+privileged), nil)); !r.Policy.Passed {
		t.Errorf("fewer violations are treated as new: %v", r.Policy.Reasons)
	}
}
