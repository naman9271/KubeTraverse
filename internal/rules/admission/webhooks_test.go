package admission_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func TestAdvisoryLevels(t *testing.T) {
	warn, audit := labels(map[string]string{"warn": "restricted"}), labels(map[string]string{"audit": "restricted"})
	namespace := "---\napiVersion: v1\nkind: Namespace\nmetadata: {name: demo, labels: {pod-security.kubernetes.io/warn: restricted}}\n"
	testkit.Run(t, "KT-ADM-005", []testkit.Case{
		{Name: "no advisory level", Manifests: plainPod, Want: "none"},
		{Name: "warn", Manifests: plainPod, Profile: []testkit.Mod{warn}, Want: "fail/warning", Contains: "returns a warning"},
		{Name: "audit", Manifests: plainPod, Profile: []testkit.Mod{audit}, Want: "fail/information", Contains: "audit log"},
		{Name: "warn comes before audit", Manifests: plainPod, Profile: []testkit.Mod{labels(map[string]string{"warn": "restricted", "audit": "restricted"})}, Want: "fail/warning"},
		{Name: "fits both", Manifests: hardenedPod, Profile: []testkit.Mod{labels(map[string]string{"warn": "restricted", "audit": "baseline"})}, Want: "pass", Contains: "audit=baseline"},
		{Name: "invalid level", Manifests: plainPod, Profile: []testkit.Mod{labels(map[string]string{"warn": "strict"})}, Want: "unknown/information"},
		{Name: "version unknown", Manifests: sysctl, Profile: []testkit.Mod{warn, testkit.Cover(contract.SectionServerVersion, contract.CoverageForbidden)}, Want: "unknown/information", Contains: "some versions"},
		{Name: "level in the bundle", Manifests: plainPod + namespace, Want: "fail/warning", Contains: "supplied Namespace manifest"},
	})
}

const configMap = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c, namespace: demo, labels: {team: a}}\n"

func controls(items ...contract.AdmissionControl) testkit.Mod {
	return func(p *contract.Profile) {
		for i := range items {
			items[i].Name, items[i].Configuration = "check.example.com", "gate"
			if items[i].Type == "" {
				items[i].Type = contract.AdmissionValidating
			}
			if items[i].FailurePolicy == "" {
				items[i].FailurePolicy = "Fail"
			}
			if items[i].Rules == nil {
				items[i].Rules = on("", "configmaps")
			}
		}
		p.Capabilities.AdmissionPolicies.Value = items
	}
}

func on(group, resource string) []contract.AdmissionRule {
	return []contract.AdmissionRule{{Operations: []string{"CREATE"}, Groups: []string{group}, Resources: []string{resource}, Scope: "*"}}
}

func match(key, operator string, values ...string) []contract.LabelMatch {
	return []contract.LabelMatch{{Key: key, Operator: operator, Values: values}}
}

