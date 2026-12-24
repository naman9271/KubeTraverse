package packs_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/packs"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const head = `{"schemaVersion": "0.1.0", "kind": "RulePack", "name": "org", "version": "1.0.0", "rules": [`

func rule(rest string) string {
	return `{"id": "ORG-A-001", "version": "1", "title": "A title", "category": "org", "problem": "A problem", "severity": "blocker", "message": "It is wrong.", "remediation": "Change it.", ` + rest + `}`
}

func file(t *testing.T, dir, name, content string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func load(t *testing.T, body string) (*packs.Set, error) {
	t.Helper()
	return packs.Load(context.Background(), file(t, t.TempDir(), "pack.json", head+body+"]}"))
}

func verdict(t *testing.T, body, manifests string, mods ...testkit.Mod) string {
	t.Helper()
	set, err := load(t, body)
	if err != nil {
		t.Fatal(err)
	}
	r := testkit.Assess(t, manifests, assess.Options{Rules: set.All(), Packs: set.Origin()}, testkit.Profile(t, mods...))
	var out []string
	for _, f := range testkit.Findings(r, "ORG-A-001") {
		out = append(out, testkit.Verdict(f)+" "+f.Field)
		if f.Outcome != contract.OutcomePass && f.Remediation != "Change it." {
			t.Errorf("remediation %q", f.Remediation)
		}
	}
	return strings.Join(out, ", ")
}

const pod = `
apiVersion: apps/v1
kind: Deployment
metadata: {name: web, namespace: demo, labels: {tier: front}, annotations: {a.example.com/x: "1"}}
spec:
  replicas: 3
  selector: {matchLabels: {a: b}}
  template:
    metadata: {labels: {a: b}}
    spec:
      hostNetwork: true
      runtimeClassName: kata
      containers:
        - {name: one, image: registry.example.com/one, command: [sh]}
        - {name: two, image: docker.io/two, env: [{name: A, value: secret}]}
`

func TestAssertions(t *testing.T) {
	object := `"match": {"kinds": ["Deployment"]}, `
	container := `"match": {"kinds": ["Deployment"], "scope": "container"}, `
	template := `"match": {"kinds": ["Deployment"], "scope": "podTemplate"}, `
	assert := func(path, operator, values string) string {
		if values != "" {
			values = `, "values": [` + values + `]`
		}
		return `"assert": [{"path": "` + path + `", "operator": "` + operator + `"` + values + `}]`
	}
	cases := []struct{ name, rule, want string }{
		{"a label exists", object + assert("/metadata/labels/tier", "Exists", ""), "pass /metadata/labels/tier"},
		{"a label is missing", object + assert("/metadata/labels/team", "Exists", ""), "fail/blocker /metadata/labels/team"},
		{"a field must not exist", object + assert("/spec/replicas", "NotExists", ""), "fail/blocker /spec/replicas"},
		{"an absent field", object + assert("/spec/paused", "NotExists", ""), "pass /spec/paused"},
		{"an escaped key", object + assert("/metadata/annotations/a.example.com~1x", "Exists", ""), "pass /metadata/annotations/a.example.com~1x"},
		{"an annotation value, which is discarded", object + assert("/metadata/annotations/a.example.com~1x", "In", `"1"`), "unknown/warning /metadata/annotations/a.example.com~1x"},
		{"a number", object + assert("/spec/replicas", "In", `"3", "4"`), "pass /spec/replicas"},
		{"another number", object + assert("/spec/replicas", "NotIn", `"3"`), "fail/blocker /spec/replicas"},
		{"a pattern covers the whole value", object + assert("/metadata/name", "Matches", `"we"`), "fail/blocker /metadata/name"},
		{"a pattern", object + assert("/metadata/name", "Matches", `"we."`), "pass /metadata/name"},
		{"a negative pattern", object + assert("/metadata/name", "NotMatches", `"we."`), "fail/blocker /metadata/name"},
		{"a missing value never matches", object + assert("/metadata/x", "In", `"a"`), "fail/blocker /metadata/x"},
		{"a missing value is never forbidden", object + assert("/metadata/x", "NotIn", `"a"`), "pass /metadata/x"},
		{"every value must match", object + assert("/spec/template/spec/containers/*/image", "HasPrefix", `"registry.example.com/"`), "fail/blocker /spec/template/spec/containers/*/image"},
		{"one item", object + assert("/spec/template/spec/containers/0/image", "HasPrefix", `"registry.example.com/"`), "pass /spec/template/spec/containers/0/image"},
		{"each container", container + assert("/image", "HasPrefix", `"registry.example.com/"`), "pass /spec/template/spec/containers/0/image, fail/blocker /spec/template/spec/containers/1/image"},
		{"no container uses it", container + assert("/image", "NotHasPrefix", `"quay.io/"`), "pass /spec/template/spec/containers/0/image, pass /spec/template/spec/containers/1/image"},
		{"a truth value", template + assert("/spec/hostNetwork", "NotIn", `"true"`), "fail/blocker /spec/template/spec/hostNetwork"},
		{"every key", template + assert("/metadata/labels/*", "In", `"b"`), "pass /spec/template/metadata/labels/*"},
		{"a discarded command", container + assert("/command/0", "In", `"sh"`), "unknown/warning /spec/template/spec/containers/0/command/0, fail/blocker /spec/template/spec/containers/1/command/0"},
		{"the status is never known", object + assert("/status/replicas", "Exists", ""), "unknown/warning /status/replicas"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := verdict(t, rule(c.rule), pod); got != c.want {
				t.Errorf("want %s, got %s", c.want, got)
			}
		})
	}
}

