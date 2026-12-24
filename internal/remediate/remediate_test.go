package remediate_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/remediate"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/simulate"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func claim(modes string) string {
	return "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: data, namespace: demo}\nspec: {storageClassName: gp2, accessModes: [" + modes + "], resources: {requests: {storage: 1Gi}}}\n"
}

func deployment(spec string) string {
	return "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: web, namespace: demo}\nspec: {selector: {matchLabels: {a: b}}, template: {metadata: {labels: {a: b}}, spec: " + spec + "}}\n"
}

func ingress(rest string) string {
	return "apiVersion: networking.k8s.io/v1\nkind: Ingress\nmetadata: {name: web, namespace: demo" + rest + "}\nspec: {ingressClassName: alb, defaultBackend: {service: {name: web, port: {number: 80}}}}\n"
}

func classes(names ...string) testkit.Mod {
	var list []contract.StorageClass
	for i, n := range names {
		list = append(list, contract.StorageClass{Name: n, Provisioner: "x", Default: i == 0})
	}
	return testkit.StorageClasses(list...)
}

func zones(names ...string) testkit.Mod {
	return func(p *contract.Profile) {
		c := &p.Capabilities.NodePlatforms
		c.Status, c.EvidenceID, c.Reason = contract.StatusObserved, p.Capabilities.StorageClasses.EvidenceID, ""
		c.Value.Platforms, c.Value.Groups = []contract.Platform{{OS: "linux", Architecture: "amd64"}}, nil
		for _, n := range names {
			c.Value.Groups = append(c.Value.Groups, contract.NodeGroup{OS: "linux", Architecture: "amd64", Zone: n, CPUMillis: 4000, MemoryMiB: 8000})
		}
		p.Coverage[contract.SectionNodePlatforms] = contract.CoverageComplete
	}
}

func enforce(level string) testkit.Mod {
	return func(p *contract.Profile) {
		p.Capabilities.NamespacePolicies.Value = []contract.NamespacePolicy{{Name: "demo", Present: true, PodSecurity: map[string]string{"enforce": level}}}
	}
}

func run(t *testing.T, manifests string, change func(*remediate.Options), mods ...testkit.Mod) *contract.RemediationReport {
	t.Helper()
	target := testkit.Profile(t, mods...)
	opts := assess.Options{Bundle: testkit.Bundle(t, manifests), Targets: []*profile.Loaded{target}, Namespace: "demo", Now: testkit.Now}
	r, err := assess.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	o := remediate.Options{Report: r, Target: target.Profile.ProfileID, Bundle: opts.Bundle, Profile: target.Profile, Assess: &opts}
	if change != nil {
		change(&o)
	}
	out, err := remediate.Run(context.Background(), o)
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(contract.KindRemediation, out); err != nil {
		t.Fatal(err)
	}
	for _, s := range out.Suggestions {
		if s.Problem == "" || s.Rationale == "" || s.Expected == "" || len(s.Preconditions) == 0 || len(s.Unsupported) == 0 {
			t.Errorf("a suggestion without an explanation: %+v", s)
		}
	}
	return out
}

func patches(r *contract.RemediationReport, rule string) string {
	var out []string
	for _, s := range r.Suggestions {
		if s.RuleID != rule {
			continue
		}
		for _, op := range s.Changes[0].Patch {
			v, _ := json.Marshal(op.Value)
			out = append(out, op.Op+" "+op.From+op.Path+" "+string(v))
		}
	}
	return strings.Join(out, "\n")
}

func reason(r *contract.RemediationReport, rule string) string {
	for _, m := range r.Manual {
		if m.RuleID == rule {
			return m.Reason
		}
	}
	return ""
}