func TestWebhooks(t *testing.T) {
	dead := contract.AdmissionControl{Backend: contract.BackendUnavailable, Service: "tools/gate"}
	accepted := assess.Options{Validation: report(t, configMap, func(*contract.ValidationResult) {})}
	with := func(edit func(*contract.AdmissionControl)) []testkit.Mod {
		c := dead
		edit(&c)
		return []testkit.Mod{controls(c)}
	}
	testkit.Run(t, "KT-ADM-006", []testkit.Case{
		{Name: "admission configuration itself", Manifests: "apiVersion: admissionregistration.k8s.io/v1\nkind: ValidatingWebhookConfiguration\nmetadata: {name: gate}\nwebhooks: []\n", Want: "none"},
		{Name: "no control", Manifests: configMap, Want: "pass"},
		{Name: "dead backend", Manifests: configMap, Profile: []testkit.Mod{controls(dead)}, Want: "fail/blocker", Contains: "ValidatingWebhookConfiguration/gate"},
		{Name: "dead mutating backend", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.Type = contract.AdmissionMutating }), Want: "fail/blocker", Contains: "MutatingWebhookConfiguration/gate"},
		{Name: "dead backend that is ignored", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.FailurePolicy = "Ignore" }), Want: "unknown/warning"},
		{Name: "running backend", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.Backend = contract.BackendReady }), Want: "unknown/warning", Contains: "cannot be computed offline"},
		{Name: "backend not observed", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.Backend = contract.BackendUnknown }), Want: "unknown/warning"},
		{Name: "accepted in a dry run", Manifests: configMap, Profile: []testkit.Mod{controls(dead)}, Options: accepted, Want: "pass", Contains: "dry run"},
		{Name: "other resource", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.Rules = on("", "secrets") }), Want: "pass"},
		{Name: "every resource", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.Rules = on("*", "*") }), Want: "fail/blocker"},
		{Name: "every resource and subresource", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.Rules = on("*", "*/*") }), Want: "fail/blocker"},
		{Name: "updates only", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) {
			c.Rules = on("", "configmaps")
			c.Rules[0].Operations = []string{"UPDATE"}
		}), Want: "pass"},
		{Name: "cluster scope only", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.Rules = on("", "configmaps"); c.Rules[0].Scope = "Cluster" }), Want: "pass"},
		{Name: "object label matches", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.ObjectSelector = match("team", "In", "a") }), Want: "fail/blocker"},
		{Name: "object label differs", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.ObjectSelector = match("team", "NotIn", "a") }), Want: "pass"},
		{Name: "object label missing", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.ObjectSelector = match("tier", "Exists") }), Want: "pass"},
		{Name: "namespace excluded by name", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) {
			c.NamespaceSelector = match("kubernetes.io/metadata.name", "NotIn", "demo")
		}), Want: "pass"},
		{Name: "namespace label not collected", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.NamespaceSelector = match("gate", "DoesNotExist") }), Want: "unknown/warning"},
		{Name: "conditions", Manifests: configMap, Profile: with(func(c *contract.AdmissionControl) { c.Conditional = true }), Want: "unknown/warning"},
		{Name: "policy that denies", Manifests: configMap, Profile: []testkit.Mod{controls(contract.AdmissionControl{Type: contract.AdmissionPolicy, Backend: contract.BackendBuiltin, Actions: []string{"Deny"}})}, Want: "unknown/warning", Contains: "ValidatingAdmissionPolicy/check.example.com"},
		{Name: "policy that only audits", Manifests: configMap, Profile: []testkit.Mod{controls(contract.AdmissionControl{Type: contract.AdmissionPolicy, Backend: contract.BackendBuiltin, Actions: []string{"Audit"}})}, Want: "pass"},
		{Name: "forbidden", Manifests: configMap, Profile: []testkit.Mod{testkit.Cover(contract.SectionAdmissionPolicies, contract.CoverageForbidden)}, Want: "unknown/warning"},
		{Name: "not collected", Manifests: configMap, Profile: []testkit.Mod{testkit.Cover(contract.SectionAdmissionPolicies, contract.CoverageNotCollected)}, Want: "unknown/information"},
	})
}

func TestWebhooksSeeGeneratedPods(t *testing.T) {
	target := testkit.Profile(t, controls(contract.AdmissionControl{Backend: contract.BackendUnavailable, Rules: on("", "pods")}))
	r := testkit.Assess(t, privilegedTemplate, assess.Options{}, target)
	got := map[string]string{}
	for _, f := range testkit.Findings(r, "KT-ADM-006") {
		got[f.Field] = testkit.Verdict(f)
	}
	if len(got) != 2 || got["/"] != "pass" || got["/spec/template"] != "fail/blocker" {
		t.Errorf("unexpected results: %v", got)
	}
}

