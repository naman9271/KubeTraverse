package impact_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/impact"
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
metadata: {name: settings, namespace: demo}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: db, namespace: demo}
spec:
  selector: {matchLabels: {app: db}}
  template:
    metadata: {labels: {app: db}}
    spec:
      containers: [{name: a, image: ghcr.io/a/db:1, envFrom: [{configMapRef: {name: settings, optional: true}}]}]
      volumes: [{name: d, persistentVolumeClaim: {claimName: data}}]
---
apiVersion: v1
kind: Service
metadata: {name: db, namespace: demo}
spec: {selector: {app: db}}
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata: {name: db, namespace: demo}
spec: {ingressClassName: nginx, defaultBackend: {service: {name: db, port: {number: 80}}}}
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata: {name: tls, namespace: demo}
`

func build(t testing.TB, manifests string, mods ...testkit.Mod) *impact.Graph {
	t.Helper()
	b := testkit.Bundle(t, manifests)
	var target *facts.Target
	if mods != nil {
		target = facts.New(testkit.Profile(t, mods...).Profile, testkit.Now, 0)
	}
	digest, err := b.Digest()
	if err != nil {
		t.Fatal(err)
	}
	return impact.Build(graph.Build(b), target, digest)
}

func query(t *testing.T, g *impact.Graph, q string) contract.DependencyImpact {
	t.Helper()
	r, err := g.Impact(q)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(contract.KindImpact, r); err != nil {
		t.Fatal(err)
	}
	return r.Dependencies[0]
}

func reached(d contract.DependencyImpact) map[string]string {
	out := map[string]string{}
	for _, a := range d.Affected {
		how := a.Certainty
		if a.Direct {
			how += " direct"
		}
		out[a.Resource] = how
	}
	return out
}

func TestImpactFollowsTheChain(t *testing.T) {
	g := build(t, app)
	d := query(t, g, "storageclass/gp2")
	got := reached(d)
	if got["PersistentVolumeClaim/demo/data"] != "confirmed direct" || got["Deployment/demo/db"] != "confirmed" || d.Workloads != 1 || d.Supplied {
		t.Errorf("got %v, %+v", got, d)
	}
	for _, a := range d.Affected {
		if a.Resource == "Deployment/demo/db" && strings.Join(a.Path, " ") != "Deployment/demo/db PersistentVolumeClaim/demo/data StorageClass/gp2" {
			t.Errorf("path %v", a.Path)
		}
	}
	if got := reached(query(t, g, "cm/settings")); got["Deployment/demo/db"] != "potential direct" {
		t.Errorf("an optional reference is not confirmed: %v", got)
	}
	if got := reached(query(t, g, "controller/cert-manager")); got["Certificate/demo/tls"] != "potential" {
		t.Errorf("the controller of a custom kind: %v", got)
	}
	if got := reached(query(t, g, "crd/cert-manager.io")); got["Certificate/demo/tls"] != "confirmed direct" {
		t.Errorf("the API of a custom kind: %v", got)
	}
	if d := query(t, g, "deployment/demo/db"); len(d.DependsOn) == 0 || !d.Supplied {
		t.Errorf("a supplied object: %+v", d)
	}
}

func TestTargetAddsWhatIsBehindAClass(t *testing.T) {
	g := build(t, app, testkit.StorageClasses(contract.StorageClass{Name: "gp2", Provisioner: "ebs.csi.aws.com"}), testkit.IngressClasses(contract.IngressClass{Name: "nginx", Controller: "k8s.io/ingress-nginx"}))
	if got := reached(query(t, g, "csidriver/ebs.csi.aws.com")); got["Deployment/demo/db"] != "potential" || got["StorageClass/gp2"] != "potential direct" {
		t.Errorf("got %v", got)
	}
	if _, err := build(t, app).Impact("csidriver/ebs.csi.aws.com"); err == nil {
		t.Error("a driver appeared without a target")
	}
}

func TestQueriesThatCannotBeAnswered(t *testing.T) {
	g := build(t, app)
	for _, q := range []string{"", "gp2", "/gp2", "storageclass/", "storageclass/none", "storageclass/\x1b[31m"} {
		if _, err := g.Impact(q); err == nil || strings.Contains(err.Error(), "\x1b") {
			t.Errorf("%q: %v", q, err)
		}
	}
	two := app + "---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: settings, namespace: other}\n"
	r, err := build(t, two).Impact("configmap/settings")
	if err != nil || len(r.Dependencies) != 2 || len(r.Limitations) != 3 {
		t.Errorf("an ambiguous name: %+v, %v", r, err)
	}
	if r, err := build(t, two).Impact("configmap/other/settings"); err != nil || len(r.Dependencies) != 1 {
		t.Errorf("a full name: %+v, %v", r, err)
	}
}

func TestRankingAndExport(t *testing.T) {
	g := build(t, app)
	r := g.Ranking()
	if err := schema.Validate(contract.KindImpact, r); err != nil {
		t.Fatal(err)
	}
	if r.TotalWorkloads != 1 || len(r.Dependencies) == 0 || r.Dependencies[0].Workloads != 1 {
		t.Errorf("got %+v", r)
	}
	for _, d := range r.Dependencies {
		if d.Supplied || len(d.Affected) > 0 {
			t.Errorf("the ranking has details or supplied objects: %+v", d)
		}
	}
	e := g.Export()
	if err := schema.Validate(contract.KindGraph, e); err != nil {
		t.Fatal(err)
	}
	dot := string(impact.DOT(e))
	if !strings.HasPrefix(dot, "digraph") || !strings.Contains(dot, `"Deployment/demo/db" -> "PersistentVolumeClaim/demo/data"`) || !strings.Contains(dot, "style=dotted") {
		t.Errorf("got %s", dot)
	}
}

func TestDOTQuotesNames(t *testing.T) {
	d := &contract.DependencyGraph{Nodes: []contract.GraphNode{{ID: "a\"]; b [label=\"\\\n"}}}
	if got := string(impact.DOT(d)); !strings.Contains(got, `"a\"]; b [label=\"\\ "`) {
		t.Errorf("got %s", got)
	}
}

func TestLoopsAreReportedAndDoNotHang(t *testing.T) {
	ring := `
