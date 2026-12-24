package dependency_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func pod(env string) string {
	return "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: main, image: x, envFrom: [" + env + "]}]}\n"
}

func priority(name string) string {
	return "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {priorityClassName: " + name + ", containers: [{name: main, image: x}]}\n"
}

func volume(source string) string {
	return "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: main, image: x}], volumes: [{name: v, " + source + "}]}\n"
}

func TestReferences(t *testing.T) {
	object := func(available bool) testkit.Mod {
		return testkit.Declare(contract.Declaration{Capability: contract.DeclareObject, Subject: "ConfigMap/demo/settings", Available: available})
	}
	needed := pod("{configMapRef: {name: settings}}")
	testkit.Run(t, "KT-GRAPH-001", []testkit.Case{
		{Name: "in bundle", Manifests: needed + "---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: settings}\n", Want: "pass"},
		{Name: "outside bundle", Manifests: needed, Want: "unknown/warning"},
		{Name: "optional", Manifests: pod("{configMapRef: {name: settings, optional: true}}"), Want: "unknown/information"},
		{Name: "declared present", Manifests: needed, Profile: []testkit.Mod{object(true)}, Want: "pass"},
		{Name: "declared absent", Manifests: needed, Profile: []testkit.Mod{object(false)}, Want: "fail/blocker"},
		{Name: "other namespace does not count", Manifests: needed + "---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: settings, namespace: other}\n", Want: "unknown/warning"},
		{Name: "root certificate", Manifests: pod("{configMapRef: {name: kube-root-ca.crt}}"), Want: "pass", Contains: "control plane"},
		{Name: "root certificate without a version", Manifests: pod("{configMapRef: {name: kube-root-ca.crt}}"), Profile: []testkit.Mod{testkit.Cover(contract.SectionServerVersion, contract.CoverageForbidden)}, Want: "unknown/warning"},
		{Name: "cloned claim", Manifests: "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: copy}\nspec: {dataSource: {kind: PersistentVolumeClaim, name: original}}\n", Want: "unknown/warning", Contains: "source claim"},
		{Name: "CSI secret", Manifests: volume("csi: {driver: x, nodePublishSecretRef: {name: s}}"), Want: "unknown/warning", Field: "/spec/volumes/0/csi/nodePublishSecretRef/name"},
		{Name: "Azure file secret", Manifests: volume("azureFile: {shareName: x, secretName: s}"), Want: "unknown/warning", Field: "/spec/volumes/0/azureFile/secretName"},
		{Name: "priority class outside bundle", Manifests: priority("business"), Want: "fail/blocker", Field: "/spec/priorityClassName", Contains: "is missing on the target"},
		{Name: "priority class on the target", Manifests: priority("business"), Profile: []testkit.Mod{func(p *contract.Profile) {
			p.Capabilities.PriorityClasses.Value = append(p.Capabilities.PriorityClasses.Value, contract.PriorityClass{Name: "business"})
		}}, Want: "pass"},
		{Name: "priority classes not readable", Manifests: priority("business"), Profile: []testkit.Mod{testkit.Cover(contract.SectionPriorityClasses, contract.CoverageForbidden)}, Want: "unknown/warning"},
		{Name: "secret from an external store", Manifests: volume("secret: {secretName: db}") + "---\napiVersion: external-secrets.io/v1\nkind: ExternalSecret\nmetadata: {name: db}\nspec: {data: [{secretKey: hidden}]}\n", Want: "unknown/information", Contains: "ExternalSecret"},
		{Name: "secret named by its target", Manifests: volume("secret: {secretName: db}") + "---\napiVersion: external-secrets.io/v1\nkind: ExternalSecret\nmetadata: {name: other}\nspec: {target: {name: db}}\n", Want: "unknown/information", Contains: "created by"},
		{Name: "secret from a certificate", Manifests: volume("secret: {secretName: tls}") + "---\napiVersion: cert-manager.io/v1\nkind: Certificate\nmetadata: {name: web}\nspec: {secretName: tls}\n", Want: "unknown/information", Contains: "Certificate"},
		{Name: "store of an external secret", Manifests: "apiVersion: external-secrets.io/v1\nkind: ExternalSecret\nmetadata: {name: db}\nspec: {secretStoreRef: {name: vault, kind: ClusterSecretStore}}\n", Want: "unknown/warning", Field: "/spec/secretStoreRef"},
		{Name: "priority class in bundle", Manifests: priority("business") + "---\napiVersion: scheduling.k8s.io/v1\nkind: PriorityClass\nmetadata: {name: business}\nvalue: 1000\n", Want: "pass"},
		{Name: "system priority class", Manifests: priority("system-node-critical"), Want: "pass", Contains: "built into Kubernetes"},
		{Name: "priority class declared absent", Manifests: priority("business"), Profile: []testkit.Mod{testkit.Declare(contract.Declaration{Capability: contract.DeclareObject, Subject: "PriorityClass/business"})}, Want: "fail/blocker"},
		{Name: "volume attributes class", Manifests: "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: data}\nspec: {volumeAttributesClassName: gold}\n", Want: "unknown/warning", Field: "/spec/volumeAttributesClassName"},
		{Name: "device class", Manifests: "apiVersion: resource.k8s.io/v1\nkind: ResourceClaim\nmetadata: {name: gpu}\nspec: {devices: {requests: [{name: g, exactly: {deviceClassName: gpu.example.com}}]}}\n", Want: "unknown/warning", Field: "/spec/devices/requests/0/exactly/deviceClassName"},
		{Name: "device class of an alternative", Manifests: "apiVersion: resource.k8s.io/v1\nkind: ResourceClaimTemplate\nmetadata: {name: gpu}\nspec: {spec: {devices: {requests: [{name: g, firstAvailable: [{name: a, deviceClassName: gpu.example.com}]}]}}}\n", Want: "unknown/warning", Field: "/spec/spec/devices/requests/0/firstAvailable/0/deviceClassName"},
		{Name: "resource claim template", Manifests: "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {resourceClaims: [{name: g, resourceClaimTemplateName: gpu}], containers: [{name: main, image: x}]}\n", Want: "unknown/warning", Field: "/spec/resourceClaims/0/resourceClaimTemplateName"},
		{Name: "pull secret of a service account", Manifests: "apiVersion: v1\nkind: ServiceAccount\nmetadata: {name: app}\nimagePullSecrets: [{name: registry}]\n", Want: "unknown/warning", Field: "/imagePullSecrets/0/name"},
		{Name: "no references", Manifests: pod(""), Want: "none"},
	})
}

