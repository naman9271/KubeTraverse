package admission_test

import (
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const plainPod = "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: main, image: x}]}\n"

const privilegedPod = "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {hostNetwork: true, containers: [{name: main, image: x}]}\n"

const hardenedPod = `
apiVersion: v1
kind: Pod
metadata: {name: p}
spec:
  securityContext: {runAsNonRoot: true, seccompProfile: {type: RuntimeDefault}}
  containers:
    - {name: main, image: x, securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}}
`

func labels(values map[string]string) testkit.Mod {
	return func(p *contract.Profile) { p.Capabilities.NamespacePolicies.Value[0].PodSecurity = values }
}

func TestPodSecurityRule(t *testing.T) {
	restricted := labels(map[string]string{"enforce": "restricted"})
	testkit.Run(t, "KT-ADM-001", []testkit.Case{
		{Name: "not applicable", Manifests: "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n", Want: "none"},
		{Name: "fits baseline", Manifests: plainPod, Want: "pass"},
		{Name: "violates baseline", Manifests: privilegedPod, Want: "unknown/blocker", Contains: "hostNetwork"},
		{Name: "violates restricted", Manifests: plainPod, Profile: []testkit.Mod{restricted}, Want: "unknown/blocker", Contains: "runAsNonRoot"},
		{Name: "fits restricted", Manifests: hardenedPod, Profile: []testkit.Mod{restricted}, Want: "pass"},
		{Name: "no label", Manifests: plainPod, Profile: []testkit.Mod{labels(nil)}, Want: "unknown/information"},
		{Name: "no label and beyond baseline", Manifests: privilegedPod, Profile: []testkit.Mod{labels(nil)}, Want: "unknown/warning"},
		{Name: "hardened needs no evidence", Manifests: hardenedPod, Profile: []testkit.Mod{testkit.Cover(contract.SectionNamespacePolicies, contract.CoverageForbidden)}, Want: "pass"},
		{Name: "forbidden", Manifests: plainPod, Profile: []testkit.Mod{testkit.Cover(contract.SectionNamespacePolicies, contract.CoverageForbidden)}, Want: "unknown/information"},
		{Name: "volume without a source", Manifests: hardenedPod + "  volumes: [{name: a, emptyDir: }, {name: b}, {name: c, hostPath: }]\n", Profile: []testkit.Mod{restricted}, Want: "pass"},
		{Name: "volume with a host path", Manifests: hardenedPod + "  volumes: [{name: a, hostPath: {path: /x}}]\n", Profile: []testkit.Mod{restricted}, Want: "unknown/blocker", Contains: "volume"},
		{Name: "hidden pin could reject", Manifests: sysctl, Profile: []testkit.Mod{labels(nil)}, Want: "unknown/information", Contains: "older version"},
		{Name: "pin on the target survives", Manifests: sysctl + restrictedNamespace, Profile: []testkit.Mod{labels(map[string]string{"enforce": "baseline", "enforce-version": "v1.30"})}, Want: "unknown/blocker", Contains: "sysctls"},
		{Name: "level in the bundle for a hidden namespace", Manifests: sysctl + restrictedNamespace, Profile: []testkit.Mod{testkit.Cover(contract.SectionNamespacePolicies, contract.CoverageForbidden)}, Want: "unknown/warning", Contains: "some versions"},
		{Name: "server version unknown", Manifests: sysctl, Profile: []testkit.Mod{restricted, testkit.Cover(contract.SectionServerVersion, contract.CoverageForbidden)}, Want: "unknown/warning", Contains: "some versions"},
		{Name: "server version known", Manifests: sysctl, Profile: []testkit.Mod{restricted}, Want: "pass"},
		{Name: "pinned above the server", Manifests: probeHost, Profile: []testkit.Mod{labels(map[string]string{"enforce": "baseline", "enforce-version": "v1.36"}), serverMinor("33")}, Want: "pass"},
		{Name: "pinned at the server", Manifests: probeHost, Profile: []testkit.Mod{labels(map[string]string{"enforce": "baseline", "enforce-version": "v1.36"})}, Want: "unknown/blocker", Contains: "host field"},
		{Name: "invalid level", Manifests: plainPod, Profile: []testkit.Mod{labels(map[string]string{"enforce": "strict"})}, Want: "unknown/warning", Contains: "unrecognised"},
		{Name: "violation without further exemptions", Manifests: privilegedPod, Profile: []testkit.Mod{exempt("none", true)}, Want: "fail/blocker", Contains: "hostNetwork"},
		{Name: "violation in a template", Manifests: privilegedTemplate, Profile: []testkit.Mod{exempt("none", true)}, Want: "fail/blocker", Contains: "hostNetwork"},
		{Name: "exempt namespace", Manifests: privilegedPod, Profile: []testkit.Mod{exempt("namespace/demo", true)}, Want: "pass", Contains: "exempt"},
		{Name: "exempt runtime class", Manifests: strings.Replace(privilegedPod, "hostNetwork: true", "hostNetwork: true, runtimeClassName: gvisor", 1), Profile: []testkit.Mod{exempt("runtimeClass/gvisor", true)}, Want: "pass", Contains: "exempt"},
		{Name: "another namespace is exempt", Manifests: privilegedPod, Profile: []testkit.Mod{exempt("namespace/other", true)}, Want: "unknown/blocker"},
		{Name: "another namespace is exempt and nothing else", Manifests: privilegedPod, Profile: []testkit.Mod{exempt("namespace/other", true), exempt("none", true)}, Want: "fail/blocker"},
		{Name: "exempt users could create a bare Pod", Manifests: privilegedPod, Profile: []testkit.Mod{exempt("user/ci", true), exempt("none", true)}, Want: "unknown/blocker"},
		{Name: "controllers create the Pods of a template", Manifests: privilegedTemplate, Profile: []testkit.Mod{exempt("user/ci", true), exempt("none", true)}, Want: "fail/blocker"},
		{Name: "declared default level", Manifests: privilegedPod, Profile: []testkit.Mod{labels(nil), defaultLevel("baseline"), exempt("none", true)}, Want: "fail/blocker"},
		{Name: "declared open default", Manifests: privilegedPod, Profile: []testkit.Mod{labels(nil), defaultLevel("privileged")}, Want: "pass"},
		{Name: "conflicting defaults", Manifests: privilegedPod, Profile: []testkit.Mod{labels(nil), defaultLevel("privileged"), defaultLevel("baseline")}, Want: "unknown/warning"},
		{Name: "level from the bundle wins", Manifests: privilegedPod + "---\napiVersion: v1\nkind: Namespace\nmetadata: {name: demo, labels: {pod-security.kubernetes.io/enforce: privileged}}\n", Want: "pass", Contains: "supplied Namespace manifest"},
	})
}

const privilegedTemplate = "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: d}\nspec: {template: {spec: {hostNetwork: true, containers: [{name: main, image: x}]}}}\n"

func exempt(subject string, available bool) testkit.Mod {
	return testkit.Declare(contract.Declaration{ID: "decl-" + strings.ReplaceAll(subject, "/", "-"), Capability: contract.DeclarePodSecurityExemption, Subject: subject, Available: available})
}

func defaultLevel(level string) testkit.Mod {
	return testkit.Declare(contract.Declaration{ID: "decl-default-" + level, Capability: contract.DeclarePodSecurityDefault, Subject: level, Available: true})
}

const sysctl = `
apiVersion: v1
kind: Pod
metadata: {name: p}
spec:
  securityContext: {runAsNonRoot: true, seccompProfile: {type: RuntimeDefault}, sysctls: [{name: net.ipv4.tcp_rmem, value: "1"}]}
  containers:
    - {name: main, image: x, securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}}
`

const restrictedNamespace = "---\napiVersion: v1\nkind: Namespace\nmetadata: {name: demo, labels: {pod-security.kubernetes.io/enforce: restricted}}\n"

const probeHost = "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: main, image: x, livenessProbe: {tcpSocket: {host: 10.0.0.1, port: 1}}}]}\n"

func serverMinor(minor string) testkit.Mod {
	return func(p *contract.Profile) {
		p.Capabilities.ServerVersion.Value = contract.ServerVersion{Major: "1", Minor: minor, GitVersion: "v1." + minor + ".0"}
	}
}

const service = "apiVersion: v1\nkind: Service\nmetadata: {name: web, namespace: demo}\nspec: {ports: [{port: 80}]}\n"

func report(t *testing.T, manifests string, edit func(*contract.ValidationResult)) *contract.ValidationReport {
	t.Helper()
	b := testkit.Bundle(t, manifests)
	digest, err := b.Objects[0].Digest()
	if err != nil {
		t.Fatal(err)
	}
	result := contract.ValidationResult{Resource: b.Objects[0].Key, ObjectDigest: digest, Outcome: contract.DryRunAccepted, HTTPStatus: 201}
	edit(&result)
	return &contract.ValidationReport{ProfileID: "target", ValidatedAt: testkit.Collected, Results: []contract.ValidationResult{result}}
}

func TestDryRunRules(t *testing.T) {
	set := func(outcome contract.DryRunOutcome) func(*contract.ValidationResult) {
		return func(r *contract.ValidationResult) {
			r.Outcome, r.Category, r.Reason = outcome, "webhook", "Reason given."
		}
	}
	mutated := func(attribution string) func(*contract.ValidationResult) {
		return func(r *contract.ValidationResult) {
			r.Mutations = []contract.MutationPath{{Path: "/spec/x", Change: "added", Attribution: attribution}}
		}
	}
	with := func(edit func(*contract.ValidationResult)) assess.Options {
		return assess.Options{Validation: report(t, service, edit)}
	}
	testkit.Run(t, "KT-ADM-002", []testkit.Case{
		{Name: "accepted", Manifests: service, Options: with(set(contract.DryRunAccepted)), Want: "pass"},
		{Name: "denied", Manifests: service, Options: with(set(contract.DryRunDenied)), Want: "fail/blocker"},
		{Name: "conflict", Manifests: service, Options: with(set(contract.DryRunConflict)), Want: "unknown/warning"},
		{Name: "unauthorized", Manifests: service, Options: with(set(contract.DryRunUnauthorized)), Want: "unknown/warning"},
		{Name: "unsupported", Manifests: service, Options: with(set(contract.DryRunUnsupported)), Want: "unknown/warning"},
		{Name: "skipped", Manifests: service, Options: with(set(contract.DryRunSkipped)), Want: "none"},
		{Name: "different content", Manifests: service, Options: with(func(r *contract.ValidationResult) { r.ObjectDigest = "sha256:0" }), Want: "unknown/warning", Contains: "different object content"},
		{Name: "no report", Manifests: service, Want: "none"},
	})
	testkit.Run(t, "KT-ADM-003", []testkit.Case{
		{Name: "defaults only", Manifests: service, Options: with(mutated("api-default")), Want: "pass"},
		{Name: "other changes", Manifests: service, Options: with(mutated("unattributed")), Want: "unknown/information", Contains: "/spec/x"},
		{Name: "denied", Manifests: service, Options: with(set(contract.DryRunDenied)), Want: "none"},
		{Name: "unreadable response", Manifests: service, Options: with(func(r *contract.ValidationResult) { r.MutationsUnknown = true }), Want: "unknown/information", Contains: "could not be read"},
	})
}

func TestQuota(t *testing.T) {
	quota := func(scoped bool) testkit.Mod {
		return func(p *contract.Profile) {
			p.Capabilities.ResourceQuotas.Value = []contract.ResourceQuota{{Namespace: "demo", Hard: map[string]string{"requests.cpu": "4", "limits.memory": "1Gi"}, Scoped: scoped}}
		}
	}
	podLevel := "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {resources: {requests: {cpu: 1}}, containers: [{name: main, image: x}]}\n"
	bundled := "---\napiVersion: v1\nkind: ResourceQuota\nmetadata: {name: q}\nspec: {hard: {requests.cpu: 4}}\n"
	complete := "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: main, image: x, resources: {requests: {cpu: 1}, limits: {memory: 1Mi}}}]}\n"
	testkit.Run(t, "KT-ADM-004", []testkit.Case{
		{Name: "missing statements", Manifests: plainPod, Profile: []testkit.Mod{quota(false)}, Want: "fail/warning"},
		{Name: "complete", Manifests: complete, Profile: []testkit.Mod{quota(false)}, Want: "pass"},
		{Name: "scoped quota", Manifests: plainPod, Profile: []testkit.Mod{quota(true)}, Want: "unknown/warning", Contains: "scopes"},
		{Name: "scoped quota that is satisfied", Manifests: complete, Profile: []testkit.Mod{quota(true)}, Want: "pass"},
		{Name: "quota in the bundle", Manifests: plainPod + bundled, Want: "fail/warning", Contains: "requests.cpu"},
		{Name: "quota in the bundle without collection", Manifests: plainPod + bundled, Profile: []testkit.Mod{testkit.Cover(contract.SectionResourceQuotas, contract.CoverageNotCollected)}, Want: "fail/warning"},
		{Name: "scoped quota in the bundle", Manifests: plainPod + strings.Replace(bundled, "spec: {", "spec: {scopes: [NotTerminating], ", 1), Want: "unknown/warning"},
		{Name: "quota in another namespace", Manifests: plainPod + strings.Replace(bundled, "name: q", "name: q, namespace: other", 1), Want: "pass"},
		{Name: "pod-level request only", Manifests: podLevel, Profile: []testkit.Mod{quota(false)}, Want: "pass"},
		{Name: "pod-level resources on an old release", Manifests: podLevel, Profile: []testkit.Mod{quota(false), serverMinor("30")}, Want: "fail/warning"},
		{Name: "pod-level resources in the alpha phase", Manifests: podLevel, Profile: []testkit.Mod{quota(false), serverMinor("33")}, Want: "unknown/warning", Contains: "1.34"},
		{Name: "pod-level limits", Manifests: "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {resources: {limits: {cpu: 1, memory: 1Mi}}, containers: [{name: main, image: x}]}\n", Profile: []testkit.Mod{quota(false)}, Want: "pass"},

		{Name: "no quota", Manifests: plainPod, Want: "pass"},
		{Name: "forbidden", Manifests: plainPod, Profile: []testkit.Mod{testkit.Cover(contract.SectionResourceQuotas, contract.CoverageForbidden)}, Want: "unknown/information"},
		{Name: "not collected", Manifests: plainPod, Profile: []testkit.Mod{testkit.Cover(contract.SectionResourceQuotas, contract.CoverageNotCollected)}, Want: "none"},
	})
}
