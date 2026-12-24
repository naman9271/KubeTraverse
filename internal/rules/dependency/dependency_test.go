package dependency_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func pod(env string) string {
	return "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: main, image: x, envFrom: [" + env + "]}]}\n"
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
		{Name: "no references", Manifests: pod(""), Want: "none"},
	})
}
