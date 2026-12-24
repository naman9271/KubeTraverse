package compare_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func set(templates ...string) string {
	out := "apiVersion: apps/v1\nkind: StatefulSet\nmetadata: {name: db, namespace: demo}\nspec:\n  serviceName: db\n  selector: {matchLabels: {a: b}}\n  template: {metadata: {labels: {a: b}}, spec: {containers: [{name: a, image: i}]}}\n  volumeClaimTemplates:\n"
	for i := 0; i < len(templates); i += 2 {
		out += "  - {metadata: {name: " + templates[i] + "}, spec: {storageClassName: " + templates[i+1] + ", accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}}\n"
	}
	return out
}

func transitions(t *testing.T, before, after *contract.Report, rule string) map[string]int {
	t.Helper()
	r, err := compare.Reports(before, after)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, c := range r.FindingChanges {
		if c.RuleID == rule {
			out[c.Transition]++
		}
	}
	return out
}

func TestMovedListItemsAreTheSameFinding(t *testing.T) {
	target := testkit.Profile(t, testkit.StorageClasses(contract.StorageClass{Name: "local", Provisioner: "rancher.io/local-path"}))
	before := testkit.Assess(t, set("data", "gp2"), assess.Options{}, target)
	after := testkit.Assess(t, set("logs", "local", "data", "gp2"), assess.Options{}, target)
	if got := transitions(t, before, after, "KT-STOR-001"); len(got) != 1 || got[compare.Unchanged] != 1 {
		t.Errorf("an item that moved: %v", got)
	}
	based := testkit.Assess(t, set("logs", "local", "data", "gp2"), assess.Options{Baseline: before}, target)
	if !based.Policy.Passed || len(based.Baseline.NewFailures) != 0 {
		t.Errorf("the baseline does not know the moved item: %+v", based.Policy)
	}
	two := testkit.Assess(t, set("logs", "gp2", "data", "gp2"), assess.Options{Baseline: before}, target)
	if two.Policy.Passed || len(two.Baseline.NewFailures) == 0 || len(two.Baseline.NewFailures) != len(two.Baseline.KnownFailures) {
		t.Errorf("a second item with the same problem must count as new: %+v", two.Baseline)
	}
	fixed := testkit.Assess(t, set("data", "local"), assess.Options{}, target)
	if got := transitions(t, before, fixed, "KT-STOR-001"); len(got) != 1 || got[compare.Resolved] != 1 {
		t.Errorf("a corrected item: %v", got)
	}
}

func TestLostEvidenceIsNeverNoLongerApplicable(t *testing.T) {
	claim := "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: data, namespace: demo}\nspec: {storageClassName: gp3, accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}\n"
	broken := testkit.StorageClasses(contract.StorageClass{Name: "gp3", Provisioner: "ebs.csi.aws.com"})
	before := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t, broken))
	blind := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t, testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)))
	if got := transitions(t, before, blind, "KT-STOR-008"); len(got) != 1 || got[compare.EvidenceLost] != 1 {
		t.Errorf("a forbidden section: %v", got)
	}
	other := testkit.Assess(t, claim, assess.Options{}, testkit.Profile(t, testkit.StorageClasses()))
	if got := transitions(t, before, other, "KT-STOR-008"); got[compare.EvidenceLost] != 0 || got[compare.NoLongerApplies] != 1 {
		t.Errorf("a class that was removed: %v", got)
	}
}
