package acceptance

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/cli"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const cloudApp = `apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: data, namespace: demo}
spec: {accessModes: [ReadWriteOnce], storageClassName: gp2, resources: {requests: {storage: 1Gi}}}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: web, namespace: demo}
spec: {selector: {matchLabels: {a: b}}, template: {metadata: {labels: {a: b}}, spec: {volumes: [{name: v, persistentVolumeClaim: {claimName: data}}], containers: [{name: a, image: "registry.k8s.io/pause:3.10"}]}}}
---
apiVersion: v1
kind: Service
metadata: {name: web, namespace: demo, annotations: {service.beta.kubernetes.io/aws-load-balancer-type: "<script>alert(1)</script>"}}
spec: {selector: {a: b}, ports: [{port: 80}]}
`

const cloudChange = `schemaVersion: "0.1.0"
kind: ChangeSet
changes:
  - id: storage
    reason: local storage
    resource: {kind: PersistentVolumeClaim, namespace: demo, name: data}
    patch: [{op: replace, path: /spec/storageClassName, value: local-path}]
`

func conforms(t *testing.T, kind string, r result, codes ...int) map[string]any {
	t.Helper()
	ok := false
	for _, c := range codes {
		ok = ok || r.code == c
	}
	if !ok {
		t.Fatalf("exit %d, wanted %v: %s", r.code, codes, r.all())
	}
	var body map[string]any
	unmarshal(t, r.stdout, &body)
	if err := schema.Validate(kind, body); err != nil {
		t.Fatal(err)
	}
	return body
}

func reportFile(t *testing.T, manifests, profile string) string {
	t.Helper()
	r := run("", "assess", "--input", manifests, "--target", profile, "--output", "json", "--fail-on", "never")
	if r.code != cli.ExitOK {
		t.Fatal(r.all())
	}
	return write(t, "report.json", r.stdout)
}

func TestStrictModeAgreesInEveryFormat(t *testing.T) {
	unknown := write(t, "a.yaml", claim(", storageClassName: local-path"))
	hidden := target(t, testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden))
	for _, format := range []string{"text", "json", "markdown", "sarif", "html"} {
		standard := run("", "assess", "--input", unknown, "--target", hidden, "--output", format)
		strict := run("", "assess", "--input", unknown, "--target", hidden, "--output", format, "--mode", "strict")
		if standard.code != cli.ExitOK || strict.code != cli.ExitPolicy && strict.code != cli.ExitOperational {
			t.Errorf("%s: standard %d, strict %d\n%s", format, standard.code, strict.code, strict.stderr)
		}
		if standard.stdout == strict.stdout {
			t.Errorf("%s: the mode is not visible in the output", format)
		}
	}
	text := run("", "assess", "--input", unknown, "--target", hidden)
	contains(t, strings.ToLower(text.all()), "unknown")
	if bad := run("", "assess", "--input", unknown, "--target", hidden, "--mode", "loose"); bad.code != cli.ExitInvalid {
		t.Errorf("an unknown mode gives exit %d", bad.code)
	}
}

func TestSimulateAndRemediate(t *testing.T) {
	app, profile, change := write(t, "app.yaml", cloudApp), target(t), write(t, "change.yaml", cloudChange)
	before := run("", "assess", "--input", app, "--target", profile)
	if before.code != cli.ExitPolicy {
		t.Fatal(before.all())
	}
	args := []string{"simulate", "--input", app, "--target", profile, "--patch", change}
	body := conforms(t, contract.KindSimulation, run("", append(args, "--output", "json")...), cli.ExitOK)
	if body["simulated"] != true || len(body["resolved"].([]any)) == 0 {
		t.Errorf("%v", body["resolved"])
	}
	contains(t, run("", args...).stdout, "KT-STOR-001", "assumption")
	if bad := run("", "simulate", "--input", app, "--target", profile, "--patch", write(t, "x.yaml", "kind: ChangeSet\n")); bad.code != cli.ExitInvalid {
		t.Errorf("an invalid change set gives exit %d", bad.code)
	}
	if bad := run("", "simulate", "--input", app); bad.code != cli.ExitInvalid {
		t.Errorf("missing flags give exit %d", bad.code)
	}

	saved := reportFile(t, app, profile)
	full := []string{"remediate", "--report", saved, "--input", app, "--target", profile}
	conforms(t, contract.KindRemediation, run("", append(full, "--format", "json")...), cli.ExitOK)
	for format, part := range map[string]string{"text": "Nothing was applied", "patch": "local-path", "kustomize": "patches:", "velero": "gp2: local-path", "changes": `"kind": "ChangeSet"`} {
		r := run("", append(full, "--format", format)...)
		if r.code != cli.ExitOK {
			t.Errorf("%s: %s", format, r.all())
		}
		contains(t, r.stdout, part)
	}
	changes := run("", append(full, "--format", "changes")...)
	after := run("", "simulate", "--input", app, "--target", profile, "--patch", write(t, "own.yaml", changes.stdout))
	if after.code != cli.ExitOK {
		t.Errorf("the suggested change set does not solve the blocker: %s", after.all())
	}
	mapped := run("", "remediate", "--report", saved, "--map-storage-class", "gp2=other", "--format", "patch")
	contains(t, mapped.stdout, "other")
	for name, bad := range map[string][]string{
		"another profile":    {"remediate", "--report", saved, "--input", app, "--target", target(t, testkit.ID("other"))},
		"other manifests":    {"remediate", "--report", saved, "--input", write(t, "b.yaml", claim("")), "--target", profile},
		"no target":          {"remediate", "--report", saved, "--input", app},
		"an unknown format":  {"remediate", "--report", saved, "--format", "shell"},
		"a bad mapping":      {"remediate", "--report", saved, "--map-storage-class", "gp2"},
		"a repeated mapping": {"remediate", "--report", saved, "--map-storage-class", "a=b", "--map-storage-class", "a=c"},
		"no report":          {"remediate"},
		"a wrong report":     {"remediate", "--report", profile},
	} {
		if r := run("", bad...); r.code != cli.ExitInvalid || r.stdout != "" {
			t.Errorf("%s: exit %d, %s", name, r.code, r.all())
		}
	}
}

func TestMatrixKeepsIndependentResults(t *testing.T) {
	app, dir := write(t, "app.yaml", cloudApp), t.TempDir()
	put := func(name, from string) {
		if err := os.WriteFile(filepath.Join(dir, name), mustRead(t, from), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("one.json", target(t, testkit.ID("one")))
	put("two.json", target(t, testkit.ID("two"), testkit.StorageClasses(contract.StorageClass{Name: "gp2", Provisioner: "rancher.io/local-path", Default: true})))
	good := conforms(t, contract.KindMatrix, run("", "matrix", app, "--targets", dir, "--output", "json"), cli.ExitPolicy)
	if err := os.WriteFile(filepath.Join(dir, "three.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	all := conforms(t, contract.KindMatrix, run("", "matrix", app, "--targets", dir, "--output", "json"), cli.ExitPolicy)
	if len(all["targets"].([]any)) != 3 || len(good["targets"].([]any)) != 2 {
		t.Errorf("targets %v", all["targets"])
	}
	partial := run("", "matrix", app, "--targets", dir, "--fail-on", "never")
	if partial.code != cli.ExitOperational {
		t.Errorf("a missing target gives exit %d", partial.code)
	}
	contains(t, partial.stdout, "one", "two", "three.json", "NOT ASSESSED")
	contains(t, run("", "matrix", app, "--targets", dir, "--output", "markdown").stdout, "| one |")
	page := run("", "matrix", app, "--targets", dir, "--output", "html").stdout
	contains(t, page, "three.json", "Requirements")
	for name, bad := range map[string][]string{
		"no target":          {"matrix", app},
		"an empty directory": {"matrix", app, "--targets", t.TempDir()},
		"no directory":       {"matrix", app, "--targets", app},
	} {
		if r := run("", bad...); r.code != cli.ExitInvalid {
			t.Errorf("%s: exit %d, %s", name, r.code, r.all())
		}
	}
	if r := run("", "matrix", app, "--target", write(t, "x.json", "{}")); r.code != cli.ExitOperational {
		t.Errorf("no available target gives exit %d", r.code)
	}
}

func TestHTMLReportIsInert(t *testing.T) {
	app := write(t, "app.yaml", strings.ReplaceAll(cloudApp, "name: v", `name: "<img src=x onerror=alert(1)>"`)+`---
