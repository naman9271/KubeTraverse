package networking_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	plannedNginx   = "---\napiVersion: networking.k8s.io/v1\nkind: IngressClass\nmetadata: {name: nginx}\nspec: {controller: k8s.io/ingress-nginx}\n"
	plannedDefault = "---\napiVersion: networking.k8s.io/v1\nkind: IngressClass\nmetadata: {name: nginx, annotations: {ingressclass.kubernetes.io/is-default-class: 'true'}}\nspec: {controller: k8s.io/ingress-nginx}\n"
)

func ingress(metadata, spec string) string {
	return fmt.Sprintf(`
apiVersion: networking.k8s.io/v1
kind: Ingress
metadata: {name: web%s}
spec: {%srules: [{http: {paths: [{path: /, pathType: Prefix, backend: {service: {name: web, port: {number: 80}}}}]}}]}
`, metadata, spec)
}

func service(name, metadata, spec string) string {
	return fmt.Sprintf("\n---\napiVersion: v1\nkind: Service\nmetadata: {name: %s%s}\nspec: {%sports: [{name: http, port: 80}]}\n", name, metadata, spec)
}

var forbidden = testkit.Cover(contract.SectionIngressClasses, contract.CoverageForbidden)

func provider(name string, available bool) testkit.Mod {
	return testkit.Declare(contract.Declaration{Capability: contract.DeclareLoadBalancer, Available: available, Provider: name})
}

func TestNamedIngressClass(t *testing.T) {
	testkit.Run(t, "KT-NET-001", []testkit.Case{
		{Name: "present", Manifests: ingress("", "ingressClassName: traefik, "), Want: "pass"},
		{Name: "absent", Manifests: ingress("", "ingressClassName: nginx, "), Want: "fail/blocker", Contains: "The target offers: traefik."},
		{Name: "forbidden", Manifests: ingress("", "ingressClassName: nginx, "), Profile: []testkit.Mod{forbidden}, Want: "unknown/warning"},
		{Name: "planned", Manifests: ingress("", "ingressClassName: nginx, ") + "---\napiVersion: networking.k8s.io/v1\nkind: IngressClass\nmetadata: {name: nginx}\nspec: {controller: k8s.io/ingress-nginx}\n", Want: "unknown/information"},
		{Name: "legacy annotation", Manifests: ingress(", annotations: {kubernetes.io/ingress.class: nginx}", ""), Want: "unknown/warning", Contains: "legacy"},
		{Name: "legacy annotation with matching class", Manifests: ingress(", annotations: {kubernetes.io/ingress.class: traefik}", ""), Want: "unknown/information"},
		{Name: "empty class", Manifests: ingress("", "ingressClassName: '', "), Want: "fail/blocker", Contains: "empty string"},
		{Name: "annotation and field differ", Manifests: ingress(", annotations: {kubernetes.io/ingress.class: nginx}", "ingressClassName: traefik, "), Want: "fail/blocker", Contains: "different classes"},
		{Name: "annotation and field agree", Manifests: ingress(", annotations: {kubernetes.io/ingress.class: traefik}", "ingressClassName: traefik, "), Want: "pass"},
		{Name: "no class", Manifests: ingress("", ""), Want: "none"},
	})
}