func TestSeverityFollowsTheReference(t *testing.T) {
	missing := func(subject string) []testkit.Mod {
		return []testkit.Mod{testkit.Declare(contract.Declaration{Capability: contract.DeclareObject, Subject: subject, Available: false})}
	}
	set := "apiVersion: apps/v1\nkind: StatefulSet\nmetadata: {name: db}\nspec: {serviceName: db, selector: {matchLabels: {a: b}}, template: {metadata: {labels: {a: b}}, spec: {containers: [{name: main, image: x}]}}}\n"
	pull := "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {imagePullSecrets: [{name: reg}], containers: [{name: main, image: x}]}\n"
	testkit.Run(t, "KT-GRAPH-001", []testkit.Case{
		{Name: "governing Service", Manifests: set, Profile: missing("Service/demo/db"), Want: "fail/warning"},
		{Name: "pull Secret", Manifests: pull, Profile: missing("Secret/demo/reg"), Want: "fail/warning"},
		{Name: "mounted Secret", Manifests: volume("secret: {secretName: s}"), Profile: missing("Secret/demo/s"), Want: "fail/blocker"},
	})
}

func TestAbsentNamespace(t *testing.T) {
	plain := "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c, namespace: demo}\n"
	gone := func(p *contract.Profile) {
		p.Capabilities.NamespacePolicies.Value = []contract.NamespacePolicy{{Name: "demo", Present: false}}
	}
	outside := func(p *contract.Profile) { p.Capabilities.NamespacePolicies.Value = nil }
	testkit.Run(t, "KT-GRAPH-001", []testkit.Case{
		{Name: "present", Manifests: plain, Want: "none"},
		{Name: "absent", Manifests: plain, Profile: []testkit.Mod{gone}, Want: "fail/warning", Field: "/metadata/namespace", Contains: "did not exist"},
		{Name: "outside the collected scope", Manifests: plain, Profile: []testkit.Mod{outside}, Want: "none"},
	})
	created := testkit.Assess(t, plain+"---\napiVersion: v1\nkind: Namespace\nmetadata: {name: demo}\n", assess.Options{}, testkit.Profile(t, gone))
	if got := testkit.Verdict(testkit.One(t, created, "KT-GRAPH-001")); got != "unknown/information" {
		t.Errorf("a namespace that the manifests create: %s", got)
	}
}
