package integration

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/cli"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type live struct {
	state, target, context string
}

func setup(t *testing.T) live {
	t.Helper()
	l := live{state: os.Getenv("KUBETRAVERSE_IT_STATE"), target: os.Getenv("KUBETRAVERSE_IT_TARGET")}
	l.context = map[string]string{"kind": "kind-kubetraverse-it", "k3s": "k3d-kubetraverse-it", "k0s": "k0s-kubetraverse-it"}[l.target]
	if l.state == "" || l.context == "" {
		t.Skip("start a disposable cluster with integration/cluster.sh")
	}
	if nodes := l.kubectl(t, "get", "nodes", "-o", "name"); !strings.Contains(nodes, "kubetraverse-it") {
		t.Fatal("this is not the disposable test cluster")
	}
	return l
}

func (l live) config(role string) string {
	name := l.target
	if role != "" {
		name += "-" + role
	}
	return filepath.Join(l.state, name+".kubeconfig")
}

func (l live) kubectl(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.CommandContext(t.Context(), "kubectl", append([]string{"--kubeconfig", l.config(""), "--context", l.context}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("kubectl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

func run(t *testing.T, args ...string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	code := (&cli.App{Stdin: strings.NewReader(""), Stdout: &stdout, Stderr: &stderr}).Run(context.Background(), args)
	if strings.Contains(stdout.String()+stderr.String(), "canary") {
		t.Errorf("%s: a value from the input or the server was printed", args[0])
	}
	if stderr.Len() > 0 {
		t.Logf("%s: %s", args[0], strings.TrimSpace(stderr.String()))
	}
	return code, stdout.String()
}

func fixture(name string) string { return testkit.Path("testdata", "fixtures", name, "manifests") }

func (l live) snapshot(t *testing.T, role string, extra ...string) (string, contract.Profile) {
	t.Helper()
	path := filepath.Join(t.TempDir(), l.target+".json")
	code, _ := run(t, append([]string{"snapshot", "--context", l.context, "--kubeconfig", l.config(role), "--out", path}, extra...)...)
	if code != cli.ExitOK {
		t.Fatalf("snapshot returned exit %d", code)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var p contract.Profile
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return path, p
}

func assess(t *testing.T, name, target string) *contract.Report {
	t.Helper()
	return assessPath(t, fixture(name), target)
}

func assessPath(t *testing.T, input, target string) *contract.Report {
	t.Helper()
	_, out := run(t, "assess", "--input", input, "--target", target, "--output", "json", "--fail-on", "never")
	var r contract.Report
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatal(err)
	}
	return &r
}

func TestLeastPrivilegeSnapshot(t *testing.T) {
	l := setup(t)
	path, p := l.snapshot(t, "snapshot", "--namespace", "demo", "--include-nodes", "--include-quotas", "--include-controllers")
	for s, c := range p.Coverage {
		if !c.Conclusive() {
			t.Errorf("%s is %s", s, c)
		}
	}
	if p.Capabilities.NamespacePolicies.Value[0].PodSecurity["enforce"] != "restricted" {
		t.Errorf("namespace policy: %+v", p.Capabilities.NamespacePolicies.Value)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, private := range []string{"kubetraverse-it", "127.0.0.1", "0.0.0.0", "eyJ"} {
		if bytes.Contains(raw, []byte(private)) {
			t.Errorf("the profile contains %q", private)
		}
	}
	t.Logf("%d requests, %d retries, %d ms", p.Collection.Requests, p.Collection.Retries, p.Collection.DurationMillis)
}

func TestCredentialWithoutPermissions(t *testing.T) {
	l := setup(t)
	path, p := l.snapshot(t, "none", "--namespace", "demo")
	for _, s := range []contract.Section{contract.SectionStorageClasses, contract.SectionIngressClasses, contract.SectionNamespacePolicies} {
		if p.Coverage[s] != contract.CoverageForbidden {
			t.Errorf("%s is %s", s, p.Coverage[s])
		}
	}
	r := assess(t, "partial-access", path)
	for _, rule := range []string{"KT-STOR-001", "KT-NET-001"} {
		if f := testkit.One(t, r, rule); f.Outcome != contract.OutcomeUnknown {
			t.Errorf("%s is %s without evidence", rule, f.Outcome)
		}
	}
}

func TestIngressDifference(t *testing.T) {
	l := setup(t)
	path, _ := l.snapshot(t, "snapshot")
	want := map[string]string{"kind": "fail/blocker", "k3s": "pass", "k0s": "fail/blocker"}[l.target]
	if got := testkit.Verdict(testkit.One(t, assess(t, "ingress", path), "KT-NET-001")); got != want {
		t.Errorf("KT-NET-001 is %s, expected %s", got, want)
	}
	if got := testkit.Verdict(testkit.One(t, assess(t, "stateful", path), "KT-STOR-001")); got != "fail/blocker" {
		t.Errorf("KT-STOR-001 is %s", got)
	}
}

func TestStorageDriverDifference(t *testing.T) {
	l := setup(t)
	volume := testkit.Path("integration", "manifests", "cloud-volume.yaml")
	driver := testkit.Path("integration", "manifests", "cloud-driver.yaml")
	path, _ := l.snapshot(t, "snapshot")
	if got := testkit.Verdict(testkit.One(t, assessPath(t, volume, path), "KT-STOR-008")); got != "fail/blocker" {
		t.Errorf("without the driver KT-STOR-008 is %s", got)
	}
	l.kubectl(t, "create", "-f", driver)
	defer l.kubectl(t, "delete", "-f", driver)
	path, _ = l.snapshot(t, "snapshot")
	if got := testkit.Verdict(testkit.One(t, assessPath(t, volume, path), "KT-STOR-008")); got != "pass" {
		t.Errorf("with the driver KT-STOR-008 is %s", got)
	}
	path, _ = l.snapshot(t, "none")
	if got := testkit.Verdict(testkit.One(t, assessPath(t, volume, path), "KT-STOR-008")); got != "unknown/warning" {
		t.Errorf("without permission KT-STOR-008 is %s", got)
	}
}

func (l live) validate(t *testing.T, role, name string) (int, map[string]contract.ValidationResult, string) {
	t.Helper()
	return l.validatePath(t, role, fixture(name))
}

func (l live) validatePath(t *testing.T, role, input string) (int, map[string]contract.ValidationResult, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "validation.json")
	code, _ := run(t, "validate", "--server-dry-run", "--context", l.context, "--confirm-context", l.context, "--kubeconfig", l.config(role), "--namespace", "demo", "--input", input, "--profile-id", l.target, "--output", "json", "--out", path)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var r contract.ValidationReport
	if err := json.Unmarshal(raw, &r); err != nil {
		t.Fatal(err)
	}
	out := map[string]contract.ValidationResult{}
	for _, item := range r.Results {
		out[item.Resource.Kind] = item
	}
	return code, out, path
}

func (l live) nothingStored(t *testing.T) {
	t.Helper()
	if out := l.kubectl(t, "-n", "demo", "get", "deployments,statefulsets,daemonsets,jobs,cronjobs,services,pods", "-o", "name"); strings.TrimSpace(out) != "" {
		t.Errorf("objects were stored: %s", out)
	}
	if out := l.kubectl(t, "-n", "demo", "get", "configmaps,serviceaccounts", "-o", "name"); strings.Contains(out, "web") {
		t.Errorf("objects were stored: %s", out)
	}
}

func TestDryRunStoresNothing(t *testing.T) {
	l := setup(t)
	code, results, path := l.validate(t, "dry-run", "stateless")
	l.nothingStored(t)
	if code != cli.ExitOK {
		t.Errorf("exit %d", code)
	}
	for _, kind := range []string{"Deployment", "Service", "ConfigMap"} {
		if results[kind].Outcome != contract.DryRunAccepted {
			t.Errorf("%s: %+v", kind, results[kind])
		}
	}
	if results["ServiceAccount"].Outcome != contract.DryRunSkipped || !strings.Contains(strings.Join(results["Deployment"].Limitations, " "), "none were created") {
		t.Errorf("prerequisite handling: %+v", results)
	}
	profile, _ := l.snapshot(t, "snapshot", "--namespace", "demo")
	_, out := run(t, "assess", "--input", fixture("stateless"), "--target", profile, "--validation", path, "--output", "json")
	if !strings.Contains(out, "KT-ADM-002") {
		t.Error("the validation result is missing from the assessment")
	}
}

func TestDryRunKnowsTheDefaults(t *testing.T) {
	l := setup(t)
	code, results, _ := l.validatePath(t, "dry-run", filepath.Join("manifests", "defaults.yaml"))
	l.nothingStored(t)
	if code != cli.ExitOK || len(results) != 7 {
		t.Errorf("exit %d, %d results", code, len(results))
	}
	for kind, r := range results {
		if r.Outcome != contract.DryRunAccepted || r.MutationsUnknown {
			t.Errorf("%s: %+v", kind, r)
		}
		for _, m := range r.Mutations {
			if m.Attribution != "api-default" {
				t.Errorf("%s: %s %s is not known as a default", kind, m.Change, m.Path)
			}
		}
	}
}

func TestDryRunDenial(t *testing.T) {
	l := setup(t)
	code, results, _ := l.validate(t, "dry-run", "restricted-namespace")
	l.nothingStored(t)
	if r := results["Deployment"]; code != cli.ExitPolicy || r.Outcome != contract.DryRunDenied || r.Category != "admission-policy" {
		t.Errorf("exit %d, %+v", code, r)
	}
}

func TestDryRunWithoutPermission(t *testing.T) {
	l := setup(t)
	code, _ := run(t, "validate", "--server-dry-run", "--context", l.context, "--confirm-context", l.context, "--kubeconfig", l.config("none"), "--namespace", "demo", "--input", fixture("stateless"))
	if code != cli.ExitOperational {
		t.Errorf("exit %d", code)
	}
	l.nothingStored(t)
}

func TestDryRunConflict(t *testing.T) {
	l := setup(t)
	l.kubectl(t, "-n", "demo", "create", "configmap", "web-settings")
	defer l.kubectl(t, "-n", "demo", "delete", "configmap", "web-settings")
	code, results, _ := l.validate(t, "dry-run", "stateless")
	if r := results["ConfigMap"]; code != cli.ExitOperational || r.Outcome != contract.DryRunConflict {
		t.Errorf("exit %d, %+v", code, r)
	}
}

func TestControllersAreObservedByImage(t *testing.T) {
	l := setup(t)
	running := map[string]string{"kind": "local-path-provisioner", "k3s": "local-path-provisioner", "k0s": "kube-router"}[l.target]
	_, p := l.snapshot(t, "snapshot", "--include-controllers")
	if got := p.Coverage[contract.SectionControllers]; got != contract.CoverageComplete {
		t.Fatalf("controllers are %s", got)
	}
	ready := map[string]int{}
	for _, c := range p.Capabilities.Controllers.Value {
		ready[c.Name] = c.Ready
	}
	if ready[running] == 0 {
		t.Errorf("%s was not recognised: %v", running, ready)
	}
	if l.target == "k3s" && ready["traefik"] == 0 {
		t.Errorf("the running ingress controller was not recognised: %v", ready)
	}
}

func TestDeadWebhookIsPredicted(t *testing.T) {
	l := setup(t)
	webhook := testkit.Path("integration", "manifests", "dead-webhook.yaml")
	service := testkit.Path("integration", "manifests", "dead-webhook-input.yaml")
	l.kubectl(t, "apply", "-f", webhook)
	t.Cleanup(func() {
		out, err := exec.CommandContext(context.WithoutCancel(t.Context()), "kubectl", "--kubeconfig", l.config(""), "--context", l.context, "delete", "-f", webhook, "--ignore-not-found").CombinedOutput()
		if err != nil {
			t.Errorf("remove the webhook: %v\n%s", err, out)
		}
	})
	path, _ := l.snapshot(t, "snapshot", "--namespace", "demo", "--include-controllers")
	f := testkit.One(t, assessPath(t, service, path), "KT-ADM-006")
	if testkit.Verdict(f) != "fail/blocker" {
		t.Errorf("want a blocker, got %s: %s", testkit.Verdict(f), f.Message)
	}
	out, err := exec.CommandContext(t.Context(), "kubectl", "--kubeconfig", l.config(""), "--context", l.context, "create", "-f", service).CombinedOutput()
	if err == nil {
		l.kubectl(t, "delete", "-f", service)
		t.Fatal("the API server accepted the object, so the prediction is wrong")
	}
	if !strings.Contains(string(out), "failed calling webhook") {
		t.Errorf("the object was rejected for another reason: %s", out)
	}
}