func TestSuggestions(t *testing.T) {
	restricted := `{securityContext: {runAsUser: 1}, containers: [{name: a, image: b, securityContext: {capabilities: {add: [NET_BIND_SERVICE]}}}]}`
	cases := []struct {
		name, manifests, rule, patch, manual string
		change                               func(*remediate.Options)
		mods                                 []testkit.Mod
	}{
		{"the default class", claim("ReadWriteOnce"), "KT-STOR-001", `replace /spec/storageClassName "standard"`, "", nil, []testkit.Mod{classes("standard", "fast")}},
		{"a shared volume is not mapped by itself", claim("ReadWriteMany"), "KT-STOR-001", "", "ReadWriteOnce alone", nil, []testkit.Mod{classes("standard")}},
		{"no default class", claim("ReadWriteOnce"), "KT-STOR-001", "", "no single default", nil, []testkit.Mod{testkit.StorageClasses(contract.StorageClass{Name: "a", Provisioner: "x"})}},
		{"a class that was chosen", claim("ReadWriteMany"), "KT-STOR-001", `replace /spec/storageClassName "fast"`, "", func(o *remediate.Options) { o.StorageClasses = map[string]string{"gp2": "fast"} }, []testkit.Mod{classes("standard", "fast")}},
		{"a chosen class that does not exist either", claim("ReadWriteOnce"), "KT-STOR-001", "", "causes another confirmed problem", func(o *remediate.Options) { o.StorageClasses = map[string]string{"gp2": "none"} }, []testkit.Mod{classes("standard")}},
		{"the only ingress class", ingress(""), "KT-NET-001", `replace /spec/ingressClassName "nginx"`, "", nil, []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "nginx", Controller: "k8s.io/ingress-nginx"})}},
		{"an ingress with settings for its controller", ingress(`, annotations: {alb.ingress.kubernetes.io/scheme: internal}`), "KT-NET-001", "", "Translate them first", nil, []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "nginx", Controller: "k8s.io/ingress-nginx"})}},
		{"two ingress classes", ingress(""), "KT-NET-001", "", "exactly one", nil, []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "a", Controller: "k8s.io/ingress-nginx"}, contract.IngressClass{Name: "b", Controller: "k8s.io/ingress-nginx"})}},
		{"a chosen ingress class", ingress(""), "KT-NET-001", `replace /spec/ingressClassName "b"`, "", func(o *remediate.Options) { o.IngressClasses = map[string]string{"alb": "b"} }, []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "a", Controller: "k8s.io/ingress-nginx"}, contract.IngressClass{Name: "b", Controller: "k8s.io/ingress-nginx"})}},
		{"settings of the restricted level", deployment(restricted), "KT-ADM-001", `add /spec/template/spec/securityContext/runAsNonRoot true
add /spec/template/spec/securityContext/seccompProfile {"type":"RuntimeDefault"}
add /spec/template/spec/containers/0/securityContext/allowPrivilegeEscalation false
add /spec/template/spec/containers/0/securityContext/capabilities {"add":["NET_BIND_SERVICE"],"drop":["ALL"]}`, "", nil, []testkit.Mod{enforce("restricted")}},
		{"no security context yet", deployment(`{containers: [{name: a, image: b}]}`), "KT-ADM-001", `add /spec/template/spec/securityContext {"runAsNonRoot":true,"seccompProfile":{"type":"RuntimeDefault"}}
add /spec/template/spec/containers/0/securityContext {"allowPrivilegeEscalation":false,"capabilities":{"drop":["ALL"]}}`, "", nil, []testkit.Mod{enforce("restricted")}},
		{"a container that contradicts the Pod", deployment(`{securityContext: {runAsNonRoot: true, seccompProfile: {type: RuntimeDefault}}, containers: [{name: a, image: b, securityContext: {runAsNonRoot: false, seccompProfile: {type: Unconfined}, allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}}]}`), "KT-ADM-001", "", "on purpose", nil, []testkit.Mod{enforce("restricted")}},
		{"a container that runs as root", deployment(`{containers: [{name: a, image: b, securityContext: {runAsUser: 0}}]}`), "KT-ADM-001", "", "asks for access", nil, []testkit.Mod{enforce("restricted")}},
		{"access that the Pod asks for", deployment(`{hostNetwork: true, containers: [{name: a, image: b}]}`), "KT-ADM-001", "", "asks for access", nil, []testkit.Mod{enforce("baseline")}},
		{"a renamed zone label", deployment(`{nodeSelector: {failure-domain.beta.kubernetes.io/zone: a}, containers: [{name: a, image: b}]}`), "KT-COMP-005", "move /spec/template/spec/nodeSelector/failure-domain.beta.kubernetes.io~1zone/spec/template/spec/nodeSelector/topology.kubernetes.io~1zone null", "", nil, []testkit.Mod{zones("a")}},
		{"a renamed label with an unknown value", deployment(`{nodeSelector: {beta.kubernetes.io/instance-type: m5.large}, containers: [{name: a, image: b}]}`), "KT-COMP-005", "", "does not settle", nil, []testkit.Mod{zones("a")}},
		{"a zone of the old cluster", deployment(`{nodeSelector: {topology.kubernetes.io/zone: eu-1a}, containers: [{name: a, image: b}]}`), "KT-COMP-005", `remove /spec/template/spec/nodeSelector/topology.kubernetes.io~1zone null`, "", nil, []testkit.Mod{zones("a")}},
		{"a label of the old cluster", deployment(`{nodeSelector: {eks.amazonaws.com/nodegroup: a}, containers: [{name: a, image: b}]}`), "KT-COMP-005", "", "not known", nil, []testkit.Mod{zones("a")}},
		{"an affinity", deployment(`{affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [{key: topology.kubernetes.io/zone, operator: In, values: [eu-1a]}]}]}}}, containers: [{name: a, image: b}]}`), "KT-COMP-005", "", "by hand", nil, []testkit.Mod{zones("a")}},
		{"an annotation for another controller", ingress(`, annotations: {alb.ingress.kubernetes.io/target-type: ip}`), "KT-NET-002", "remove /metadata/annotations/alb.ingress.kubernetes.io~1target-type null", "", nil, []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "alb", Controller: "k8s.io/ingress-nginx"})}},
		{"an annotation that limits access", ingress(`, annotations: {alb.ingress.kubernetes.io/inbound-cidrs: 10.0.0.0/8}`), "KT-NET-002", "", "expose the service", nil, []testkit.Mod{testkit.IngressClasses(contract.IngressClass{Name: "alb", Controller: "k8s.io/ingress-nginx"})}},
		{"a missing object", deployment(`{containers: [{name: a, image: b, envFrom: [{configMapRef: {name: none}}]}]}`), "KT-GRAPH-001", "", "", nil, nil},
		{"an identity", "apiVersion: v1\nkind: ServiceAccount\nmetadata: {name: a, namespace: demo, annotations: {eks.amazonaws.com/role-arn: x}}\n", "KT-ID-001", "", "no mechanical equivalent", nil, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := run(t, c.manifests, c.change, c.mods...)
			if got := patches(r, c.rule); got != c.patch {
				t.Errorf("patch:\nwant %s\ngot  %s", c.patch, got)
			}
			if got := reason(r, c.rule); !strings.Contains(got, c.manual) || c.manual != "" && got == "" {
				t.Errorf("reason: want %q, got %q", c.manual, got)
			}
			if c.patch != "" && (!r.Simulated || r.Suggestions[0].Simulation != remediate.Improves) {
				t.Errorf("the effect is not shown: %+v", r.Suggestions)
			}
		})
	}
}