func TestDiscardedValuesAreUnknown(t *testing.T) {
	custom := "apiVersion: example.com/v1\nkind: Widget\nmetadata: {name: w, namespace: demo}\nspec: {size: 1}\n"
	class := "apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: s}\nprovisioner: x\nparameters: {type: io2}\n"
	cases := []struct{ name, kind, path, operator, manifests, want string }{
		{"a custom kind", "Widget", "/spec/size", "In", custom, "unknown/warning /spec/size"},
		{"a custom kind that must not have a field", "Widget", "/spec/size", "NotExists", custom, "unknown/warning /spec/size"},
		{"the metadata of a custom kind", "Widget", "/metadata/name", "In", custom, "fail/blocker /metadata/name"},
		{"class parameters", "StorageClass", "/parameters/type", "In", class, "unknown/warning /parameters/type"},
		{"class parameters that are forbidden", "StorageClass", "/parameters/type", "NotIn", class, "unknown/warning /parameters/type"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			values := `, "values": ["1"]`
			if strings.HasSuffix(c.operator, "Exists") {
				values = ""
			}
			body := rule(`"match": {"kinds": ["` + c.kind + `"]}, "assert": [{"path": "` + c.path + `", "operator": "` + c.operator + `"` + values + `}]`)
			if got := verdict(t, body, c.manifests); got != c.want {
				t.Errorf("want %s, got %s", c.want, got)
			}
		})
	}
}

func TestMatchAndWhen(t *testing.T) {
	assert := `"assert": [{"path": "/metadata/name", "operator": "Exists"}]`
	cases := []struct{ name, rule, want string }{
		{"another kind", `"match": {"kinds": ["Service"]}, ` + assert, ""},
		{"another group", `"match": {"group": "batch", "kinds": ["Deployment"]}, ` + assert, ""},
		{"the group", `"match": {"group": "apps", "kinds": ["Deployment"]}, ` + assert, "pass /metadata/name"},
		{"a condition that holds", `"match": {"kinds": ["Deployment"]}, "when": [{"path": "/spec/template/spec/containers/*/image", "operator": "HasPrefix", "values": ["docker.io/"]}], ` + assert, "pass /metadata/name"},
		{"a condition that does not hold", `"match": {"kinds": ["Deployment"]}, "when": [{"path": "/metadata/labels/tier", "operator": "In", "values": ["back"]}], ` + assert, ""},
		{"a condition on a discarded value", `"match": {"kinds": ["Deployment"]}, "when": [{"path": "/status/x", "operator": "Exists"}], ` + assert, "unknown/warning /metadata/name"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := verdict(t, rule(c.rule), pod); got != c.want {
				t.Errorf("want %q, got %q", c.want, got)
			}
		})
	}
	if got := verdict(t, rule(`"match": {"kinds": ["ConfigMap"], "scope": "container"}, "assert": [{"path": "/image", "operator": "Exists"}]`), "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a, namespace: demo}\n"); got != "" {
		t.Errorf("a kind without containers: %s", got)
	}
}

