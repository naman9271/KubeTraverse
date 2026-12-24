package discovery_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/discovery"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const admissionAPI = "/apis/admissionregistration.k8s.io/v1/"

func object(t *testing.T, body string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(body), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func admissionServer(t *testing.T) *testkit.Server {
	t.Helper()
	s := testkit.NewServer(t)
	s.Discovery(map[string][]string{
		"v1":                              {"Service"},
		"admissionregistration.k8s.io/v1": {"ValidatingWebhookConfiguration", "MutatingWebhookConfiguration", "ValidatingAdmissionPolicy", "ValidatingAdmissionPolicyBinding"},
	})
	s.Handle(admissionAPI+"validatingwebhookconfigurations", testkit.List(object(t, `{"metadata":{"name":"guard"},"webhooks":[
		{"name":"pods.example.io","clientConfig":{"caBundle":"canary","service":{"namespace":"guard","name":"hook"}},"rules":[{"apiGroups":[""],"apiVersions":["v1"],"resources":["pods"],"operations":["CREATE"]}],
		 "namespaceSelector":{"matchLabels":{"team":"a"},"matchExpressions":[{"key":"guard","operator":"NotIn","values":["off"]}]},"matchConditions":[{"name":"c","expression":"canary"}]},
		{"name":"url.example.io","failurePolicy":"Ignore","clientConfig":{"url":"https://canary.example.com"},"rules":[]},
		{"name":"gone.example.io","clientConfig":{"service":{"namespace":"guard","name":"gone"}}},
		{"name":"idle.example.io","clientConfig":{"service":{"namespace":"guard","name":"idle"}}},
		{"name":"odd.example.io","clientConfig":{"service":{"namespace":"..","name":"../../secrets"}}}]}`)))
	s.Handle(admissionAPI+"mutatingwebhookconfigurations", testkit.List(object(t, `{"metadata":{"name":"inject"},"webhooks":[{"name":"side.example.io","clientConfig":{"service":{"namespace":"guard","name":"hook"}}}]}`)))
	s.Handle(admissionAPI+"validatingadmissionpolicies", testkit.List(
		object(t, `{"metadata":{"name":"bound"},"spec":{"failurePolicy":"Fail","validations":[{"expression":"canary"}],"matchConstraints":{"resourceRules":[{"apiGroups":["apps"],"apiVersions":["v1"],"resources":["deployments"],"operations":["CREATE"]}]}}}`),
		object(t, `{"metadata":{"name":"narrow"},"spec":{"matchConstraints":{"resourceRules":[{"apiGroups":["apps"],"apiVersions":["v1"],"resources":["deployments"],"operations":["CREATE"],"resourceNames":["x"]}]}}}`),
		object(t, `{"metadata":{"name":"unbound"},"spec":{}}`)))
	s.Handle(admissionAPI+"validatingadmissionpolicybindings", testkit.List(
		object(t, `{"metadata":{"name":"b"},"spec":{"policyName":"bound","validationActions":["Deny","Audit"]}}`),
		object(t, `{"metadata":{"name":"n"},"spec":{"policyName":"narrow","validationActions":["Warn"],"matchResources":{"namespaceSelector":{"matchLabels":{"a":"b"}}}}}`)))
	s.Handle("/api/v1/namespaces/guard/endpoints/hook", testkit.JSON(200, object(t, `{"kind":"Endpoints","subsets":[{"addresses":[{"ip":"10.0.0.1"}]}]}`)))
	s.Handle("/api/v1/namespaces/guard/endpoints/idle", testkit.JSON(200, object(t, `{"kind":"Endpoints","subsets":[{"notReadyAddresses":[{"ip":"10.0.0.1"}]}]}`)))
	return s
}

func byName(list []contract.AdmissionControl) map[string]contract.AdmissionControl {
	out := map[string]contract.AdmissionControl{}
	for _, c := range list {
		out[c.Name] = c
	}
	return out
}

func TestAdmissionControlsAreReduced(t *testing.T) {
	s := admissionServer(t)
	result, err := collect(t, s, discovery.Options{IncludeControllers: true})
	if err != nil {
		t.Fatal(err)
	}
	p := result.Profile
	got := byName(p.Capabilities.AdmissionPolicies.Value)
	if len(got) != 8 || p.Coverage[contract.SectionAdmissionPolicies] != contract.CoverageComplete {
		t.Fatalf("%d controls, coverage %s: %+v", len(got), p.Coverage[contract.SectionAdmissionPolicies], got)
	}
	pods := got["pods.example.io"]
	if pods.FailurePolicy != "Fail" || !pods.Conditional || pods.Backend != contract.BackendReady || len(pods.NamespaceSelector) != 2 || pods.NamespaceSelector[0].Operator != "NotIn" || pods.Rules[0].Resources[0] != "pods" {
		t.Errorf("webhook: %+v", pods)
	}
	for name, want := range map[string]contract.BackendState{"url.example.io": contract.BackendExternal, "gone.example.io": contract.BackendUnavailable, "idle.example.io": contract.BackendUnavailable, "odd.example.io": contract.BackendUnknown, "side.example.io": contract.BackendReady, "bound": contract.BackendBuiltin} {
		if got[name].Backend != want {
			t.Errorf("%s: backend %q, want %q", name, got[name].Backend, want)
		}
	}
	if got["url.example.io"].FailurePolicy != "Ignore" || got["side.example.io"].Type != contract.AdmissionMutating {
		t.Errorf("%+v", got)
	}
	if b := got["bound"]; b.Conditional || strings.Join(b.Actions, ",") != "Audit,Deny" {
		t.Errorf("bound policy: %+v", b)
	}
	if !got["narrow"].Conditional {
		t.Error("a policy that is bound to some namespaces must be conditional")
	}
	if raw, _ := json.Marshal(p); strings.Contains(string(raw), "canary") {
		t.Errorf("a field outside the allowlist was recorded: %s", raw)
	}
	for _, r := range s.Requests() {
		if strings.Contains(r.Path, "..") || strings.Contains(r.Path, "secrets") {
			t.Errorf("unexpected request %s", r.Path)
		}
	}

	quiet := admissionServer(t)
	result, err = collect(t, quiet, discovery.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if b := byName(result.Profile.Capabilities.AdmissionPolicies.Value)["pods.example.io"].Backend; b != contract.BackendUnknown {
		t.Errorf("a backend that was not read is %q", b)
	}
	for _, r := range quiet.Requests() {
		if strings.Contains(r.Path, "endpoints") {
			t.Errorf("%s was read without --include-controllers", r.Path)
		}
	}
}

func TestIncompleteAdmissionEvidence(t *testing.T) {
	s := admissionServer(t)
	s.Handle(admissionAPI+"validatingwebhookconfigurations", testkit.Forbidden())
	result, _ := collect(t, s, discovery.Options{})
	if c := result.Profile.Coverage[contract.SectionAdmissionPolicies]; c != contract.CoveragePartial {
		t.Errorf("one hidden list: coverage %s", c)
	}
	for _, plural := range []string{"mutatingwebhookconfigurations", "validatingadmissionpolicies", "validatingadmissionpolicybindings"} {
		s.Handle(admissionAPI+plural, testkit.Forbidden())
	}
	result, _ = collect(t, s, discovery.Options{})
	if c := result.Profile.Coverage[contract.SectionAdmissionPolicies]; c != contract.CoverageForbidden {
		t.Errorf("all lists hidden: coverage %s", c)
	}
	s.Handle(admissionAPI+"validatingwebhookconfigurations", testkit.List("text"))
	result, _ = collect(t, s, discovery.Options{})
	if c := result.Profile.Coverage[contract.SectionAdmissionPolicies]; c == contract.CoverageComplete {
		t.Error("a malformed list counts as complete")
	}
}

func TestControllersAreAggregated(t *testing.T) {
	s := testkit.NewServer(t)
	workload := func(image, status, replicas string) map[string]any {
		return object(t, `{"metadata":{"name":"canary","namespace":"canary"},"spec":{`+replicas+`"template":{"spec":{"containers":[{"name":"a","image":"`+image+`"},{"name":"b","image":"canary/app"}]}}},"status":{`+status+`}}`)
	}
	s.Handle("/apis/apps/v1/deployments", testkit.List(workload("traefik:v3", `"readyReplicas":1`, `"replicas":2,`), workload("registry.k8s.io/ingress-nginx/controller:v1", ``, ``), workload("quay.io/jetstack/cert-manager-controller:v1", ``, `"replicas":0,`)))
	s.Handle("/apis/apps/v1/daemonsets", testkit.List(workload("traefik:v3", `"numberReady":3,"desiredNumberScheduled":3`, ``)))
	s.Handle("/apis/apps/v1/statefulsets", testkit.List(workload("quay.io/argoproj/argocd:v3", `"readyReplicas":1`, ``)))
	result, err := collect(t, s, discovery.Options{IncludeControllers: true})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range result.Profile.Capabilities.Controllers.Value {
		raw, _ := json.Marshal(c)
		got = append(got, string(raw))
	}
	want := `{"name":"argo-cd","kind":"StatefulSet","desired":1,"ready":1}{"name":"cert-manager","kind":"Deployment","desired":0,"ready":0}{"name":"ingress-nginx","kind":"Deployment","desired":1,"ready":0}{"name":"traefik","kind":"Deployment","desired":5,"ready":4}`
	if strings.Join(got, "") != want {
		t.Errorf("want %s\ngot  %s", want, strings.Join(got, ""))
	}
	if raw, _ := json.Marshal(result.Profile); strings.Contains(string(raw), "canary") {
		t.Error("names of other workloads were recorded")
	}
	s.Handle("/apis/apps/v1/daemonsets", testkit.Forbidden())
	result, _ = collect(t, s, discovery.Options{IncludeControllers: true})
	if c := result.Profile.Coverage[contract.SectionControllers]; c != contract.CoveragePartial {
		t.Errorf("one hidden kind: coverage %s", c)
	}
}

func TestNodeGroupsAndPriorityClasses(t *testing.T) {
	s := testkit.NewServer(t)
	s.Discovery(map[string][]string{"v1": {"Node"}, "scheduling.k8s.io/v1": {"PriorityClass"}})
	node := func(zone, cpu, memory, taint string) map[string]any {
		return object(t, `{"metadata":{"name":"canary","labels":{"topology.kubernetes.io/zone":"`+zone+`","topology.kubernetes.io/region":"r","team":"canary"}},"spec":{"taints":[`+taint+`]},
			"status":{"nodeInfo":{"operatingSystem":"linux","architecture":"amd64"},"allocatable":{"cpu":"`+cpu+`","memory":"`+memory+`"}}}`)
	}
	pool := `{"key":"pool","value":"db","effect":"NoSchedule"},{"key":"node.kubernetes.io/not-ready","effect":"NoExecute"},{"key":"soft","effect":"PreferNoSchedule"}`
	s.Handle("/api/v1/nodes", testkit.List(node("a", "2", "4Gi", ""), node("a", "2", "4Gi", ""), node("a", "1500m", "8Gi", ""), node("a", "1", "2Gi", ""), node("b", "4", "x", pool)))
	s.Handle("/apis/scheduling.k8s.io/v1/priorityclasses", testkit.List(object(t, `{"metadata":{"name":"high"},"value":10,"globalDefault":true,"description":"canary"}`)))
	result, err := collect(t, s, discovery.Options{IncludeNodes: true})
	if err != nil {
		t.Fatal(err)
	}
	groups := result.Profile.Capabilities.NodePlatforms.Value.Groups
	if len(groups) != 3 || groups[0].Zone != "a" || groups[0].CPUMillis != 2000 || groups[0].MemoryMiB != 4096 || groups[1].CPUMillis != 1500 || groups[1].MemoryMiB != 8192 {
		t.Errorf("groups: %+v", groups)
	}
	if last := groups[len(groups)-1]; last.Zone != "b" || last.Region != "r" || len(last.Taints) != 1 || last.Taints[0].Key != "pool" || last.MemoryMiB != 0 {
		t.Errorf("tainted group: %+v", last)
	}
	if c := result.Profile.Capabilities.PriorityClasses.Value; len(c) != 1 || c[0].Name != "high" || !c[0].Default {
		t.Errorf("priority classes: %+v", c)
	}
	if raw, _ := json.Marshal(result.Profile); strings.Contains(string(raw), "canary") {
		t.Error("node names or other labels were recorded")
	}
}