func TestVersions(t *testing.T) {
	cases := []struct{ name, manifests, rule, patch, manual string }{
		{"a version with the same fields", "apiVersion: batch/v1beta1\nkind: CronJob\nmetadata: {name: a, namespace: demo}\nspec: {schedule: '* * * * *', jobTemplate: {spec: {template: {spec: {restartPolicy: Never, containers: [{name: a, image: b}]}}}}}\n", "KT-API-001", `replace /apiVersion "batch/v1"`, ""},
		{"a deployment without a selector", "apiVersion: extensions/v1beta1\nkind: Deployment\nmetadata: {name: a, namespace: demo}\nspec: {template: {spec: {containers: [{name: a, image: b}]}}}\n", "KT-API-001", "", "Add the selector"},
		{"a deployment with a selector", "apiVersion: apps/v1beta1\nkind: Deployment\nmetadata: {name: a, namespace: demo}\nspec: {selector: {matchLabels: {a: b}}, template: {metadata: {labels: {a: b}}, spec: {containers: [{name: a, image: b}]}}}\n", "KT-API-001", `replace /apiVersion "apps/v1"`, ""},
		{"an ingress", "apiVersion: extensions/v1beta1\nkind: Ingress\nmetadata: {name: a, namespace: demo}\nspec: {backend: {serviceName: d, servicePort: 80}, rules: [{http: {paths: [{path: /, backend: {serviceName: w, servicePort: http}}, {path: /x, pathType: Exact, backend: {serviceName: w, servicePort: 1}}]}}]}\n", "KT-API-001", `replace /apiVersion "networking.k8s.io/v1"
remove /spec/backend null
add /spec/defaultBackend {"service":{"name":"d","port":{"number":80}}}
replace /spec/rules/0/http/paths/0/backend {"service":{"name":"w","port":{"name":"http"}}}
add /spec/rules/0/http/paths/0/pathType "ImplementationSpecific"
replace /spec/rules/0/http/paths/1/backend {"service":{"name":"w","port":{"number":1}}}`, ""},
		{"an ingress with a resource as backend", "apiVersion: networking.k8s.io/v1beta1\nkind: Ingress\nmetadata: {name: a, namespace: demo}\nspec: {rules: [{http: {paths: [{path: /, backend: {resource: {kind: X, name: y}}}]}}]}\n", "KT-API-001", "", "cannot be converted"},
		{"a policy that was removed", "apiVersion: policy/v1beta1\nkind: PodSecurityPolicy\nmetadata: {name: a}\nspec: {}\n", "KT-API-001", "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := run(t, c.manifests, nil)
			if got := patches(r, c.rule); got != c.patch {
				t.Errorf("patch:\nwant %s\ngot  %s\nmanual %+v", c.patch, got, r.Manual)
			}
			if got := reason(r, c.rule); c.patch == "" && (got == "" || !strings.Contains(got, c.manual)) {
				t.Errorf("reason: want %q, got %q", c.manual, got)
			}
		})
	}
}