func TestRequiredCapabilities(t *testing.T) {
	named := func(capability, name string) string {
		return rule(`"match": {"kinds": ["Deployment"]}, "requires": {"capability": "` + capability + `", "name": "` + name + `"}`)
	}
	cases := []struct {
		name, rule, want string
		mods             []testkit.Mod
	}{
		{"a class", named("storageClass", "fast"), "pass /", []testkit.Mod{testkit.StorageClasses(contract.StorageClass{Name: "fast", Provisioner: "x"})}},
		{"no class", named("storageClass", "fast"), "fail/blocker /", []testkit.Mod{testkit.StorageClasses()}},
		{"no permission", named("storageClass", "fast"), "unknown/warning /", []testkit.Mod{testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)}},
		{"an ingress class", named("ingressClass", "nginx"), "pass /", []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "nginx", Controller: "k8s.io/ingress-nginx"})}},
		{"no ingress class", named("ingressClass", "nginx"), "fail/blocker /", []testkit.Mod{testkit.IngressClasses()}},
		{"an API", named("apiGroup", "apps"), "pass /", nil},
		{"no API", named("apiGroup", "example.com"), "fail/blocker /", nil},
		{"a controller that was not looked for", named("controller", "cert-manager"), "unknown/warning /", nil},
		{"a gateway class that was not collected", named("gatewayClass", "a"), "unknown/warning /", []testkit.Mod{testkit.Cover(contract.SectionGatewayClasses, contract.CoverageForbidden)}},
		{"a priority class that was not collected", named("priorityClass", "a"), "unknown/warning /", []testkit.Mod{testkit.Cover(contract.SectionPriorityClasses, contract.CoverageForbidden)}},
		{"a driver that was not collected", named("csiDriver", "a"), "unknown/warning /", []testkit.Mod{testkit.Cover(contract.SectionCSIDrivers, contract.CoverageForbidden)}},
		{"a snapshot class that was not collected", named("volumeSnapshotClass", "a"), "unknown/warning /", []testkit.Mod{testkit.Cover(contract.SectionVolumeSnapshotClasses, contract.CoverageForbidden)}},
		{"nodes that were not collected", named("nodeArchitecture", "arm64"), "unknown/warning /", []testkit.Mod{testkit.Cover(contract.SectionNodePlatforms, contract.CoverageNotCollected)}},
		{"a name from the manifest", rule(`"match": {"kinds": ["Deployment"], "scope": "podTemplate"}, "requires": {"capability": "runtimeClass", "path": "/spec/runtimeClassName"}`), "fail/blocker /spec/template/spec/runtimeClassName", []testkit.Mod{testkit.Cover(contract.SectionRuntimeClasses, contract.CoverageComplete)}},
		{"a name that is not stated", rule(`"match": {"kinds": ["Deployment"], "scope": "podTemplate"}, "requires": {"capability": "runtimeClass", "path": "/spec/other"}`), "", nil},
		{"a name that was discarded", rule(`"match": {"kinds": ["Deployment"]}, "requires": {"capability": "runtimeClass", "path": "/status/name"}`), "unknown/warning /status/name", nil},
		{"a condition on a discarded value", rule(`"match": {"kinds": ["Deployment"]}, "when": [{"path": "/status/x", "operator": "Exists"}], "requires": {"capability": "apiGroup", "name": "apps"}`), "unknown/warning /", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := verdict(t, c.rule, pod, c.mods...); got != c.want {
				t.Errorf("want %q, got %q", c.want, got)
			}
		})
	}
	own := pod + "---\napiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: fast}\nprovisioner: x\n"
	if got := verdict(t, named("storageClass", "fast"), own, testkit.StorageClasses()); got != "unknown/information /" {
		t.Errorf("a class that the input creates is not observed: %s", got)
	}
}