func TestAnnotations(t *testing.T) {
	aws := service("web", ", annotations: {service.beta.kubernetes.io/aws-load-balancer-type: external}", "")
	nginx := ingress(", annotations: {nginx.ingress.kubernetes.io/rewrite-target: /}", "ingressClassName: traefik, ")
	classless := ingress(", annotations: {nginx.ingress.kubernetes.io/rewrite-target: /}", "")
	nginxClass := contract.IngressClass{Name: "nginx", Controller: "k8s.io/ingress-nginx"}
	traefikClass := contract.IngressClass{Name: "traefik", Controller: "traefik.io/ingress-controller"}
	defaultTraefik := contract.IngressClass{Name: "traefik", Controller: "traefik.io/ingress-controller", Default: true}
	testkit.Run(t, "KT-NET-002", []testkit.Case{
		{Name: "provider unknown", Manifests: aws, Want: "unknown/warning", Contains: "AWS"},
		{Name: "provider matches", Manifests: aws, Profile: []testkit.Mod{provider("aws", true)}, Want: "pass"},
		{Name: "provider differs", Manifests: aws, Profile: []testkit.Mod{provider("metallb", true)}, Want: "fail/warning"},
		{Name: "no load balancer", Manifests: aws, Profile: []testkit.Mod{provider("", false)}, Want: "fail/warning"},
		{Name: "controller absent", Manifests: nginx, Want: "fail/warning", Contains: "would be ignored"},
		{Name: "controller unknown", Manifests: nginx, Profile: []testkit.Mod{forbidden}, Want: "unknown/warning"},
		{Name: "controller of the only default", Manifests: classless, Profile: []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "nginx", Controller: "k8s.io/ingress-nginx", Default: true})}, Want: "pass"},
		{Name: "no class and no default", Manifests: classless, Profile: []testkit.Mod{testkit.IngressClasses(nginxClass)}, Want: "unknown/warning", Contains: "could not be determined"},
		{Name: "legacy class not found", Manifests: ingress(", annotations: {kubernetes.io/ingress.class: other, nginx.ingress.kubernetes.io/rewrite-target: /}", ""), Profile: []testkit.Mod{testkit.IngressClasses(nginxClass)}, Want: "unknown/warning", Contains: "was not found"},
		{Name: "second controller instance", Manifests: strings.Replace(nginx, "traefik", "internal", 1), Profile: []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "internal", Controller: "k8s.io/internal-ingress-nginx"})}, Want: "unknown/warning", Contains: "second instance"},
		{Name: "unfamiliar controllers only", Manifests: nginx, Profile: []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "x", Controller: "x.example/y"})}, Want: "unknown/warning", Contains: "x.example/y"},
		{Name: "controller of the own class", Manifests: strings.Replace(nginx, "traefik", "nginx", 1), Profile: []testkit.Mod{testkit.IngressClasses(nginxClass, traefikClass)}, Want: "pass"},
		{Name: "controller of another class", Manifests: nginx, Profile: []testkit.Mod{testkit.IngressClasses(nginxClass, traefikClass)}, Want: "fail/warning", Contains: "is served by controller"},
		{Name: "controller of the default class", Manifests: classless, Profile: []testkit.Mod{testkit.IngressClasses(nginxClass, defaultTraefik)}, Want: "fail/warning", Contains: "is served by controller"},
		{Name: "own class not found", Manifests: nginx, Profile: []testkit.Mod{testkit.IngressClasses(nginxClass)}, Want: "unknown/warning", Contains: "was not found"},
		{Name: "controller planned for the own class", Manifests: strings.Replace(nginx, "traefik", "nginx", 1) + plannedNginx, Want: "unknown/information", Contains: "not been observed"},
		{Name: "controller planned", Manifests: classless + plannedNginx, Profile: []testkit.Mod{testkit.IngressClasses()}, Want: "unknown/information", Contains: "not been observed"},
		{Name: "unrelated annotation", Manifests: ingress(", annotations: {example.test/owner: team}", ""), Want: "none"},
	})
}

func TestLoadBalancer(t *testing.T) {
	lb := service("web", "", "type: LoadBalancer, ")
	testkit.Run(t, "KT-NET-003", []testkit.Case{
		{Name: "unknown", Manifests: lb, Want: "unknown/warning"},
		{Name: "declared present", Manifests: lb, Profile: []testkit.Mod{provider("metallb", true)}, Want: "pass"},
		{Name: "declared absent", Manifests: lb, Profile: []testkit.Mod{provider("", false)}, Want: "fail/blocker"},
		{Name: "expired declaration", Manifests: lb, Profile: []testkit.Mod{testkit.Declare(contract.Declaration{Capability: contract.DeclareLoadBalancer, Available: true, ExpiresAt: "2026-12-20T11:00:00Z"})}, Want: "unknown/warning"},
		{Name: "class with an implementation", Manifests: service("web", "", "type: LoadBalancer, loadBalancerClass: example.test/lb, "), Profile: []testkit.Mod{provider("metallb", true)}, Want: "unknown/warning", Contains: "example.test/lb", Field: "/spec/loadBalancerClass"},
		{Name: "class without an implementation", Manifests: service("web", "", "type: LoadBalancer, loadBalancerClass: example.test/lb, "), Profile: []testkit.Mod{provider("", false)}, Want: "fail/blocker"},
		{Name: "cluster IP", Manifests: service("web", "", ""), Want: "none"},
	})
}