func TestAnnotations(t *testing.T) {
	service := func(key string) string {
		return "apiVersion: v1\nkind: Service\nmetadata: {name: a, namespace: demo, annotations: {" + key + ": x}}\nspec: {type: LoadBalancer}\n"
	}
	r := run(t, service("service.beta.kubernetes.io/aws-load-balancer-type"), nil, testkit.Cover(contract.SectionControllers, contract.CoverageComplete))
	if patches(r, "KT-NET-002")+reason(r, "KT-NET-002") == "" {
		t.Errorf("the annotation is not mentioned: %+v", r)
	}
	for _, key := range []string{"service.beta.kubernetes.io/aws-load-balancer-internal", "service.beta.kubernetes.io/aws-load-balancer-security-groups", "service.beta.kubernetes.io/azure-load-balancer-internal"} {
		if got := patches(run(t, service(key), nil), "KT-NET-002"); got != "" {
			t.Errorf("%s limits access and must not be removed by itself: %s", key, got)
		}
	}
}

func TestWithoutManifests(t *testing.T) {
	alone := func(o *remediate.Options) { o.Bundle, o.Assess, o.Profile = nil, nil, nil }
	r := run(t, claim("ReadWriteOnce"), alone, classes("standard"))
	if len(r.Suggestions) != 0 || !strings.Contains(reason(r, "KT-STOR-001"), "--map-storage-class gp2=NAME") {
		t.Errorf("got %+v", r)
	}
	r = run(t, claim("ReadWriteOnce"), func(o *remediate.Options) { alone(o); o.StorageClasses = map[string]string{"gp2": "standard"} }, classes("standard"))
	if len(r.Suggestions) != 1 || r.Simulated || r.Suggestions[0].Simulation != remediate.NotSimulated || !strings.Contains(strings.Join(r.Limitations, " "), "effect was not calculated") {
		t.Errorf("got %+v", r)
	}
	r = run(t, claim("ReadWriteOnce"), func(o *remediate.Options) { o.Bundle, o.Assess = nil, nil }, classes("standard"))
	if !strings.Contains(reason(r, "KT-STOR-001"), "Supply the manifests") {
		t.Errorf("got %+v", r.Manual)
	}
}

func TestFormats(t *testing.T) {
	r := run(t, claim("ReadWriteOnce"), nil, classes("standard"))
	raw, err := remediate.Render(r, "changes")
	if err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	set, err := simulate.Decode(body)
	if err != nil || len(set.Changes) != 1 {
		t.Fatalf("the change set is not accepted by simulate: %v", err)
	}
	var k struct {
		Kind    string `yaml:"kind"`
		Patches []struct {
			Target map[string]string `yaml:"target"`
			Patch  string            `yaml:"patch"`
		} `yaml:"patches"`
	}
	if raw, err = remediate.Render(r, "kustomize"); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &k); err != nil || k.Kind != "Kustomization" || len(k.Patches) != 1 || k.Patches[0].Target["name"] != "data" || !strings.Contains(k.Patches[0].Patch, "storageClassName") {
		t.Errorf("got %s, %v", raw, err)
	}
	var v struct {
		Data map[string]string `yaml:"data"`
	}
	if raw, err = remediate.Render(r, "velero"); err != nil {
		t.Fatal(err)
	}
	if err := yaml.Unmarshal(raw, &v); err != nil || v.Data["gp2"] != "standard" {
		t.Errorf("got %s, %v", raw, err)
	}
	for _, format := range []string{"json", "patch"} {
		if raw, err := remediate.Render(r, format); err != nil || !json.Valid(raw) {
			t.Errorf("%s: %s, %v", format, raw, err)
		}
	}
	if raw, err := remediate.Render(r, "text"); raw != nil || err != nil {
		t.Errorf("text is written by the report package: %s, %v", raw, err)
	}
}