func TestInvalidPacksAreRejected(t *testing.T) {
	good := `"match": {"kinds": ["Pod"]}, "assert": [{"path": "/spec/x", "operator": "Exists"}]`
	cases := map[string]string{
		"a built-in ID":              strings.Replace(rule(good), "ORG-A-001", "KT-STOR-001", 1),
		"the same ID twice":          rule(good) + "," + rule(good),
		"no condition":               rule(`"match": {"kinds": ["Pod"]}`),
		"two kinds of condition":     rule(good + `, "requires": {"capability": "apiGroup", "name": "a"}`),
		"name and path":              rule(`"match": {"kinds": ["Pod"]}, "requires": {"capability": "apiGroup", "name": "a", "path": "/b"}`),
		"neither name nor path":      rule(`"match": {"kinds": ["Pod"]}, "requires": {"capability": "apiGroup"}`),
		"an unknown capability":      rule(`"match": {"kinds": ["Pod"]}, "requires": {"capability": "shell", "name": "a"}`),
		"an unknown operator":        rule(`"match": {"kinds": ["Pod"]}, "assert": [{"path": "/a", "operator": "Exec", "values": ["id"]}]`),
		"an operator without values": rule(`"match": {"kinds": ["Pod"]}, "assert": [{"path": "/a", "operator": "In"}]`),
		"values for Exists":          rule(`"match": {"kinds": ["Pod"]}, "assert": [{"path": "/a", "operator": "Exists", "values": ["a"]}]`),
		"a bad pattern":              rule(`"match": {"kinds": ["Pod"]}, "assert": [{"path": "/a", "operator": "Matches", "values": ["("]}]`),
		"a bad pattern in a when":    rule(`"when": [{"path": "/a", "operator": "Matches", "values": ["("]}], ` + good),
		"a long pattern":             rule(`"match": {"kinds": ["Pod"]}, "assert": [{"path": "/a", "operator": "Matches", "values": ["` + strings.Repeat("a", packs.MaxPattern+1) + `"]}]`),
		"an unknown field":           rule(good + `, "exec": "id"`),
	}
	for name, body := range cases {
		if _, err := load(t, body); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	newer := strings.Replace(head, `"rules"`, `"minRuleset": "99.0.0", "rules"`, 1)
	if _, err := packs.Load(context.Background(), file(t, t.TempDir(), "p.json", newer+rule(good)+"]}")); err == nil || !strings.Contains(err.Error(), "99.0.0") {
		t.Errorf("a pack for a later ruleset: %v", err)
	}
	same := strings.Replace(head, `"rules"`, `"minRuleset": "0.1.0", "rules"`, 1)
	if _, err := packs.Load(context.Background(), file(t, t.TempDir(), "p.json", same+rule(good)+"]}")); err != nil {
		t.Error(err)
	}
}

func TestDirectories(t *testing.T) {
	ctx := context.Background()
	good := `"match": {"kinds": ["Pod"]}, "assert": [{"path": "/spec/x", "operator": "Exists"}]`
	dir := t.TempDir()
	if _, err := packs.Load(ctx, dir); err == nil {
		t.Error("an empty directory was accepted")
	}
	file(t, dir, "a.json", head+rule(good)+"]}")
	file(t, dir, "notes.txt", "x")
	file(t, dir, ".hidden.json", "x")
	set, err := packs.Load(ctx, dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(set.Rules) != 1 || len(set.Packs) != 1 || set.Packs[0].Digest == "" {
		t.Errorf("got %+v", set)
	}
	second := strings.Replace(head, `"org"`, `"two"`, 1)
	path := file(t, dir, "b.json", second+rule(good)+"]}")
	if _, err := packs.Load(ctx, dir); err == nil || !strings.Contains(err.Error(), "already defined") {
		t.Errorf("one ID in two packs: %v", err)
	}
	file(t, dir, "b.json", head+strings.Replace(rule(good), "A-001", "B-001", 1)+"]}")
	if _, err := packs.Load(ctx, dir); err == nil || !strings.Contains(err.Error(), "use the name") {
		t.Errorf("one name for two packs: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/etc/passwd", path); err != nil {
		t.Skip("no symbolic links")
	}
	if _, err := packs.Load(ctx, dir); err == nil {
		t.Error("a link in the directory was followed")
	}
	if _, err := packs.Load(ctx, path); err == nil {
		t.Error("a link was followed")
	}
	if _, err := packs.Load(ctx, dir+"/none"); err == nil {
		t.Error("a missing path was accepted")
	}
	many := t.TempDir()
	for i := range packs.MaxFiles + 1 {
		file(t, many, "p"+strings.Repeat("x", i)+".json", "{}")
	}
	if _, err := packs.Load(ctx, many); err == nil || !strings.Contains(err.Error(), "more than") {
		t.Errorf("too many files: %v", err)
	}
}

func TestEmptySet(t *testing.T) {
	var set *packs.Set
	if set.Origin() != nil || len(set.All()) == 0 {
		t.Error("an empty set must have the built-in rules only")
	}
}

func FuzzPack(f *testing.F) {
	f.Add([]byte(head + rule(`"match": {"kinds": ["Pod"], "scope": "container"}, "assert": [{"path": "/image/*/~1", "operator": "Matches", "values": ["a*"]}]`) + "]}"))
	f.Add([]byte(head + rule(`"match": {"kinds": ["Pod"]}, "requires": {"capability": "controller", "path": "/spec/*"}`) + "]}"))
	bundle := testkit.Bundle(f, "apiVersion: v1\nkind: Pod\nmetadata: {name: a, namespace: demo}\nspec: {containers: [{name: a, image: b, command: [a]}]}\n")
	target := testkit.Profile(f)
	f.Fuzz(func(t *testing.T, raw []byte) {
		var body map[string]any
		if json.Unmarshal(raw, &body) != nil {
			t.Skip()
		}
		p, _, err := packs.Decode(body)
		if err != nil {
			t.Skip()
		}
		compiled, err := packs.Compile(p)
		if err != nil {
			t.Skip()
		}
		_, err = assess.Run(context.Background(), assess.Options{Bundle: bundle.Clone(), Targets: []*profile.Loaded{target}, Rules: append([]rules.Rule{}, compiled...), Now: testkit.Now})
		if assess.IsInternal(err) {
			t.Fatalf("an accepted pack broke the assessment: %v\n%s", err, raw)
		}
	})
}

func TestLongAndMaskedNamesAreNotPrinted(t *testing.T) {
	body := rule(`"match": {"kinds": ["Deployment"]}, "requires": {"capability": "storageClass", "path": "/metadata/labels/tier"}`)
	long := strings.Repeat("x", 300)
	if got := verdict(t, body, strings.Replace(pod, "tier: front", "tier: "+long, 1)); !strings.HasPrefix(got, "unknown/warning") || strings.Contains(got, long) {
		t.Errorf("a long value: %s", got)
	}
}

func TestCancelledRulesStop(t *testing.T) {
	set, err := load(t, rule(`"match": {"kinds": ["Deployment"]}, "assert": [{"path": "/spec/replicas", "operator": "Exists"}]`))
	if err != nil {
		t.Fatal(err)
	}
	g := graph.Build(testkit.Bundle(t, pod))
	stopped := &rules.Context{Graph: g, Stopped: func() bool { return true }}
	for _, r := range set.All() {
		if r.ID == "ORG-A-001" && len(r.Evaluate(stopped)) != 0 {
			t.Error("a rule went on after the deadline")
		}
	}
}