apiVersion: example.io/v1
kind: Widget
metadata: {name: widget, namespace: demo, annotations: {eks.amazonaws.com/role-arn: "<script>alert(2)</script>"}}
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: hostile, namespace: demo}
spec: {accessModes: [ReadWriteOnce], storageClassName: "\"><script src=https://evil.example.com/x.js></script>", resources: {requests: {storage: 1Gi}}}
`)
	r := run("", "assess", "--input", app, "--target", target(t), "--output", "html")
	if r.code != cli.ExitPolicy {
		t.Fatal(r.all())
	}
	page := strings.ToLower(r.stdout)
	contains(t, page, "<!doctype html>", "default-src 'none'", "&lt;script", "<svg", "suggested changes", "preparation plan")
	if active := regexp.MustCompile(`<[a-z][^>]*\s(src|href|srcset|style|on[a-z]+)=`).FindString(page); active != "" {
		t.Errorf("the page has an active attribute: %s", active)
	}
	for _, bad := range []string{"<script", "<img", "javascript:", "<link", "<iframe", "@import", "url("} {
		if strings.Contains(page, bad) {
			t.Errorf("the page contains %q", bad)
		}
	}
	if again := run("", "assess", "--input", app, "--target", target(t), "--output", "html"); again.stdout != r.stdout {
		t.Error("the page is not deterministic")
	}
}

func TestImpactGraphAndPlan(t *testing.T) {
	app, profile := write(t, "app.yaml", cloudApp), target(t)
	body := conforms(t, contract.KindImpact, run("", "impact", "--input", app, "--target", profile, "--dependency", "storageclass/gp2", "--output", "json"), cli.ExitOK)
	raw, _ := json.Marshal(body)
	contains(t, string(raw), "web")
	contains(t, run("", "impact", "--input", app).stdout, "gp2")
	if r := run("", "impact", "--input", app, "--dependency", "storageclass/none"); r.code != cli.ExitInvalid && !strings.Contains(r.all(), "none") {
		t.Errorf("an unused dependency: exit %d, %s", r.code, r.all())
	}
	if r := run("", "impact", "--input", app, "--dependency", "gp2"); r.code != cli.ExitInvalid {
		t.Errorf("a dependency without a kind gives exit %d", r.code)
	}
	conforms(t, contract.KindGraph, run("", "graph", "--input", app), cli.ExitOK)
	contains(t, run("", "graph", "--input", app, "--format", "dot").stdout, "digraph", "->")
	if r := run("", "graph", "--input", app, "--format", "png"); r.code != cli.ExitInvalid {
		t.Errorf("an unknown format gives exit %d", r.code)
	}

	dir := filepath.Dir(profile)
	plan := conforms(t, contract.KindPlan, run("", "plan", "--input", app, "--profiles", dir, "--source", "target", "--target", "target", "--output", "json"), cli.ExitOK)
	if len(plan["tasks"].([]any)) < 2 {
		t.Errorf("tasks %v", plan["tasks"])
	}
	for _, format := range []string{"text", "markdown"} {
		contains(t, run("", "plan", "--input", app, "--target", profile, "--output", format).stdout, "gp2")
	}
	if r := run("", "plan", "--input", app, "--target", "nowhere", "--profiles", dir); r.code != cli.ExitInvalid {
		t.Errorf("an unknown name gives exit %d", r.code)
	}
}

func TestScanWithRulePacks(t *testing.T) {
	app := write(t, "app.yaml", cloudApp)
	pack := testkit.Path("examples", "rules")
	plain := conforms(t, contract.KindScan, run("", "scan", app, "--output", "json"), cli.ExitOK)
	if len(plain["providerDependencies"].([]any)) == 0 || len(plain["findings"].([]any)) != 0 {
		t.Errorf("%v", plain)
	}
	with := conforms(t, contract.KindScan, run("", "scan", app, "--rules", pack, "--output", "json"), cli.ExitOK)
	if len(with["findings"].([]any)) == 0 {
		t.Error("the rule pack was not evaluated")
	}
	contains(t, run("", "scan", app, "--rules", pack).stdout, "ORG-IMG-001", "No target was assessed")
	if r := run("", "scan", app, "--rules", pack, "--fail-on", "warning"); r.code != cli.ExitPolicy {
		t.Errorf("a failed custom rule gives exit %d", r.code)
	}
	if r := run("", "scan", app, "--target", target(t)); r.code != cli.ExitPolicy {
		t.Errorf("scan with a target gives exit %d", r.code)
	}
	contains(t, run("", "rules", "validate", pack).stdout, "example-organisation")
	contains(t, run("", "rules", "list", "--rules", pack).stdout, "ORG-STOR-001", "KT-STOR-001")
	contains(t, run("", "rules", "explain", "ORG-STOR-001", "--rules", pack).stdout, "Ask the platform team")
	bad := write(t, "bad.yaml", strings.Replace(string(mustRead(t, filepath.Join(pack, "organisation.yaml"))), "ORG-IMG-001", "KT-STOR-001", 1))
	if r := run("", "rules", "validate", bad); r.code != cli.ExitInvalid {
		t.Errorf("a pack that replaces a built-in rule gives exit %d", r.code)
	}
}

func sign(t *testing.T, path string) (signature, public string) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(mustRead(t, path))
	der, err := ecdsa.SignASN1(rand.Reader, key, sum[:])
	if err != nil {
		t.Fatal(err)
	}
	spki, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return write(t, "p.sig", base64.StdEncoding.EncodeToString(der)), write(t, "p.pub", string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: spki})))
}

func TestPassport(t *testing.T) {
	app, profile := write(t, "app.yaml", cloudApp), target(t)
	made := run("", "passport", "create", "--input", app, "--target", profile, "--subject", "shop")
	conforms(t, contract.KindPassport, made, cli.ExitOK, cli.ExitPolicy)
	path := write(t, "passport.json", made.stdout)
	signature, public := sign(t, path)
	verify := []string{"passport", "verify", path, "--signature", signature, "--public-key", public, "--input", app, "--target", profile}
	conforms(t, contract.KindVerification, run("", append(verify, "--output", "json")...), cli.ExitOK)
	if r := run("", append(verify, "--max-age", "1h")...); r.code != cli.ExitPolicy {
		t.Errorf("old evidence gives exit %d", r.code)
	}
	_, other := sign(t, path)
	if r := run("", "passport", "verify", path, "--signature", signature, "--public-key", other); r.code != cli.ExitPolicy {
		t.Errorf("a wrong key gives exit %d", r.code)
	}
	if r := run("", "passport", "verify", path, "--input", write(t, "b.yaml", claim("")), "--target", profile); r.code != cli.ExitPolicy {
		t.Errorf("other manifests give exit %d: %s", r.code, r.all())
	}
	changed := write(t, "changed.json", strings.Replace(made.stdout, `"subject": "shop"`, `"subject": "bank"`, 1))
	if r := run("", "passport", "verify", changed); r.code == cli.ExitOK {
		t.Errorf("a changed passport is accepted: %s", r.all())
	}
	contains(t, run("", "passport", "inspect", path).stdout, "shop", "target")
	inner := run("", "passport", "inspect", path, "--output", "report")
	conforms(t, contract.KindReport, inner, cli.ExitOK)
	same := conforms(t, contract.KindComparison, run("", "passport", "diff", "--before", path, "--after", path, "--output", "json"), cli.ExitOK)
	if same["kind"] != contract.KindComparison {
		t.Error("no comparison")
	}
	for name, bad := range map[string][]string{
		"a key without a signature":   {"passport", "verify", path, "--public-key", public},
		"input without a target":      {"passport", "verify", path, "--input", app},
		"a negative age":              {"passport", "verify", path, "--max-age", "-1h"},
		"a missing signature file":    {"passport", "verify", path, "--signature", path + ".none", "--public-key", public},
		"a report":                    {"passport", "inspect", profile},
		"a passport without a target": {"passport", "create", "--input", app, "--subject", "x"},
	} {
		if r := run("", bad...); r.code != cli.ExitInvalid {
			t.Errorf("%s: exit %d, %s", name, r.code, r.all())
		}
	}
}

func TestBadge(t *testing.T) {
	saved := reportFile(t, write(t, "app.yaml", cloudApp), target(t))
	r := run("", "badge", "--report", saved)
	if r.code != cli.ExitOK {
		t.Fatal(r.all())
	}
	contains(t, r.stdout, "<svg", "checked for target, 2026-", "blocked", "does not show that the application runs")
	if bad := run("", "badge", "--report", saved, "--target", "none"); bad.code != cli.ExitInvalid {
		t.Errorf("an unknown target gives exit %d", bad.code)
	}
}

func TestMonitor(t *testing.T) {
	app, profile, state := write(t, "app.yaml", cloudApp), target(t), filepath.Join(t.TempDir(), "state.json")
	args := []string{"monitor", "--input", app, "--target", profile, "--state", state}
	first := run("", args...)
	if first.code != cli.ExitPolicy {
		t.Fatal(first.all())
	}
	second := run("", args...)
	contains(t, second.stderr, "Nothing changed")
	if second.code != cli.ExitPolicy || second.stdout != "" {
		t.Errorf("an unchanged failure must stay a failure: %d %s", second.code, second.stdout)
	}
	if err := os.WriteFile(app, []byte(strings.Replace(cloudApp, "gp2", "local-path", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	third := run("", append(args, "--output", "json")...)
	body := conforms(t, contract.KindDrift, third, cli.ExitOK)
	if body["resolved"].(float64) < 1 {
		t.Errorf("%v", body)
	}
	if err := os.WriteFile(state, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, bad := range map[string][]string{
		"a damaged state":     args,
		"no target":           {"monitor", "--input", app, "--state", state},
		"a short interval":    append(append([]string{}, args...), "--interval", "1s"),
		"standard input":      {"monitor", "--input", "-", "--target", profile, "--state", state},
		"offline with a live": {"monitor", "--offline", "--input", app, "--context", "x", "--state", state},
	} {
		if r := run("", bad...); r.code != cli.ExitInvalid {
			t.Errorf("%s: exit %d, %s", name, r.code, r.all())
		}
	}
	_ = os.Remove(state)
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	if r := runWith(ctx, "", append(args, "--interval", "1m", "--fail-on", "never")...); r.code != cli.ExitOK {
		t.Errorf("a stopped repetition gives exit %d: %s", r.code, r.all())
	}
}

func commit(t *testing.T, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false", "-c", "init.defaultBranch=main"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func TestDrift(t *testing.T) {
	profile := target(t)
	good := strings.Replace(cloudApp, "gp2", "local-path", 1)
	before, after := write(t, "a.yaml", good), write(t, "b.yaml", cloudApp)
	inputs := []string{"drift", "--base-input", before, "--head-input", after, "--target", profile}
	body := conforms(t, contract.KindDrift, run("", append(inputs, "--output", "json")...), cli.ExitPolicy)
	if body["newBlockers"].(float64) < 1 {
		t.Errorf("%v", body["newBlockers"])
	}
	contains(t, run("", append(inputs, "--output", "markdown")...).stdout, "KT-STOR-001")
	contains(t, run("", append(inputs, "--output", "html")...).stdout, "Changes since the baseline", "KT-STOR-001")
	if r := run("", "drift", "--base-input", after, "--head-input", after, "--target", profile); r.code != cli.ExitOK {
		t.Errorf("an old blocker fails the drift check: %s", r.all())
	}
	if r := run("", "drift", "--base-input", after, "--head-input", after, "--target", profile, "--also-policy"); r.code != cli.ExitPolicy {
		t.Errorf("--also-policy gives exit %d", r.code)
	}
	lost := run("", "drift", "--base-input", after, "--head-input", after, "--base-target", profile, "--head-target", target(t, testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)), "--output", "json")
	body = conforms(t, contract.KindDrift, lost, cli.ExitOK, cli.ExitPolicy)
	if body["evidenceLost"].(float64) < 1 || body["resolved"].(float64) != 0 {
		t.Errorf("lost evidence counts as resolved: %v", body)
	}

	t.Chdir(t.TempDir())
	commit(t, "init", "-q")
	if err := os.WriteFile("README", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	commit(t, "add", ".")
	commit(t, "commit", "-qm", "empty")
	if err := os.Mkdir("deploy", 0o700); err != nil {
		t.Fatal(err)
	}
	for _, content := range []string{good, cloudApp} {
		if err := os.WriteFile("deploy/app.yaml", []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
		commit(t, "add", ".")
		commit(t, "commit", "-qm", "next")
	}
	revisions := func(extra ...string) result {
		return run("", append([]string{"drift", "--input", "deploy", "--target", profile, "--output", "json"}, extra...)...)
	}
	body = conforms(t, contract.KindDrift, revisions("--base", "HEAD~1", "--head", "HEAD"), cli.ExitPolicy)
	if body["newBlockers"].(float64) < 1 {
		t.Errorf("%v", body)
	}
	conforms(t, contract.KindDrift, revisions("--base", "HEAD~1"), cli.ExitPolicy)
	conforms(t, contract.KindDrift, revisions("--base", "HEAD~2", "--head", "HEAD~1"), cli.ExitOK)
	conforms(t, contract.KindDrift, revisions("--base", "HEAD", "--head", "HEAD~1"), cli.ExitOK)
	for name, bad := range map[string]result{
		"an unknown revision":         revisions("--base", "none"),
		"an option as revision":       revisions("--base=--output=x"),
		"no earlier state":            revisions(),
		"two kinds of earlier states": revisions("--base", "HEAD", "--base-input", before),
	} {
		if bad.code != cli.ExitInvalid {
			t.Errorf("%s: exit %d, %s", name, bad.code, bad.all())
		}
	}
}

func TestExternalActionsNeedConsent(t *testing.T) {
	app := write(t, "app.yaml", cloudApp)
	for name, c := range map[string]struct {
		args []string
		text string
	}{
		"images offline":             {[]string{"images", "--offline", "--input", app, "--allow-registry", "registry.k8s.io"}, "offline"},
		"images without a registry":  {[]string{"images", "--input", app}, "allow-registry"},
		"images with a URL":          {[]string{"images", "--input", app, "--allow-registry", "https://x"}, "host name"},
		"images with a bad ID":       {[]string{"images", "--input", app, "--allow-registry", "x.io", "--id", "A B"}, "--id"},
		"images without images":      {[]string{"images", "--input", write(t, "c.yaml", claim("")), "--allow-registry", "x.io"}, "no container images"},
		"sandbox offline":            {[]string{"sandbox", "test", app, "--offline", "--create-cluster"}, "offline"},
		"sandbox without consent":    {[]string{"sandbox", "test", app}, "--create-cluster"},
		"sandbox with a bad image":   {[]string{"sandbox", "test", app, "--create-cluster", "--node-image", "--x"}, "--node-image"},
		"sandbox with a bad ID":      {[]string{"sandbox", "test", app, "--create-cluster", "--evidence-id", "A B"}, "--evidence-id"},
		"sandbox with a long wait":   {[]string{"sandbox", "test", app, "--create-cluster", "--wait", "2h"}, "--wait"},
		"sandbox with a bad space":   {[]string{"sandbox", "test", app, "--create-cluster", "--namespace", "A B"}, "namespace"},
		"sandbox with nothing to do": {[]string{"sandbox", "test", write(t, "s.yaml", "apiVersion: v1\nkind: Secret\nmetadata: {name: a}\n"), "--create-cluster"}, "no object can be sent"},
	} {
		r := run("", c.args...)
		if r.code != cli.ExitInvalid || !strings.Contains(r.stderr, c.text) {
			t.Errorf("%s: exit %d, %s", name, r.code, r.all())
		}
	}
	private := run("", "images", "--input", write(t, "p.yaml", strings.Replace(cloudApp, "registry.k8s.io/pause:3.10", "localhost:1/app:v1", 1)), "--allow-registry", "localhost:1")
	body := conforms(t, contract.KindExternal, private, cli.ExitOK)
	raw, _ := json.Marshal(body["results"])
	contains(t, string(raw), "private, local or reserved")
}

func TestExceptionsAreVisibleEverywhere(t *testing.T) {
	claims := `apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: one, namespace: demo}
