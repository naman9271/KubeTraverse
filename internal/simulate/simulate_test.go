package simulate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/simulate"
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
kind: Pod
metadata: {name: web, namespace: demo}
spec: {runtimeClassName: kata, containers: [{name: a, image: b}], volumes: [{name: d, persistentVolumeClaim: {claimName: data}}]}
`

func set(t *testing.T, changes string) *contract.ChangeSet {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(`{"schemaVersion": "0.1.0", "kind": "ChangeSet", "assumptions": ["A"], "changes": [`+changes+`]}`), &body); err != nil {
		t.Fatal(err)
	}
	c, err := simulate.Decode(body)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func options(t *testing.T, mods ...testkit.Mod) assess.Options {
	t.Helper()
	return assess.Options{Bundle: testkit.Bundle(t, app), Targets: []*profile.Loaded{testkit.Profile(t, append([]testkit.Mod{testkit.StorageClasses(contract.StorageClass{Name: "standard", Provisioner: "x"})}, mods...)...)}, Namespace: "demo", Now: testkit.Now}
}

func run(t *testing.T, opts assess.Options, changes string) *contract.SimulationReport {
	t.Helper()
	before, err := evidence.Digest(opts.Targets[0].Profile)
	if err != nil {
		t.Fatal(err)
	}
	input, err := opts.Bundle.Digest()
	if err != nil {
		t.Fatal(err)
	}
	r, err := simulate.Run(context.Background(), simulate.Options{Assess: opts, Changes: set(t, changes)})
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(contract.KindSimulation, r.Report); err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(contract.KindReport, r.After); err != nil {
		t.Fatal(err)
	}
	after, err := evidence.Digest(opts.Targets[0].Profile)
	if err != nil || after != before {
		t.Error("the simulation changed the profile")
	}
	if again, err := opts.Bundle.Digest(); err != nil || again != input {
		t.Error("the simulation changed the manifests")
	}
	return r.Report
}

func list(in []contract.SimulatedFinding) string {
	var out []string
	for _, f := range in {
		out = append(out, f.RuleID)
	}
	return strings.Join(out, " ")
}

const claim = `"resource": {"kind": "PersistentVolumeClaim", "namespace": "demo", "name": "data"}`

func TestChangesToManifests(t *testing.T) {
	cases := []struct{ name, change, resolved string }{
		{"a patch", `{"id": "a", ` + claim + `, "patch": [{"op": "replace", "path": "/spec/storageClassName", "value": "standard"}]}`, "KT-STOR-001"},
		{"a merge", `{"id": "a", ` + claim + `, "merge": {"spec": {"storageClassName": "standard"}}}`, "KT-STOR-001"},
		{"a merge that repeats a number", `{"id": "a", ` + claim + `, "merge": {"spec": {"storageClassName": "standard", "x": 3}}}`, "KT-STOR-001"},
		{"a new class", `{"id": "a", "create": {"apiVersion": "storage.k8s.io/v1", "kind": "StorageClass", "metadata": {"name": "gp2"}, "provisioner": "x"}}`, ""},
		{"a class on the target", `{"id": "a", "target": {"section": "storageClasses", "add": {"name": "gp2", "provisioner": "x"}}}`, "KT-STOR-001"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := run(t, options(t), c.change)
			if !strings.Contains(list(r.Resolved), c.resolved) || c.resolved != "" && r.After.FailBlocker != r.Before.FailBlocker-1 {
				t.Errorf("resolved %q, before %+v, after %+v", list(r.Resolved), r.Before, r.After)
			}
			if c.resolved != "" && len(r.Changes[0].Resolved) == 0 {
				t.Errorf("the change has no effect: %+v", r.Changes[0])
			}
			if !r.Simulated || len(r.Assumptions) != 1 {
				t.Errorf("got %+v", r)
			}
		})
	}
}

func TestRemovingAnObjectResolvesNothing(t *testing.T) {
	r := run(t, options(t), `{"id": "a", `+claim+`, "delete": true}`)
	if len(r.Resolved) != 0 || !strings.Contains(list(r.Unsettled), "KT-STOR-001") {
		t.Errorf("resolved %q, unsettled %q", list(r.Resolved), list(r.Unsettled))
	}
	if !strings.Contains(list(r.Unsettled), "KT-GRAPH-001") {
		t.Errorf("the missing claim was not found: %q", list(r.Unsettled))
	}
}

func TestEachChangeGetsItsOwnEffect(t *testing.T) {
	r := run(t, options(t, testkit.Cover(contract.SectionRuntimeClasses, contract.CoverageComplete)), `
		{"id": "storage", `+claim+`, "merge": {"spec": {"storageClassName": "standard"}}},
		{"id": "runtime", "target": {"section": "runtimeClasses", "add": {"name": "kata", "handler": "kata"}}},
		{"id": "note", `+claim+`, "merge": {"metadata": {"labels": {"a": "b"}}}}`)
	got := []int{len(r.Changes[0].Resolved), len(r.Changes[1].Resolved), len(r.Changes[2].Resolved)}
	if got[0] != 1 || got[1] != 1 || got[2] != 0 || len(r.Resolved) != 2 {
		t.Errorf("effects %v, resolved %q", got, list(r.Resolved))
	}
}

func TestDependentChanges(t *testing.T) {
	r := run(t, options(t), `
		{"id": "new", "create": {"apiVersion": "v1", "kind": "ConfigMap", "metadata": {"name": "x", "namespace": "demo"}}},
		{"id": "then", "resource": {"kind": "ConfigMap", "namespace": "demo", "name": "x"}, "merge": {"metadata": {"labels": {"a": "b"}}}}`)
	if !strings.Contains(strings.Join(r.Limitations, " "), "depends on an earlier change") {
		t.Errorf("got %v", r.Limitations)
	}
	var many []string
	for i := range simulate.MaxSeparate + 1 {
		many = append(many, fmt.Sprintf(`{"id": "c%d", %s, "merge": {"metadata": {"labels": {"a%d": "b"}}}}`, i, claim, i))
	}
	r = run(t, options(t), strings.Join(many, ","))
	if !strings.Contains(strings.Join(r.Limitations, " "), "up to 25 changes") {
		t.Errorf("got %v", r.Limitations)
	}
}

func TestTargetSections(t *testing.T) {
	cases := []struct{ section, change string }{
		{"csiDrivers", `"add": {"name": "ebs.csi.aws.com"}`},
		{"volumeSnapshotClasses", `"add": {"name": "a", "driver": "b"}`},
		{"ingressClasses", `"add": {"name": "a", "controller": "b"}`},
		{"gatewayClasses", `"add": {"name": "a", "controller": "b", "accepted": "True"}`},
		{"runtimeClasses", `"add": {"name": "a", "handler": "b"}`},
		{"priorityClasses", `"add": {"name": "a", "default": false}`},
		{"namespacePolicies", `"add": {"name": "demo", "present": true, "podSecurity": {"enforce": "restricted"}}`},
		{"controllers", `"add": {"name": "cert-manager", "ready": 1, "desired": 1}`},
		{"apiDiscovery", `"add": {"group": "example.com", "version": "v1", "resources": [{"name": "widgets", "kind": "Widget", "namespaced": true}]}`},
		{"apiDiscovery", `"add": {"group": "apps", "version": "v1", "resources": [{"name": "widgets", "kind": "Widget", "namespaced": true}]}`},
		{"apiDiscovery", `"remove": "batch"`},
		{"storageClasses", `"remove": "standard"`},
		{"nodePlatforms", `"add": {"os": "linux", "architecture": "arm64", "cpuMillis": 1000, "memoryMiB": 1000}`},
		{"nodePlatforms", `"set": {"platforms": [{"os": "linux", "architecture": "arm64"}]}`},
		{"serverVersion", `"set": {"gitVersion": "v1.38.0", "major": "1", "minor": "38"}`},
	}
	for _, c := range cases {
		t.Run(c.section+c.change[:6], func(t *testing.T) {
			r, err := simulate.Run(context.Background(), simulate.Options{Assess: options(t), Changes: set(t, `{"id": "a", "target": {"section": "`+c.section+`", `+c.change+`}}`)})
			if err != nil {
				t.Fatal(err)
			}
			if r.After.Targets[0].ProfileOrigin != contract.OriginDeclared {
				t.Error("a simulated target still counts as observed")
			}
		})
	}
}

func TestAddingToAnUnknownSectionLeavesTheRestUnknown(t *testing.T) {
	forbidden := testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)
	r := run(t, options(t, forbidden), `{"id": "a", "target": {"section": "storageClasses", "add": {"name": "other", "provisioner": "x"}}}`)
	if strings.Contains(list(r.Resolved), "KT-STOR-001") || !strings.Contains(list(r.Remaining), "KT-STOR-001") {
		t.Errorf("one assumed class made the list complete: %+v, resolved %q, remaining %+v", r.After, list(r.Resolved), r.Remaining)
	}
}

func TestInvalidChanges(t *testing.T) {
	for name, change := range map[string]string{
		"no such object":               `{"id": "a", "resource": {"kind": "Pod", "name": "none"}, "delete": true}`,
		"every object removed":         `{"id": "a", ` + claim + `, "delete": true}, {"id": "b", "resource": {"kind": "Pod", "namespace": "demo", "name": "web"}, "delete": true}`,
		"a bad patch":                  `{"id": "a", ` + claim + `, "patch": [{"op": "remove", "path": "/spec/none"}]}`,
		"another name":                 `{"id": "a", ` + claim + `, "merge": {"metadata": {"name": "x"}}}`,
		"an unknown section":           `{"id": "a", "target": {"section": "resourceQuotas", "add": {"name": "a"}}}`,
		"a misspelled field":           `{"id": "a", "target": {"section": "storageClasses", "add": {"name": "a", "provisoner": "b"}}}`,
		"a class with no name":         `{"id": "a", "target": {"section": "storageClasses", "add": {"provisioner": "b"}}}`,
		"set on a list":                `{"id": "a", "target": {"section": "storageClasses", "set": {"name": "b"}}}`,
		"nothing to remove":            `{"id": "a", "target": {"section": "storageClasses", "remove": "b"}}`,
		"no API to remove":             `{"id": "a", "target": {"section": "apiDiscovery", "remove": "b"}}`,
		"set on the API list":          `{"id": "a", "target": {"section": "apiDiscovery", "set": {"group": "b"}}}`,
		"an API without kinds":         `{"id": "a", "target": {"section": "apiDiscovery", "add": {"group": "b", "version": "v1"}}}`,
		"add to the version":           `{"id": "a", "target": {"section": "serverVersion", "add": {"name": "b"}}}`,
		"remove a node":                `{"id": "a", "target": {"section": "nodePlatforms", "remove": "b"}}`,
		"a node without system":        `{"id": "a", "target": {"section": "nodePlatforms", "add": {"os": "linux"}}}`,
		"an older release":             `{"id": "a", "target": {"section": "serverVersion", "set": {"major": "1", "minor": "30"}}}`,
		"a release without a number":   `{"id": "a", "target": {"section": "serverVersion", "set": {"major": "1", "minor": "x"}}}`,
		"no platforms":                 `{"id": "a", "target": {"section": "nodePlatforms", "set": {"platforms": []}}}`,
		"a new object that is not one": `{"id": "a", "create": {"kind": "Pod"}}`,
	} {
		if _, err := simulate.Run(context.Background(), simulate.Options{Assess: options(t), Changes: set(t, change)}); err == nil || assess.IsInternal(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, change := range map[string]string{
		"one ID twice":      `{"id": "a", ` + claim + `, "delete": true}, {"id": "a", ` + claim + `, "delete": true}`,
		"two actions":       `{"id": "a", ` + claim + `, "delete": true, "merge": {"a": "b"}}`,
		"no action":         `{"id": "a", ` + claim + `}`,
		"no resource":       `{"id": "a", "delete": true}`,
		"add and remove":    `{"id": "a", "target": {"section": "storageClasses", "add": {"name": "a"}, "remove": "b"}}`,
		"a section only":    `{"id": "a", "target": {"section": "storageClasses"}}`,
		"an unknown field":  `{"id": "a", "exec": "id"}`,
		"an unknown action": `{"id": "a", ` + claim + `, "patch": [{"op": "run", "path": "/a"}]}`,
	} {
		var body map[string]any
		if err := json.Unmarshal([]byte(`{"schemaVersion": "0.1.0", "kind": "ChangeSet", "changes": [`+change+`]}`), &body); err != nil {
			t.Fatal(err)
		}
		if _, err := simulate.Decode(body); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	opts := options(t)
	if _, err := simulate.Run(context.Background(), simulate.Options{Assess: opts}); err == nil {
		t.Error("no changes were accepted")
	}
	opts.Targets = append(opts.Targets, testkit.Profile(t, testkit.ID("b")))
	if _, err := simulate.Run(context.Background(), simulate.Options{Assess: opts, Changes: set(t, `{"id": "a", `+claim+`, "delete": true}`)}); err == nil {
		t.Error("two targets were accepted")
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := simulate.Run(cancelled, simulate.Options{Assess: options(t), Changes: set(t, `{"id": "a", `+claim+`, "delete": true}`)}); err == nil {
		t.Error("cancellation was ignored")
	}
}

func TestAmbiguousObject(t *testing.T) {
	opts := options(t)
	opts.Bundle = testkit.Bundle(t, "apiVersion: a.example.com/v1\nkind: Widget\nmetadata: {name: w, namespace: demo}\n---\napiVersion: b.example.com/v1\nkind: Widget\nmetadata: {name: w, namespace: demo}\n")
	change := `{"id": "a", "resource": {%s"kind": "Widget", "namespace": "demo", "name": "w"}, "merge": {"metadata": {"labels": {"a": "b"}}}}`
	if _, err := simulate.Run(context.Background(), simulate.Options{Assess: opts, Changes: set(t, fmt.Sprintf(change, ""))}); err == nil || !strings.Contains(err.Error(), "more than one") {
		t.Errorf("got %v", err)
	}
	if _, err := simulate.Run(context.Background(), simulate.Options{Assess: opts, Changes: set(t, fmt.Sprintf(change, `"group": "a.example.com", `))}); err != nil {
		t.Error(err)
	}
}

func FuzzChangeSet(f *testing.F) {
	f.Add([]byte(`{"schemaVersion": "0.1.0", "kind": "ChangeSet", "changes": [{"id": "a", ` + claim + `, "patch": [{"op": "move", "from": "/spec", "path": "/metadata/x"}]}]}`))
	f.Add([]byte(`{"schemaVersion": "0.1.0", "kind": "ChangeSet", "changes": [{"id": "a", "target": {"section": "nodePlatforms", "add": {"os": "linux", "architecture": "arm64"}}}]}`))
	bundle, target := testkit.Bundle(f, app), testkit.Profile(f)
	f.Fuzz(func(t *testing.T, raw []byte) {
		var body map[string]any
		if json.Unmarshal(raw, &body) != nil {
			t.Skip()
		}
		c, err := simulate.Decode(body)
		if err != nil || len(c.Changes) > 3 {
			t.Skip()
		}
		_, err = simulate.Run(context.Background(), simulate.Options{Assess: assess.Options{Bundle: bundle.Clone(), Targets: []*profile.Loaded{target}, Namespace: "demo", Now: testkit.Now}, Changes: c})
		if assess.IsInternal(err) {
			t.Fatalf("an accepted change set broke the assessment: %v\n%s", err, raw)
		}
	})
}

func TestUpgradeRemovesOldAPIs(t *testing.T) {
	old := func(p *contract.Profile) {
		p.Capabilities.ServerVersion.Value = contract.ServerVersion{Major: "1", Minor: "24+", GitVersion: "v1.24.3"}
		p.Capabilities.APIResources.Value.GroupVersions = append(p.Capabilities.APIResources.Value.GroupVersions, contract.APIGroupVersion{Group: "policy", Version: "v1beta1", Resources: []contract.APIResource{{Name: "poddisruptionbudgets", Kind: "PodDisruptionBudget", Namespaced: true}}})
	}
	opts := options(t, old)
	opts.Bundle = testkit.Bundle(t, "apiVersion: policy/v1beta1\nkind: PodDisruptionBudget\nmetadata: {name: a, namespace: demo}\n---\napiVersion: resource.k8s.io/v1\nkind: ResourceClaim\nmetadata: {name: b, namespace: demo}\n")
	r := run(t, opts, `{"id": "a", "target": {"section": "serverVersion", "set": {"major": "1", "minor": "36", "gitVersion": "v1.36.0"}}}`)
	if !strings.Contains(list(r.Introduced), "KT-API-001") {
		t.Errorf("a removed API is still served after the upgrade: introduced %q", list(r.Introduced))
	}
	for _, f := range r.Remaining {
		if f.Resource.Kind == "ResourceClaim" && f.RuleID == "KT-API-001" && f.Outcome == contract.OutcomeFail {
			t.Error("an API that the newer release can add is reported as absent")
		}
	}
}

func TestSettingAnUncollectedSectionMakesItKnown(t *testing.T) {
	opts := options(t, testkit.Cover(contract.SectionNodePlatforms, contract.CoverageNotCollected))
	opts.Bundle = testkit.Bundle(t, "apiVersion: v1\nkind: Pod\nmetadata: {name: web, namespace: demo}\nspec: {nodeSelector: {kubernetes.io/arch: arm64}, containers: [{name: a, image: b}]}\n")
	r := run(t, opts, `{"id": "a", "target": {"section": "nodePlatforms", "set": {"platforms": [{"os": "linux", "architecture": "arm64"}]}}}`)
	if !strings.Contains(list(r.Resolved), "KT-COMP-002") {
		t.Errorf("resolved %q, remaining %q", list(r.Resolved), list(r.Remaining))
	}
}

func TestAddedAPIReplacesAFailedDiscovery(t *testing.T) {
	opts := options(t, testkit.FailGroup("example.com/v1"))
	opts.Bundle = testkit.Bundle(t, "apiVersion: example.com/v1\nkind: Widget\nmetadata: {name: w, namespace: demo}\n")
	r := run(t, opts, `{"id": "a", "target": {"section": "apiDiscovery", "add": {"group": "example.com", "version": "v1", "resources": [{"name": "widgets", "kind": "Widget", "namespaced": true}]}}}`)
	if !strings.Contains(list(r.Resolved), "KT-API-002") {
		t.Errorf("resolved %q, remaining %q", list(r.Resolved), list(r.Remaining))
	}
}

func TestCancelledSimulationStops(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := simulate.Run(ctx, simulate.Options{Assess: options(t), Changes: set(t, `{"id": "a", "target": {"section": "storageClasses", "remove": "standard"}}`)}); err == nil {
		t.Error("a cancelled simulation finished")
	}
}