func TestHarmfulChangesAreDroppedInLargeSets(t *testing.T) {
	missing := testkit.StorageClasses(contract.StorageClass{Name: "gp3", Provisioner: "ebs.csi.aws.com", Default: true})
	mapped := func(o *remediate.Options) { o.StorageClasses = map[string]string{"gp2": "gp3"} }
	for _, n := range []int{3, 26} {
		var all strings.Builder
		for i := range n {
			all.WriteString("---\n" + strings.Replace(claim("ReadWriteOnce"), "name: data", fmt.Sprintf("name: data-%d", i), 1))
		}
		r := run(t, all.String(), mapped, missing)
		if len(r.Suggestions) != 0 || !strings.Contains(reason(r, "KT-STOR-001"), "causes another confirmed problem") || r.After != nil {
			t.Errorf("%d claims: %d suggestions kept, %q, after %v", n, len(r.Suggestions), reason(r, "KT-STOR-001"), r.After)
		}
	}
}

func TestEffectCoversOnlyKeptSuggestions(t *testing.T) {
	r := run(t, claim("ReadWriteOnce")+"---\n"+ingress(""), func(o *remediate.Options) { o.StorageClasses = map[string]string{"gp2": "gp3"} },
		testkit.StorageClasses(contract.StorageClass{Name: "gp3", Provisioner: "ebs.csi.aws.com", Default: true}), testkit.IngressClasses(contract.IngressClass{Name: "nginx", Controller: "k8s.io/ingress-nginx"}))
	if len(r.Suggestions) != 1 || r.Suggestions[0].RuleID != "KT-NET-001" {
		t.Fatalf("suggestions %+v", r.Suggestions)
	}
	opts := assess.Options{Bundle: testkit.Bundle(t, claim("ReadWriteOnce")+"---\n"+ingress("")), Namespace: "demo", Now: testkit.Now, Targets: []*profile.Loaded{testkit.Profile(t, testkit.StorageClasses(contract.StorageClass{Name: "gp3", Provisioner: "ebs.csi.aws.com", Default: true}), testkit.IngressClasses(contract.IngressClass{Name: "nginx", Controller: "k8s.io/ingress-nginx"}))}}
	s, err := simulate.Run(context.Background(), simulate.Options{Assess: opts, Changes: remediate.ChangeSet(r)})
	if err != nil {
		t.Fatal(err)
	}
	if s.Report.After != *r.After {
		t.Errorf("stated %+v, the exported changes give %+v", *r.After, s.Report.After)
	}
}

func TestKustomizePatchesReachTheirObject(t *testing.T) {
	old := "apiVersion: networking.k8s.io/v1beta1\nkind: Ingress\nmetadata: {name: web}\nspec: {ingressClassName: alb, backend: {serviceName: web, servicePort: 80}}\n"
	r := run(t, old, nil, testkit.IngressClasses(contract.IngressClass{Name: "nginx", Controller: "k8s.io/ingress-nginx"}))
	if len(r.Suggestions) < 2 {
		t.Fatalf("the fixture needs two suggestions: %+v", r)
	}
	raw, err := remediate.Render(r, "kustomize")
	if err != nil {
		t.Fatal(err)
	}
	var k struct {
		Patches []struct {
			Target map[string]string `yaml:"target"`
			Patch  string            `yaml:"patch"`
		} `yaml:"patches"`
	}
	if err := yaml.Unmarshal(raw, &k); err != nil {
		t.Fatal(err)
	}
	if len(k.Patches) != 1 || k.Patches[0].Target["namespace"] != "default" || !strings.Contains(k.Patches[0].Patch, "/apiVersion") || !strings.Contains(k.Patches[0].Patch, "nginx") {
		t.Errorf("a change of the version hides the object from later patches:\n%s", raw)
	}
}