spec: {accessModes: [ReadWriteOnce], storageClassName: gp2, resources: {requests: {storage: 1Gi}}}
---
apiVersion: v1
kind: PersistentVolumeClaim
metadata: {name: two, namespace: demo}
spec: {accessModes: [ReadWriteOnce], storageClassName: gp2, resources: {requests: {storage: 1Gi}}}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: three, namespace: demo}
`
	config := write(t, "config.yaml", `schemaVersion: "0.1.0"
kind: KubeTraverseConfig
exclusions:
  - resource: {kind: PersistentVolumeClaim, namespace: demo, name: one}
    reason: moved by hand
suppressions:
  - ruleId: KT-STOR-001
    resource: {kind: PersistentVolumeClaim, namespace: demo, name: two}
    reason: accepted for now
`)
	app, profile := write(t, "app.yaml", claims), target(t)
	args := []string{"assess", "--input", app, "--target", profile, "--config", config, "--output"}
	for _, format := range []string{"text", "json", "sarif", "markdown", "html"} {
		r := run("", append(args, format)...)
		if r.code != cli.ExitOK {
			t.Fatalf("%s: %s", format, r.all())
		}
		contains(t, r.stdout, "moved by hand", "accepted for now")
	}
	for _, format := range []string{"text", "markdown", "html"} {
		contains(t, run("", "matrix", app, "--target", profile, "--config", config, "--output", format).stdout, "1 suppressed, 1 excluded")
	}
	m := conforms(t, contract.KindMatrix, run("", "matrix", app, "--target", profile, "--config", config, "--output", "json"), cli.ExitOK)
	if m["targets"].([]any)[0].(map[string]any)["withoutFindings"].(float64) != 1 {
		t.Errorf("set-aside objects count as clean: %v", m["targets"])
	}
	report := write(t, "report.json", run("", append(args, "json")...).stdout)
	badge := run("", "badge", "--report", report)
	contains(t, badge.stdout, "1 suppressed, 1 excluded")
	if strings.Contains(badge.stdout, "#1b6b3a") {
		t.Error("the badge is green although a problem was set aside")
	}
	contains(t, run("", "plan", "--input", app, "--target", profile, "--config", config).stdout, "1 suppressed, 1 excluded")
}
