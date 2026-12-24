package acceptance

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/cli"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	classes     = "/apis/storage.k8s.io/v1/storageclasses"
	deployments = "/apis/apps/v1/namespaces/demo/deployments"
	workload    = "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: web}\nspec: {template: {spec: {serviceAccountName: runner, containers: [{name: a, image: i, env: [{name: P, value: canary-value}]}]}}}\n"
)

func snapshot(t *testing.T, s *testkit.Server, extra ...string) (string, result) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "target.json")
	r := run("", append([]string{"snapshot", "--context", "test", "--kubeconfig", s.Kubeconfig(t), "--out", out}, extra...)...)
	return out, r
}

func collected(t *testing.T, s *testkit.Server) string {
	t.Helper()
	out, r := snapshot(t, s)
	if r.code != cli.ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	return out
}

func methods(s *testkit.Server) map[string]int {
	out := map[string]int{}
	for _, r := range s.Requests() {
		out[r.Method]++
	}
	return out
}

func TestAT06ExactKind(t *testing.T) {
	r := assess(t, "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: a}\nspec: {template: {spec: {containers: [{name: a, image: i}]}}}\n---\napiVersion: apps/v1beta1\nkind: Deployment\nmetadata: {name: b}\n", collected(t, testkit.NewServer(t)))
	verdicts := map[string]string{}
	for _, f := range testkit.Findings(r, "KT-API-001") {
		verdicts[f.Resource.Name] = string(f.Outcome)
	}
	if verdicts["a"] != "pass" || verdicts["b"] != "fail" {
		t.Errorf("verdicts: %v", verdicts)
	}
}

func TestAT07PartialDiscovery(t *testing.T) {
	s := testkit.NewServer(t)
	s.Discovery(map[string][]string{"v1": {"Service"}, "apps/v1": {"Deployment"}, "metrics.example.test/v1": {"Metric"}})
	s.Handle("/apis/metrics.example.test/v1", testkit.Status(503, "ServiceUnavailable", "canary"))
	r := assess(t, "apiVersion: metrics.example.test/v1\nkind: Metric\nmetadata: {name: a}\n---\napiVersion: absent.example.test/v1\nkind: Other\nmetadata: {name: b}\n", collected(t, s))
	verdicts := map[string]contract.Outcome{}
	for _, f := range testkit.Findings(r, "KT-API-002") {
		verdicts[f.Resource.Name] = f.Outcome
	}
	if verdicts["a"] != contract.OutcomeUnknown || verdicts["b"] != contract.OutcomeFail {
		t.Errorf("verdicts: %v", verdicts)
	}
}

func TestAT08And09And10StorageInventory(t *testing.T) {
	interrupted := func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("continue") != "" {
			testkit.Status(410, "Expired", "canary")(w, r)
			return
		}
		testkit.JSON(200, map[string]any{"kind": "StorageClassList", "metadata": map[string]any{"continue": "next"}, "items": []any{testkit.Named("other", map[string]any{"provisioner": "x.example/csi"})}})(w, r)
	}
	for name, c := range map[string]struct {
		handler http.HandlerFunc
		want    string
		gap     string
	}{
		"forbidden":      {testkit.Forbidden(), "unknown/warning", "forbidden"},
		"complete empty": {testkit.List(), "fail/blocker", ""},
		"interrupted":    {interrupted, "unknown/warning", "partial"},
	} {
		s := testkit.NewServer(t)
		s.Handle(classes, c.handler)
		f := expect(t, assess(t, claim(", storageClassName: gp3"), collected(t, s)), "KT-STOR-001", c.want)
		if !strings.Contains(strings.Join(f.MissingEvidence, " "), c.gap) {
			t.Errorf("%s: missing evidence %v", name, f.MissingEvidence)
		}
	}
}

func TestAT30And31OnlyReadsWithoutConfirmation(t *testing.T) {
	s := testkit.NewServer(t)
	s.Handle("/api/v1/namespaces/demo", testkit.JSON(200, testkit.Named("demo", map[string]any{"kind": "Namespace"})))
	if _, r := snapshot(t, s, "--namespace", "demo", "--include-nodes", "--include-quotas"); r.code != cli.ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	before := len(s.Requests())
	r := run(workload, "validate", "--context", "test", "--confirm-context", "test", "--namespace", "demo", "--input", "-", "--kubeconfig", s.Kubeconfig(t))
	if r.code != cli.ExitInvalid || len(s.Requests()) != before {
		t.Errorf("validate without --server-dry-run: exit %d, %d requests", r.code, len(s.Requests())-before)
	}
	r = run(workload, "validate", "--server-dry-run", "--context", "test", "--confirm-context", "wrong", "--namespace", "demo", "--input", "-", "--kubeconfig", s.Kubeconfig(t))
	if r.code != cli.ExitInvalid || len(s.Requests()) != before {
		t.Errorf("validate with another context name: exit %d, %d requests", r.code, len(s.Requests())-before)
	}
	if m := methods(s); len(m) != 1 || m["GET"] == 0 {
		t.Errorf("methods: %v", m)
	}
}

