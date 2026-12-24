package api_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func object(apiVersion, kind string) string {
	return "apiVersion: " + apiVersion + "\nkind: " + kind + "\nmetadata: {name: x}\nspec: {}\n"
}

const crd = `
---
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata: {name: widgets.example.test}
spec:
  group: example.test
  scope: Namespaced
  names: {kind: Widget, plural: widgets}
  versions: [{name: v1, served: true, storage: true}, {name: v1alpha1, served: false, storage: false}]
`

var forbidden = testkit.Cover(contract.SectionAPIDiscovery, contract.CoverageForbidden)

func TestServedAPI(t *testing.T) {
	testkit.Run(t, "KT-API-001", []testkit.Case{
		{Name: "exact version served", Manifests: object("apps/v1", "Deployment"), Want: "pass"},
		{Name: "other version served", Manifests: object("apps/v1beta1", "Deployment"), Want: "fail/blocker", Contains: "serves Deployment as v1"},
		{Name: "failed group", Manifests: object("autoscaling/v2beta2", "HorizontalPodAutoscaler"), Profile: []testkit.Mod{testkit.FailGroup("autoscaling/v2beta2")}, Want: "unknown/warning", Contains: "failed"},
		{Name: "forbidden discovery", Manifests: object("apps/v1", "Deployment"), Profile: []testkit.Mod{forbidden}, Want: "unknown/warning"},
		{Name: "incomplete group list", Manifests: object("policy/v1", "PodDisruptionBudget"), Profile: []testkit.Mod{func(p *contract.Profile) {
			p.Capabilities.APIResources.Value.GroupListComplete = false
			p.Coverage[contract.SectionAPIDiscovery] = contract.CoveragePartial
		}}, Want: "unknown/warning"},
		{Name: "custom kind", Manifests: object("example.test/v1", "Widget"), Want: "none"},
	})
}

func TestCustomKind(t *testing.T) {
	testkit.Run(t, "KT-API-002", []testkit.Case{
		{Name: "served", Manifests: object("example.test/v1", "Widget"), Profile: []testkit.Mod{testkit.Serve("example.test", "v1", true, "Widget")}, Want: "pass"},
		{Name: "absent", Manifests: object("example.test/v1", "Widget"), Want: "fail/blocker"},
		{Name: "planned", Manifests: object("example.test/v1", "Widget") + crd, Want: "unknown/information", Contains: "planned prerequisite"},
		{Name: "unserved version of a supplied definition", Manifests: object("example.test/v1alpha1", "Widget") + crd, Want: "fail/blocker", Contains: "does not serve version v1alpha1"},
		{Name: "failed group", Manifests: object("example.test/v1", "Widget"), Profile: []testkit.Mod{testkit.FailGroup("example.test/v1")}, Want: "unknown/warning"},
		{Name: "built-in", Manifests: object("apps/v1", "Deployment"), Want: "none"},
	})
}

func TestLifecycle(t *testing.T) {
	server := func(minor string) testkit.Mod {
		return func(p *contract.Profile) { p.Capabilities.ServerVersion.Value.Minor = minor }
	}
	budget := object("policy/v1beta1", "PodDisruptionBudget")
	serve := testkit.Serve("policy", "v1beta1", true, "PodDisruptionBudget")
	testkit.Run(t, "KT-API-003", []testkit.Case{
		{Name: "removed", Manifests: budget, Want: "fail/blocker", Contains: "removed in 1.25"},
		{Name: "deprecated and served", Manifests: budget, Profile: []testkit.Mod{serve, server("23")}, Want: "fail/warning", Contains: "still serves"},
		{Name: "not yet deprecated", Manifests: budget, Profile: []testkit.Mod{serve, server("20")}, Want: "pass"},
		{Name: "release unknown", Manifests: budget, Profile: []testkit.Mod{serve, testkit.Cover(contract.SectionServerVersion, contract.CoverageUnavailable)}, Want: "unknown/warning"},
		{Name: "discovery forbidden", Manifests: budget, Profile: []testkit.Mod{forbidden}, Want: "unknown/warning"},
		{Name: "stable version", Manifests: object("apps/v1", "Deployment"), Want: "none"},
	})
}

func TestSuppliedDefinitionReplacesTheInstalledOne(t *testing.T) {
	installed := []testkit.Mod{testkit.Serve("example.test", "v1", true, "Widget"), testkit.Serve("example.test", "v1alpha1", true, "Widget")}
	old := "---\napiVersion: apiextensions.k8s.io/v1beta1\nkind: CustomResourceDefinition\nmetadata: {name: widgets.example.test}\nspec: {group: example.test, scope: Namespaced, version: v1alpha1, names: {kind: Widget, plural: widgets}, versions: [{name: v1, served: true, storage: true}, {name: v1alpha1, served: false, storage: false}]}\n"
	testkit.Run(t, "KT-API-002", []testkit.Case{
		{Name: "served by both", Manifests: object("example.test/v1", "Widget") + crd, Profile: installed, Want: "pass"},
		{Name: "switched off by the supplied definition", Manifests: object("example.test/v1alpha1", "Widget") + crd, Profile: installed, Want: "fail/blocker", Contains: "replaces the installed one"},
		{Name: "older definition with a list of versions", Manifests: object("example.test/v1alpha1", "Widget") + old, Want: "fail/blocker"},
	})
}