func TestDefaultIngressClass(t *testing.T) {
	plain := ingress("", "")
	two := testkit.IngressClasses(contract.IngressClass{Name: "a", Controller: "a", Default: true}, contract.IngressClass{Name: "b", Controller: "b", Default: true})
	old := func(p *contract.Profile) { p.Capabilities.ServerVersion.Value.Minor = "24+" }
	testkit.Run(t, "KT-NET-004", []testkit.Case{
		{Name: "one default", Manifests: plain, Want: "pass"},
		{Name: "no default", Manifests: plain, Profile: []testkit.Mod{testkit.IngressClasses()}, Want: "fail/warning"},
		{Name: "several on a current release", Manifests: plain, Profile: []testkit.Mod{two}, Want: "unknown/warning", Contains: "pick the newest"},
		{Name: "several on an old release", Manifests: plain, Profile: []testkit.Mod{two, old}, Want: "fail/warning", Contains: "rejects"},
		{Name: "forbidden", Manifests: plain, Profile: []testkit.Mod{forbidden}, Want: "unknown/warning"},
		{Name: "named", Manifests: ingress("", "ingressClassName: traefik, "), Want: "none"},
		{Name: "empty name", Manifests: ingress("", "ingressClassName: '', "), Want: "none"},
		{Name: "empty annotation", Manifests: ingress(", annotations: {kubernetes.io/ingress.class: ''}", ""), Want: "unknown/warning", Contains: "assigns no default"},
		{Name: "default switched off", Manifests: plain + strings.Replace(strings.Replace(plannedDefault, "name: nginx", "name: traefik", 1), "'true'", "'false'", 1), Want: "unknown/warning", Contains: "switch that setting off"},
		{Name: "planned default", Manifests: plain + plannedDefault, Profile: []testkit.Mod{testkit.IngressClasses()}, Want: "unknown/information", Contains: "planned"},
		{Name: "second planned default", Manifests: plain + plannedDefault, Want: "unknown/warning", Contains: "traefik, nginx"},
		{Name: "default supplied again", Manifests: plain + strings.Replace(plannedDefault, "name: nginx", "name: traefik", 1), Want: "pass"},
	})
}

const gateway = `
apiVersion: gateway.networking.k8s.io/v1
kind: Gateway
metadata: {name: edge}
spec: {gatewayClassName: envoy, listeners: [{name: http, port: 80, protocol: HTTP}]}
`

const route = `
apiVersion: gateway.networking.k8s.io/v1
kind: HTTPRoute
metadata: {name: web}
spec: {parentRefs: [{name: edge}], rules: [{backendRefs: [{name: web, port: 80}]}]}
`

func TestGateway(t *testing.T) {
	class := func(accepted string) testkit.Mod {
		return func(p *contract.Profile) {
			p.Capabilities.GatewayClasses.Value = []contract.GatewayClass{{Name: "envoy", Controller: "gateway.envoyproxy.io/gatewayclass-controller", Accepted: accepted}}
		}
	}
	testkit.Run(t, "KT-NET-005", []testkit.Case{
		{Name: "not applicable", Manifests: "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n", Want: "none"},
		{Name: "accepted", Manifests: gateway, Profile: []testkit.Mod{class("True")}, Want: "pass"},
		{Name: "not accepted", Manifests: gateway, Profile: []testkit.Mod{class("False")}, Want: "fail/warning"},
		{Name: "absent", Manifests: gateway, Want: "fail/blocker"},
		{Name: "forbidden", Manifests: gateway, Profile: []testkit.Mod{testkit.Cover(contract.SectionGatewayClasses, contract.CoverageForbidden)}, Want: "unknown/warning"},
		{Name: "planned", Manifests: gateway + "---\napiVersion: gateway.networking.k8s.io/v1\nkind: GatewayClass\nmetadata: {name: envoy}\nspec: {controllerName: example.test/gw}\n", Want: "unknown/information"},
		{Name: "parent outside the bundle", Manifests: route, Want: "unknown/warning", Contains: "parent Gateway"},
	})
}