func validate(t *testing.T, handler http.HandlerFunc) (*testkit.Server, result, contract.ValidationReport) {
	t.Helper()
	s := testkit.NewServer(t)
	s.Handle("GET /api/v1/namespaces/demo", testkit.JSON(200, testkit.Named("demo", map[string]any{"kind": "Namespace"})))
	s.Handle("POST "+deployments, handler)
	r := run(workload, "validate", "--server-dry-run", "--context", "test", "--confirm-context", "test", "--namespace", "demo", "--input", "-", "--kubeconfig", s.Kubeconfig(t), "--output", "json")
	var out contract.ValidationReport
	unmarshal(t, r.stdout, &out)
	if strings.Contains(r.all(), "canary") {
		t.Error("a value leaked")
	}
	return s, r, out
}

func TestAT32And34AcceptedDryRun(t *testing.T) {
	s, r, report := validate(t, testkit.JSON(201, map[string]any{"kind": "Deployment"}))
	if r.code != cli.ExitOK || report.Results[0].Outcome != contract.DryRunAccepted {
		t.Fatalf("exit %d, %+v", r.code, report.Results)
	}
	for _, request := range s.Requests() {
		if request.Method != "GET" && (request.Method != "POST" || request.Query.Get("dryRun") != "All" || request.Path != deployments) {
			t.Errorf("%s %s %v", request.Method, request.Path, request.Query)
		}
	}
	if methods(s)["POST"] != 1 {
		t.Errorf("methods: %v", methods(s))
	}
	contains(t, strings.Join(report.Results[0].Limitations, " "), "ServiceAccount/demo/runner", "none were created")
}

func TestAT33DeniedDryRun(t *testing.T) {
	for _, h := range []http.HandlerFunc{
		testkit.Status(403, "Forbidden", `admission webhook "x.example" denied the request: canary`),
		testkit.Status(403, "Forbidden", `deployments "web" is forbidden: violates PodSecurity "restricted:latest": canary`),
	} {
		s, r, report := validate(t, h)
		if r.code != cli.ExitPolicy || report.Results[0].Outcome != contract.DryRunDenied {
			t.Errorf("exit %d, %+v", r.code, report.Results)
		}
		if m := methods(s); m["POST"] != 1 || len(m) != 2 {
			t.Errorf("a fallback was attempted: %v", m)
		}
	}
}

func TestAT35ServerTextStaysOut(t *testing.T) {
	s := testkit.NewServer(t)
	s.Handle(classes, testkit.Forbidden())
	s.Handle("/apis/networking.k8s.io/v1/ingressclasses", testkit.Status(500, "InternalError", "canary-server-text"))
	out, r := snapshot(t, s, "--verbose")
	text := string(mustRead(t, out)) + r.all()
	for _, leak := range []string{"canary", s.Listener.Addr().String()} {
		if strings.Contains(text, leak) {
			t.Errorf("%q leaked", leak)
		}
	}
	if !json.Valid(mustRead(t, out)) {
		t.Error("the profile is not valid JSON")
	}
}

func TestAT39Cancellation(t *testing.T) {
	s := testkit.NewServer(t)
	s.Handle(classes, func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(10 * time.Second):
		}
	})
	started := time.Now()
	out, r := snapshot(t, s, "--timeout", "200ms")
	if r.code != cli.ExitOperational || time.Since(started) > 5*time.Second {
		t.Errorf("deadline: exit %d after %s: %s", r.code, time.Since(started), r.stderr)
	}
	_ = out
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	r = runWith(ctx, "", "snapshot", "--context", "test", "--kubeconfig", s.Kubeconfig(t))
	if r.code != cli.ExitOperational {
		t.Errorf("cancelled: exit %d", r.code)
	}
}

func TestSnapshotNeedsAnExplicitContext(t *testing.T) {
	s := testkit.NewServer(t)
	r := run("", "snapshot", "--kubeconfig", s.Kubeconfig(t))
	if r.code != cli.ExitInvalid || len(s.Requests()) != 0 {
		t.Errorf("exit %d with %d requests", r.code, len(s.Requests()))
	}
}

func TestSnapshotExitCodes(t *testing.T) {
	s := testkit.NewServer(t)
	s.Handle(classes, testkit.Forbidden())
	if _, r := snapshot(t, s); r.code != cli.ExitOK {
		t.Errorf("optional gap: exit %d", r.code)
	}
	if _, r := snapshot(t, s, "--require", "storageClasses"); r.code != cli.ExitOperational {
		t.Errorf("required gap: exit %d", r.code)
	}
	for i, code := range []int{401, 403, 500} {
		s.Handle("/version", testkit.Status(code, "x", "canary"))
		if _, r := snapshot(t, s); r.code != cli.ExitOperational || strings.Contains(r.all(), "canary") {
			t.Errorf("%s: exit %d", fmt.Sprint(i, code), r.code)
		}
	}
}
