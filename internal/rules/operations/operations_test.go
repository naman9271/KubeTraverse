package operations_test

import (
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func controllers(items ...contract.Controller) testkit.Mod {
	return func(p *contract.Profile) { p.Capabilities.Controllers.Value = items }
}

func declare(capability contract.DeclaredCapability, subject string, available bool) testkit.Mod {
	return testkit.Declare(contract.Declaration{Capability: capability, Subject: subject, Available: available})
}

const certificate = "apiVersion: cert-manager.io/v1\nkind: Certificate\nmetadata: {name: web}\nspec: {secretName: tls}\n"

func TestControllers(t *testing.T) {
	crd := testkit.Serve("cert-manager.io", "v1", true, "Certificate")
	widget := "apiVersion: example.com/v1\nkind: Widget\nmetadata: {name: w}\n"
	widgets := testkit.Serve("example.com", "v1", true, "Widget")
	installed := "---\napiVersion: apps/v1\nkind: Deployment\nmetadata: {name: cm}\nspec: {template: {spec: {containers: [{name: c, image: \"quay.io/jetstack/cert-manager-controller:v1.20.0\"}]}}}\n"
	ingress := "apiVersion: networking.k8s.io/v1\nkind: Ingress\nmetadata: {name: web}\nspec: {ingressClassName: traefik}\n"
	claim := "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: c}\nspec: {storageClassName: local-path}\n"
	manager := func(ready int) testkit.Mod {
		return controllers(contract.Controller{Name: "cert-manager", Kind: "Deployment", Desired: 1, Ready: ready})
	}
	testkit.Run(t, "KT-OPS-001", []testkit.Case{
		{Name: "no dependency", Manifests: "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n", Want: "none"},
		{Name: "kind not served", Manifests: certificate, Want: "none"},
		{Name: "running", Manifests: certificate, Profile: []testkit.Mod{crd, manager(1)}, Want: "pass", Contains: "cert-manager"},
		{Name: "no ready replica", Manifests: certificate, Profile: []testkit.Mod{crd, manager(0)}, Want: "fail/warning", Contains: "no ready replica"},
		{Name: "not observed", Manifests: certificate, Profile: []testkit.Mod{crd, controllers()}, Want: "unknown/warning", Contains: "managed platform"},
		{Name: "installed by the bundle", Manifests: certificate + installed, Profile: []testkit.Mod{crd, controllers()}, Want: "unknown/information", Contains: "Deployment/demo/cm"},
		{Name: "declared", Manifests: certificate, Profile: []testkit.Mod{crd, controllers(), declare(contract.DeclareController, "cert-manager", true)}, Want: "pass"},
		{Name: "declared missing", Manifests: certificate, Profile: []testkit.Mod{crd, controllers(), declare(contract.DeclareController, "cert-manager", false)}, Want: "fail/blocker"},
		{Name: "unknown operator", Manifests: widget, Profile: []testkit.Mod{widgets}, Want: "unknown/warning", Contains: "does not recognise"},
		{Name: "unknown operator that is declared", Manifests: widget, Profile: []testkit.Mod{widgets, declare(contract.DeclareController, "example.com", true)}, Want: "pass"},
		{Name: "not collected", Manifests: certificate, Profile: []testkit.Mod{crd, testkit.Cover(contract.SectionControllers, contract.CoverageNotCollected)}, Want: "unknown/information", Contains: "cert-manager.io", Field: "/coverage/controllers"},
		{Name: "forbidden", Manifests: certificate, Profile: []testkit.Mod{crd, testkit.Cover(contract.SectionControllers, contract.CoverageForbidden)}, Want: "unknown/warning"},
		{Name: "ingress controller running", Manifests: ingress, Want: "pass", Contains: "traefik"},
		{Name: "ingress controller down", Manifests: ingress, Profile: []testkit.Mod{controllers(contract.Controller{Name: "traefik", Kind: "Deployment", Desired: 2})}, Want: "fail/warning"},
		{Name: "provisioner running", Manifests: claim, Want: "pass", Contains: "local-path-provisioner"},
		{Name: "default ingress controller down", Manifests: strings.Replace(ingress, "ingressClassName: traefik", "", 1), Profile: []testkit.Mod{controllers(contract.Controller{Name: "traefik", Kind: "Deployment", Desired: 2})}, Want: "fail/warning"},
		{Name: "default provisioner down", Manifests: strings.Replace(claim, "storageClassName: local-path", "", 1), Profile: []testkit.Mod{controllers(contract.Controller{Name: "local-path-provisioner", Kind: "Deployment", Desired: 1})}, Want: "fail/warning"},
		{Name: "provisioner missing", Manifests: claim, Profile: []testkit.Mod{controllers()}, Want: "unknown/warning"},
	})
}

func TestNetworkPolicies(t *testing.T) {
	policy := "apiVersion: networking.k8s.io/v1\nkind: NetworkPolicy\nmetadata: {name: deny}\nspec: {podSelector: {}}\n"
	testkit.Run(t, "KT-OPS-002", []testkit.Case{
		{Name: "no policy", Manifests: certificate, Want: "none"},
		{Name: "plugin with support", Manifests: policy, Profile: []testkit.Mod{controllers(contract.Controller{Name: "calico", Kind: "DaemonSet", Desired: 3, Ready: 3})}, Want: "pass"},
		{Name: "plugin that is down", Manifests: policy, Profile: []testkit.Mod{controllers(contract.Controller{Name: "calico", Kind: "DaemonSet", Desired: 3})}, Want: "unknown/warning"},
		{Name: "no plugin recognised", Manifests: policy, Want: "unknown/warning", Contains: "no effect"},
		{Name: "declared", Manifests: policy, Profile: []testkit.Mod{declare(contract.DeclareNetworkPolicy, "", true)}, Want: "pass"},
		{Name: "declared missing", Manifests: policy, Profile: []testkit.Mod{declare(contract.DeclareNetworkPolicy, "", false)}, Want: "fail/warning"},
	})
}