func TestWebhookBackendInTheBundle(t *testing.T) {
	service := "---\napiVersion: v1\nkind: Service\nmetadata: {name: gate, namespace: tools}\nspec: {ports: [{port: 443}]}\n"
	target := testkit.Profile(t, controls(contract.AdmissionControl{Backend: contract.BackendUnavailable, Service: "tools/gate"}))
	for _, f := range testkit.Findings(testkit.Assess(t, configMap+service, assess.Options{}, target), "KT-ADM-006") {
		if f.Resource.Kind == "ConfigMap" && testkit.Verdict(f) != "unknown/warning" {
			t.Errorf("a backend that the manifests install must not count as dead: %s", testkit.Verdict(f))
		}
	}
}

func TestWebhookRulesFollowTheAPIServer(t *testing.T) {
	deployment := "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d, labels: {a: b}}\nspec: {template: {metadata: {labels: {a: b}}, spec: {containers: [{name: c, image: x}]}}}\n"
	verdict := func(field string, rule contract.AdmissionRule, selector []contract.LabelMatch, mods ...testkit.Mod) string {
		rule.Operations, rule.Scope = []string{"CREATE"}, "*"
		control := contract.AdmissionControl{Backend: contract.BackendUnavailable, Rules: []contract.AdmissionRule{rule}, ObjectSelector: selector}
		r := testkit.Assess(t, deployment, assess.Options{}, testkit.Profile(t, append(mods, controls(control))...))
		for _, f := range testkit.Findings(r, "KT-ADM-006") {
			if f.Field == field {
				return testkit.Verdict(f)
			}
		}
		return "none"
	}
	rule := func(group, version, resource string) contract.AdmissionRule {
		return contract.AdmissionRule{Groups: []string{group}, Versions: []string{version}, Resources: []string{resource}}
	}
	const pods = "/spec/template"
	for _, c := range []struct {
		name, field, want string
		rule              contract.AdmissionRule
		selector          []contract.LabelMatch
	}{
		{"Pods with every subresource", pods, "fail/blocker", rule("", "v1", "pods/*"), nil},
		{"one subresource", pods, "pass", rule("", "v1", "pods/exec"), nil},
		{"subresource of everything", pods, "pass", rule("", "v1", "*/scale"), nil},
		{"a version that is not served", "/", "pass", rule("apps", "v1beta1", "deployments"), nil},
		{"the version of the object", "/", "fail/blocker", rule("apps", "v1", "deployments"), nil},
		{"every version", "/", "fail/blocker", rule("apps", "*", "deployments"), nil},
		{"a label of the template", pods, "fail/blocker", rule("", "v1", "pods"), match("a", "Exists")},
		{"a label that the controller adds", pods, "unknown/warning", rule("", "v1", "pods"), match("pod-template-hash", "Exists")},
		{"the same label on the workload", "/", "pass", rule("apps", "v1", "deployments"), match("pod-template-hash", "Exists")},
	} {
		if got := verdict(c.field, c.rule, c.selector); got != c.want {
			t.Errorf("%s: want %s, got %s", c.name, c.want, got)
		}
	}
	if got := verdict("/", rule("apps", "v1beta2", "deployments"), nil, testkit.Serve("apps", "v1beta2", true, "Deployment")); got != "unknown/warning" {
		t.Errorf("another served version: %s", got)
	}
}

func TestDefaultLevelOfANewNamespace(t *testing.T) {
	gone := func(p *contract.Profile) {
		p.Capabilities.NamespacePolicies.Value = []contract.NamespacePolicy{{Name: "demo", Present: false}}
	}
	testkit.Run(t, "KT-ADM-001", []testkit.Case{
		{Name: "declared default", Manifests: privilegedPod, Profile: []testkit.Mod{gone, defaultLevel("restricted"), exempt("none", true)}, Want: "fail/blocker", Contains: "cluster-wide default"},
		{Name: "a plain supplied Namespace", Manifests: privilegedPod + "---\napiVersion: v1\nkind: Namespace\nmetadata: {name: demo}\n", Profile: []testkit.Mod{gone, defaultLevel("restricted"), exempt("none", true)}, Want: "fail/blocker"},
		{Name: "fits the declared default", Manifests: hardenedPod, Profile: []testkit.Mod{gone, defaultLevel("restricted")}, Want: "pass"},
	})
}
