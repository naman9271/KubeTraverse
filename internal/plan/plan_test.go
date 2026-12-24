package plan_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/plan"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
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
kind: ServiceAccount
metadata: {name: web, namespace: demo, annotations: {eks.amazonaws.com/role-arn: x}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: web, namespace: demo}
spec:
  selector: {matchLabels: {app: web}}
  template:
    metadata: {labels: {app: web}}
    spec:
      serviceAccountName: web
      containers: [{name: a, image: b}]
      volumes: [{name: d, persistentVolumeClaim: {claimName: data}}, {name: s, ephemeral: {volumeClaimTemplate: {spec: {accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}}}}]
---
apiVersion: v1
kind: Service
metadata: {name: web, namespace: demo, annotations: {service.beta.kubernetes.io/aws-load-balancer-type: nlb}}
spec: {type: LoadBalancer, selector: {app: web}}
`

func build(t *testing.T, manifests string, mods ...testkit.Mod) *contract.MigrationPlan {
	t.Helper()
	r := testkit.Assess(t, manifests, assess.Options{}, testkit.Profile(t, mods...))
	p := plan.Build(r, graph.Build(testkit.Bundle(t, manifests)), "eks", testkit.Now)
	if err := schema.Validate(contract.KindPlan, p); err != nil {
		t.Fatal(err)
	}
	return p
}

func task(t *testing.T, p *contract.MigrationPlan, title string) contract.PlanTask {
	t.Helper()
	for _, x := range p.Tasks {
		if strings.Contains(x.Title, title) {
			return x
		}
	}
	t.Fatalf("no task %q in %+v", title, p.Tasks)
	return contract.PlanTask{}
}

func TestOrder(t *testing.T) {
	p := build(t, app, testkit.StorageClasses())
	wave := map[string]int{}
	for _, x := range p.Tasks {
		wave[x.ID] = x.Wave
	}
	for _, x := range p.Tasks {
		for _, d := range x.DependsOn {
			if wave[d] == 0 || wave[d] >= x.Wave {
				t.Errorf("%s in wave %d depends on %s in wave %d", x.ID, x.Wave, d, wave[d])
			}
		}
		if !slices.Contains(p.Waves[x.Wave-1], x.ID) {
			t.Errorf("%s is not in its wave", x.ID)
		}
	}
	class, data := task(t, p, "Decide on StorageClass/gp2"), task(t, p, "Copy the data of PersistentVolumeClaim/demo/data")
	if class.Phase != plan.Platform || !class.Blocking || !slices.Contains(data.DependsOn, class.ID) {
		t.Errorf("the data can be copied before the class exists: %+v, %+v", class, data)
	}
	start := task(t, p, "Start the application")
	if !slices.Contains(start.DependsOn, data.ID) {
		t.Errorf("the application starts before its data is there: %+v", start)
	}
	last := p.Tasks[len(p.Tasks)-1]
	if last.Phase != plan.Cutover || !slices.Contains(last.Resources, "Service/demo/web") {
		t.Errorf("the last task is %+v", last)
	}
	for _, x := range p.Tasks {
		if strings.Contains(x.Title, "Copy the data of Deployment") {
			t.Errorf("an ephemeral volume has no data to copy: %+v", x)
		}
	}
	if p.Status != assess.VerdictBlocked || p.Source != "eks" || len(p.ProviderDependencies) != 2 {
		t.Errorf("got %+v", p)
	}
}

func TestUnknownResultsBecomeInvestigations(t *testing.T) {
	p := build(t, app, testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden))
	x := task(t, p, "Find out: StorageClass/gp2")
	if x.Phase != plan.Evidence || x.Type != "investigate" || x.Certainty != "unknown" || !x.Manual {
		t.Errorf("got %+v", x)
	}
	open := 0
	for _, x := range p.Tasks {
		if strings.HasPrefix(x.Title, "Find out:") {
			open++
		}
	}
	r := testkit.Assess(t, app, assess.Options{}, testkit.Profile(t, testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)))
	want := 0
	for _, c := range r.RootCauses {
		if c.Outcome == contract.OutcomeUnknown {
			want++
		}
	}
	if open != want || want == 0 {
		t.Errorf("%d of %d open questions are in the plan", open, want)
	}
}

func TestPortableApplication(t *testing.T) {
	p := build(t, "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a, namespace: demo}\n")
	if p.Status != assess.VerdictNone || len(p.ProviderDependencies) != 0 {
		t.Errorf("got %+v", p)
	}
	for _, x := range p.Tasks {
		if x.Phase != plan.Validation && x.Phase != plan.Cutover {
			t.Errorf("an unnecessary task: %+v", x)
		}
	}
}

func TestLargePlansKeepTheirOrder(t *testing.T) {
	var b strings.Builder
	for i := range 130 {
		fmt.Fprintf(&b, "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: d%d, namespace: demo}\nspec: {storageClassName: c%d, accessModes: [ReadWriteOnce], resources: {requests: {storage: 1Gi}}}\n---\n", i, i)
	}
	p := build(t, b.String(), testkit.StorageClasses())
	if len(p.Tasks) < 260 || p.Tasks[0].ID != "T001" {
		t.Errorf("%d tasks, the first is %s", len(p.Tasks), p.Tasks[0].ID)
	}
	if !slices.IsSortedFunc(p.Tasks, func(a, b contract.PlanTask) int { return strings.Compare(a.ID, b.ID) }) {
		t.Error("the IDs do not follow the order")
	}
}

func TestEveryBuiltInRuleHasAPlace(t *testing.T) {
	for _, r := range catalog.All() {
		if !plan.Knows(r.ID) {
			t.Errorf("%s has no phase", r.ID)
		}
	}
}