func TestBackends(t *testing.T) {
	object := func(available bool) testkit.Mod {
		return testkit.Declare(contract.Declaration{Capability: contract.DeclareObject, Subject: "Service/demo/web", Available: available})
	}
	testkit.Run(t, "KT-NET-006", []testkit.Case{
		{Name: "not applicable", Manifests: "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: c}\n", Want: "none"},
		{Name: "in bundle", Manifests: ingress("", "") + service("web", "", ""), Want: "pass"},
		{Name: "port not exposed", Manifests: ingress("", "") + "---\napiVersion: v1\nkind: Service\nmetadata: {name: web}\nspec: {ports: [{port: 8080}]}\n", Want: "fail/warning"},
		{Name: "outside bundle", Manifests: ingress("", ""), Want: "unknown/warning"},
		{Name: "declared present", Manifests: ingress("", ""), Profile: []testkit.Mod{object(true)}, Want: "pass"},
		{Name: "declared absent", Manifests: ingress("", ""), Profile: []testkit.Mod{object(false)}, Want: "fail/blocker"},
		{Name: "route backend", Manifests: route + service("web", "", ""), Want: "pass"},
	})
}

func TestRouteAttachment(t *testing.T) {
	class := func(p *contract.Profile) {
		p.Capabilities.GatewayClasses.Value = []contract.GatewayClass{{Name: "envoy", Controller: "x", Accepted: "True"}}
	}
	nearby := testkit.Declare(contract.Declaration{ID: "decl-near", Capability: contract.DeclareObject, Subject: "Gateway/demo/edge", Available: true})
	declared := testkit.Declare(contract.Declaration{Capability: contract.DeclareObject, Subject: "Gateway/infra/edge", Available: true})
	attach := func(ref, listener, extra string) string {
		text := strings.Replace(route, "{name: edge}", "{name: edge"+ref+"}", 1) + "---"
		return text + strings.Replace(strings.Replace(gateway, "name: edge", "name: edge, namespace: infra", 1), "protocol: HTTP", "protocol: "+listener, 1) + extra
	}
	const (
		cross    = ", namespace: infra"
		selector = "HTTP, allowedRoutes: {namespaces: {from: Selector, selector: "
		labelled = "---\napiVersion: v1\nkind: Namespace\nmetadata: {name: demo, labels: {team: web}}\n"
	)
	own := func(ref string) string {
		return strings.Replace(route, "{name: edge}", "{name: edge"+ref+"}", 1) + "---" + gateway
	}
	cases := []struct{ name, manifests, want string }{
		{"same namespace", own(""), "pass"},
		{"listener by name", own(", sectionName: http"), "pass"},
		{"missing listener", own(", sectionName: https"), "fail/warning"},
		{"listener by port", own(", port: 80"), "pass"},
		{"missing port", own(", port: 81"), "fail/warning"},
		{"other namespace by default", attach(cross, "HTTP", ""), "fail/warning"},
		{"all namespaces", attach(cross, "HTTP, allowedRoutes: {namespaces: {from: All}}", ""), "pass"},
		{"route kind not allowed", attach(cross, "HTTP, allowedRoutes: {kinds: [{kind: GRPCRoute}], namespaces: {from: All}}", ""), "fail/warning"},
		{"protocol without HTTP routes", attach(cross, "TCP, allowedRoutes: {namespaces: {from: All}}", ""), "fail/warning"},
		{"selected by name", attach(cross, selector+"{matchLabels: {kubernetes.io/metadata.name: demo}}}}", ""), "pass"},
		{"not selected by name", attach(cross, selector+"{matchLabels: {kubernetes.io/metadata.name: other}}}}", ""), "fail/warning"},
		{"selected by a supplied label", attach(cross, selector+"{matchLabels: {team: web}}}}", labelled), "pass"},
		{"selected by an unseen label", attach(cross, selector+"{matchLabels: {team: web}}}}", ""), "unknown/warning"},
		{"selected by an expression", attach(cross, selector+"{matchExpressions: [{key: team, operator: Exists}]}}}", labelled), "unknown/warning"},
		{"selector missing", attach(cross, "HTTP, allowedRoutes: {namespaces: {from: Selector}}", ""), "unknown/warning"},
		{"selector for everything", attach(cross, selector+"{}}}", ""), "pass"},
		{"selector with a map value", attach(cross, selector+"{matchLabels: {team: {a: b}}}}}", strings.Replace(labelled, "team: web", "team: {a: b}", 1)), "unknown/warning"},
		{"TCP route on TLS passthrough", strings.Replace(attach(cross, "TLS, tls: {mode: Passthrough}, allowedRoutes: {namespaces: {from: All}}", ""), "HTTPRoute", "TCPRoute", 1), "fail/warning"},
		{"TCP route on TLS terminate", strings.Replace(attach(cross, "TLS, allowedRoutes: {namespaces: {from: All}}", ""), "HTTPRoute", "TCPRoute", 1), "pass"},
		{"declared in the same namespace", route, "unknown/information"},
		{"declared elsewhere", strings.Replace(route, "{name: edge}", "{name: edge, namespace: infra}", 1), "unknown/warning"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := testkit.Assess(t, c.manifests, assess.Options{}, testkit.Profile(t, class, declared, nearby))
			for _, f := range testkit.Findings(r, "KT-NET-005") {
				if strings.HasSuffix(f.Resource.Kind, "Route") {
					if got := testkit.Verdict(f); got != c.want {
						t.Errorf("want %s, got %s: %s", c.want, got, f.Message)
					}
					return
				}
			}
			t.Error("no finding for the route")
		})
	}
}

