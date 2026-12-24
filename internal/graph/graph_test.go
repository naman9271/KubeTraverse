package graph_test

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func build(t *testing.T, manifests string) *graph.Graph {
	t.Helper()
	b := testkit.Bundle(t, manifests)
	if err := b.Normalize("demo"); err != nil {
		t.Fatal(err)
	}
	return graph.Build(b)
}

func edges(g *graph.Graph) []string {
	var out []string
	for _, e := range g.Dependencies() {
		out = append(out, e.From+" "+e.Relation+" "+e.To+" "+e.Resolution)
	}
	sort.Strings(out)
	return out
}

const application = `
apiVersion: apps/v1
kind: Deployment
metadata: {name: web}
spec:
  selector: {matchLabels: {app: web}}
  template:
    metadata: {labels: {app: web, tier: front}}
    spec:
      serviceAccountName: web
      runtimeClassName: gvisor
      imagePullSecrets: [{name: registry}]
      volumes:
        - {name: a, persistentVolumeClaim: {claimName: data}}
        - {name: b, configMap: {name: settings}}
        - {name: c, projected: {sources: [{secret: {name: projected}}]}}
      containers:
        - name: web
          image: web
          env: [{name: A, valueFrom: {secretKeyRef: {name: key, key: k, optional: true}}}]
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: data}
spec: {storageClassName: fast, accessModes: [ReadWriteOnce]}
---
apiVersion: v1
kind: Service
metadata: {name: web}
spec: {selector: {app: web}, ports: [{port: 80}]}
---
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata: {name: web}
spec: {ingressClassName: nginx, defaultBackend: {service: {name: web, port: {number: 80}}}}
---
apiVersion: autoscaling/v2
kind: HorizontalPodAutoscaler
metadata: {name: web}
spec: {scaleTargetRef: {apiVersion: apps/v1, kind: Deployment, name: web}}
`

