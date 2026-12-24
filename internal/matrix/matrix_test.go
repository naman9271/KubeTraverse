package matrix_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/matrix"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const app = `
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: data, namespace: demo}
spec: {storageClassName: gp2, accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: a, namespace: demo}
`

func TestTargetsAreJudgedSeparately(t *testing.T) {
	gp2 := testkit.StorageClasses(contract.StorageClass{Name: "gp2", Provisioner: "x"})
	r := testkit.Assess(t, app, assess.Options{},
		testkit.Profile(t, testkit.ID("has"), gp2),
		testkit.Profile(t, testkit.ID("lacks"), testkit.StorageClasses()),
		testkit.Profile(t, testkit.ID("silent"), testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)),
	)
	m := matrix.Build(r, map[string]string{"has": "first"}, []matrix.Missing{{Name: "gone", Reason: "no answer\x1b[31m"}})
	if err := schema.Validate(contract.KindMatrix, m); err != nil {
		t.Fatal(err)
	}
	if len(m.Targets) != 4 {
		t.Fatalf("got %d targets", len(m.Targets))
	}
	want := []struct {
		name, verdict       string
		blocked, open, rest int
		passed              bool
	}{
		{"first", assess.VerdictUndetermined, 0, 1, 1, true},
		{"lacks", assess.VerdictBlocked, 1, 0, 1, false},
		{"silent", assess.VerdictUndetermined, 0, 1, 1, true},
		{"gone", assess.VerdictNotAssessed, 0, 0, 0, false},
	}
	for i, w := range want {
		g := m.Targets[i]
		if g.Name != w.name || g.Verdict != w.verdict || g.BlockedResources != w.blocked || g.UndeterminedObjects != w.open || g.WithoutFindings != w.rest || g.PolicyPassed != w.passed {
			t.Errorf("want %+v, got %+v", w, g)
		}
	}
	if len(m.Targets[2].MissingSections) == 0 || m.Targets[3].Status != matrix.Unavailable {
		t.Errorf("got %+v", m.Targets[2:])
	}
	cells := map[string]contract.Outcome{}
	for _, row := range m.Requirements {
		if row.Requirement == "StorageClass/gp2" {
			for _, c := range row.Cells {
				cells[c.ProfileID] = c.Outcome
				if c.Outcome == contract.OutcomeFail && (c.Remediation == "" || c.Message == "") {
					t.Errorf("a failure without an explanation: %+v", c)
				}
			}
		}
	}
	if cells["has"] != contract.OutcomePass || cells["lacks"] != contract.OutcomeFail || cells["silent"] != contract.OutcomeUnknown {
		t.Errorf("got %v", cells)
	}
	if m.Requirements[0].Requirement != "StorageClass/gp2" {
		t.Errorf("the blocker is not first: %s", m.Requirements[0].Requirement)
	}
}

func TestARequirementThatOnlyOneTargetHas(t *testing.T) {
	level := func(p *contract.Profile) {
		p.Capabilities.NamespacePolicies.Value = []contract.NamespacePolicy{{Name: "demo", Present: true, PodSecurity: map[string]string{"enforce": "restricted"}}}
	}
	pod := "apiVersion: v1\nkind: Pod\nmetadata: {name: a, namespace: demo}\nspec: {hostNetwork: true, containers: [{name: a, image: b}]}\n"
	r := testkit.Assess(t, pod, assess.Options{}, testkit.Profile(t, testkit.ID("open")), testkit.Profile(t, testkit.ID("strict"), level))
	m := matrix.Build(r, nil, nil)
	if m.Targets[0].Name != "open" {
		t.Errorf("a target without a name: %+v", m.Targets[0])
	}
	for _, row := range m.Requirements {
		if len(row.Cells) != 2 {
			t.Errorf("a row without every target: %+v", row)
		}
	}
}