func TestRouteWithoutANamespace(t *testing.T) {
	text := strings.Replace(route, "{name: edge}", "{name: edge, namespace: infra}", 1) + "---" + strings.Replace(gateway, "name: edge", "name: edge, namespace: infra", 1)
	r, err := assess.Run(context.Background(), assess.Options{Bundle: testkit.Bundle(t, text), Targets: []*profile.Loaded{testkit.Profile(t)}, Now: testkit.Now})
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range testkit.Findings(r, "KT-NET-005") {
		if f.Resource.Kind == "HTTPRoute" && f.Outcome != contract.OutcomeUnknown {
			t.Errorf("got %s: %s", testkit.Verdict(f), f.Message)
		}
	}
}

func TestCrossNamespaceBackends(t *testing.T) {
	remote := strings.Replace(route, "{name: web, port: 80}", "{name: web, namespace: shop, port: 80}", 1)
	target := service("web", ", namespace: shop", "")
	grant := func(from, to string) string {
		return "---\napiVersion: gateway.networking.k8s.io/v1beta1\nkind: ReferenceGrant\nmetadata: {name: g, namespace: shop}\nspec: {from: [{group: gateway.networking.k8s.io, kind: HTTPRoute, namespace: " + from + "}], to: [{group: '', kind: Service" + to + "}]}\n"
	}
	testkit.Run(t, "KT-NET-006", []testkit.Case{
		{Name: "no grant", Manifests: remote + target, Want: "unknown/warning", Contains: "ReferenceGrant"},
		{Name: "grant", Manifests: remote + target + grant("demo", ""), Want: "pass"},
		{Name: "grant by name", Manifests: remote + target + grant("demo", ", name: web"), Want: "pass"},
		{Name: "grant for another Service", Manifests: remote + target + grant("demo", ", name: api"), Want: "unknown/warning", Contains: "ReferenceGrant"},
		{Name: "grant for another namespace", Manifests: remote + target + grant("other", ""), Want: "unknown/warning", Contains: "ReferenceGrant"},
		{Name: "port not exposed", Manifests: strings.Replace(remote, "port: 80", "port: 81", 1) + target, Want: "fail/warning", Contains: "port"},
	})
}