func TestRelations(t *testing.T) {
	got := edges(build(t, application))
	want := []string{
		"Deployment/demo/web mounts-claim PersistentVolumeClaim/demo/data bundle",
		"Deployment/demo/web pulls-with-secret Secret/demo/registry external",
		"Deployment/demo/web reads-config-map ConfigMap/demo/settings external",
		"Deployment/demo/web reads-secret Secret/demo/key external",
		"Deployment/demo/web reads-secret Secret/demo/projected external",
		"Deployment/demo/web requests-runtime-class RuntimeClass/gvisor capability",
		"Deployment/demo/web uses-service-account ServiceAccount/demo/web external",
		"HorizontalPodAutoscaler/demo/web scales-workload Deployment/demo/web bundle",
		"Ingress/demo/web requests-ingress-class IngressClass/nginx capability",
		"Ingress/demo/web routes-to-service Service/demo/web bundle",
		"PersistentVolumeClaim/demo/data requests-storage-class StorageClass/fast capability",
		"Service/demo/web selects-workload Deployment/demo/web bundle",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

func TestOptionalReference(t *testing.T) {
	for _, e := range build(t, application).Dependencies() {
		if want := strings.HasSuffix(e.To, "/key"); e.Optional != want {
			t.Errorf("%s: optional is %v", e.To, e.Optional)
		}
	}
}

func joinedPaths(g *graph.Graph, key contract.ResourceKey, tail ...string) string {
	var got []string
	for _, p := range g.Paths(g.Find(key), tail...) {
		got = append(got, strings.Join(p, " > "))
	}
	return strings.Join(got, "\n")
}

func TestPathsStartAtTheEntryPoint(t *testing.T) {
	g := build(t, application)
	claim := joinedPaths(g, contract.ResourceKey{Kind: "PersistentVolumeClaim", Namespace: "demo", Name: "data"}, "StorageClass/fast")
	if want := "HorizontalPodAutoscaler/demo/web > Deployment/demo/web > PersistentVolumeClaim/demo/data > StorageClass/fast"; claim != want {
		t.Errorf("want %s, got %s", want, claim)
	}
	service := joinedPaths(g, contract.ResourceKey{Kind: "Service", Namespace: "demo", Name: "web"})
	if want := "Ingress/demo/web > Service/demo/web"; service != want {
		t.Errorf("want %s, got %s", want, service)
	}
}

func TestSelectorMatchesAreNotDependencies(t *testing.T) {
	got := joinedPaths(build(t, application), contract.ResourceKey{Group: "apps", Kind: "Deployment", Namespace: "demo", Name: "web"})
	if strings.Contains(got, "Service") {
		t.Fatalf("a heuristic selector match appears as a dependency: %s", got)
	}
}

func TestSelectorNeedsEveryLabelAndTheSameNamespace(t *testing.T) {
	service := func(namespace, selector string) string {
		return application + "---\napiVersion: v1\nkind: Service\nmetadata: {name: other, namespace: " + namespace + "}\nspec: {selector: " + selector + "}\n"
	}
	for name, c := range map[string]struct {
		text string
		want bool
	}{
		"match":           {service("demo", "{app: web, tier: front}"), true},
		"one label":       {service("demo", "{app: web, tier: back}"), false},
		"other namespace": {service("prod", "{app: web}"), false},
		"empty selector":  {service("demo", "{}"), false},
	} {
		found := strings.Contains(strings.Join(edges(build(t, c.text)), "\n"), "/other selects-workload")
		if found != c.want {
			t.Errorf("%s: selected is %v", name, found)
		}
	}
}

func TestCyclesAreBounded(t *testing.T) {
	cycle := "apiVersion: apps/v1\nkind: ReplicaSet\nmetadata: {name: a, ownerReferences: [{apiVersion: apps/v1, kind: ReplicaSet, name: b, uid: x}]}\n---\napiVersion: apps/v1\nkind: ReplicaSet\nmetadata: {name: b, ownerReferences: [{apiVersion: apps/v1, kind: ReplicaSet, name: a, uid: y}]}\n"
	g := build(t, cycle)
	first := fmt.Sprint(g.Paths(g.Objects[0]), edges(g))
	for range 20 {
		again := build(t, cycle)
		if got := fmt.Sprint(again.Paths(again.Objects[0]), edges(again)); got != first {
			t.Fatalf("output changed between runs:\n%s\n%s", first, got)
		}
	}
}

func TestWideGraphsHaveBoundedPaths(t *testing.T) {
	var b strings.Builder
	for i := range 400 {
		fmt.Fprintf(&b, "---\napiVersion: v1\nkind: Pod\nmetadata: {name: p%d}\nspec: {containers: [{name: a, image: b}], volumes: [{name: v, persistentVolumeClaim: {claimName: shared}}]}\n", i)
	}
	b.WriteString("---\napiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: shared}\nspec: {storageClassName: x}\n")
	g := build(t, b.String())
	paths := g.Paths(g.Find(contract.ResourceKey{Kind: "PersistentVolumeClaim", Namespace: "demo", Name: "shared"}))
	if len(paths) == 0 || len(paths) > 400 {
		t.Fatalf("got %d paths", len(paths))
	}
}

func TestSelectorMatchesAreBounded(t *testing.T) {
	var text strings.Builder
	for i := range 150 {
		fmt.Fprintf(&text, "apiVersion: v1\nkind: Pod\nmetadata: {name: p%d, labels: {app: x}}\nspec: {containers: [{name: a, image: a}]}\n---\napiVersion: v1\nkind: Service\nmetadata: {name: s%d}\nspec: {selector: {app: x}}\n---\n", i, i)
	}
	g := build(t, text.String())
	if !g.SelectorsTruncated || len(g.Edges) != graph.MaxSelectorEdges {
		t.Errorf("%d edges, truncated %t", len(g.Edges), g.SelectorsTruncated)
	}
}