apiVersion: v1
kind: Service
metadata: {name: db, namespace: demo}
spec: {clusterIP: None, selector: {app: db}}
---
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: db, namespace: demo}
spec:
  serviceName: db
  selector: {matchLabels: {app: db}}
  template: {metadata: {labels: {app: db}}, spec: {containers: [{name: a, image: ghcr.io/a/b}]}}
`
	g := build(t, ring)
	if c := g.Export().Cycles; len(c) != 1 || strings.Join(c[0], " ") != "Service/demo/db StatefulSet/demo/db" {
		t.Errorf("loops %v", c)
	}
	if d := query(t, g, "imageregistry/ghcr.io"); d.Workloads != 1 || len(d.Affected) != 2 {
		t.Errorf("got %+v", d)
	}
	if c := build(t, app).Export().Cycles; len(c) != 0 {
		t.Errorf("loops %v", c)
	}
}

func TestLargeInputsStayFast(t *testing.T) {
	var b strings.Builder
	b.WriteString("apiVersion: v1\nkind: ConfigMap\nmetadata: {name: shared, namespace: demo}\n")
	const n = 3000
	for i := range n {
		fmt.Fprintf(&b, "---\napiVersion: v1\nkind: Pod\nmetadata: {name: p%d, namespace: demo}\nspec: {containers: [{name: a, image: x, envFrom: [{configMapRef: {name: shared}}]}]}\n", i)
	}
	start := time.Now()
	g := build(t, b.String())
	d := query(t, g, "configmap/shared")
	if d.Workloads != n || d.Omitted != n-impact.MaxAffected || len(d.Affected) != impact.MaxAffected {
		t.Errorf("workloads %d, omitted %d", d.Workloads, d.Omitted)
	}
	g.Ranking()
	if took := time.Since(start); took > 20*time.Second {
		t.Errorf("it took %s", took)
	}
}
