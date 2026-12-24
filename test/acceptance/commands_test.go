package acceptance

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/cli"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const loadBalancer = `schemaVersion: 0.1.0
kind: CapabilityDeclarations
declarations:
  - id: decl-lb
    capability: loadBalancer
    available: true
    reason: A test Service received an address
    source: Operator note
    declaredAt: "2026-12-20T00:00:00Z"
`

func TestHelpAndUsage(t *testing.T) {
	commands := [][]string{{}, {"assess"}, {"snapshot"}, {"validate"}, {"compare"}, {"diff"}, {"profile"}, {"profile", "validate"}, {"profile", "merge"}, {"profile", "seal"}, {"rules"}, {"rules", "list"}, {"rules", "explain"}, {"version"}}
	for _, c := range commands {
		r := run("", append(append([]string{}, c...), "--help")...)
		if r.code != cli.ExitOK || !strings.Contains(r.stdout, "Usage:") || r.stderr != "" {
			t.Errorf("%v --help: exit %d, stderr %q", c, r.code, r.stderr)
		}
	}
	for _, c := range [][]string{{"profile"}, {"rules"}, {"rules", "explain"}, {"rules", "explain", "KT-NONE-1"}, {"profile", "validate"}, {"compare"}, {"diff", "--before", "x"}, {"rules", "list", "--output", "sarif"}, {"version", "extra"}} {
		if r := run("", c...); r.code != cli.ExitInvalid || r.stdout != "" || !strings.HasPrefix(r.stderr, "error: ") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", c, r.code, r.stdout, r.stderr)
		}
	}
}

func TestVersion(t *testing.T) {
	contains(t, run("", "version").stdout, "0.1.0", "ruleset")
	var v map[string]any
	unmarshal(t, run("", "version", "--output", "json").stdout, &v)
	if len(v) < 4 {
		t.Errorf("version fields: %v", v)
	}
}

func TestRuleCommands(t *testing.T) {
	list := run("", "rules", "list")
	var doc struct {
		Rules []struct {
			ID string `json:"id"`
		} `json:"rules"`
	}
	unmarshal(t, run("", "rules", "list", "--output", "json").stdout, &doc)
	if len(doc.Rules) != len(catalog.All()) {
		t.Errorf("%d rules in JSON", len(doc.Rules))
	}
	for _, r := range catalog.All() {
		contains(t, list.stdout, r.ID)
		contains(t, run("", "rules", "explain", r.ID).stdout, r.ID, r.Title)
		contains(t, run("", "rules", "explain", r.ID, "--output", "markdown").stdout, r.ID)
		if !json.Valid([]byte(run("", "rules", "explain", r.ID, "--output", "json").stdout)) {
			t.Errorf("%s: invalid JSON", r.ID)
		}
	}
}

func TestProfileWorkflow(t *testing.T) {
	base := target(t)
	declarations := write(t, "d.yaml", loadBalancer)
	merged := filepath.Join(t.TempDir(), "merged.json")
	if r := run("", "profile", "merge", "--profile", base, "--declarations", declarations, "--out", merged); r.code != cli.ExitOK || r.stdout != "" {
		t.Fatalf("exit %d: %s", r.code, r.all())
	}
	if info, err := os.Stat(merged); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("mode %v, %v", info.Mode(), err)
	}
	contains(t, run("", "profile", "validate", merged).stdout, "digest verified", "Declarations: 1")
	expect(t, assess(t, service("web", ""), merged), "KT-NET-003", "pass")
	expect(t, assess(t, service("web", ""), base, "--declarations", declarations), "KT-NET-003", "pass")
	if r := run("", "profile", "merge", "--profile", merged, "--declarations", declarations); r.code != cli.ExitInvalid {
		t.Errorf("a duplicate declaration was accepted: exit %d", r.code)
	}

	tampered := write(t, "tampered.json", strings.Replace(string(mustRead(t, base)), "rancher.io/local-path", "other.example/csi", 1))
	for _, args := range [][]string{{"profile", "validate", tampered}, {"assess", "--input", fixture("stateless"), "--target", tampered}} {
		if r := run("", args...); r.code != cli.ExitInvalid || !strings.Contains(r.stderr, "digest") {
			t.Errorf("%s accepted a changed profile: exit %d, %s", args[0], r.code, r.stderr)
		}
	}
	sealed := run("", "profile", "seal", tampered)
	if r := run("", "profile", "validate", write(t, "sealed.json", sealed.stdout)); sealed.code != cli.ExitOK || r.code != cli.ExitOK {
		t.Errorf("seal: exit %d and %d", sealed.code, r.code)
	}
	for name, body := range map[string]string{
		"unknown field": strings.Replace(string(mustRead(t, base)), `"profileId"`, `"surprise":1,"profileId"`, 1),
		"other version": strings.Replace(string(mustRead(t, base)), `"schemaVersion":"0.1.0"`, `"schemaVersion":"9.0.0"`, 1),
		"other kind":    strings.Replace(string(mustRead(t, base)), `"kind":"CapabilityProfile"`, `"kind":"AssessmentReport"`, 1),
		"array":         "[]",
		"empty":         "",
	} {
		if r := run("", "profile", "validate", write(t, "p.json", body)); r.code != cli.ExitInvalid {
			t.Errorf("%s: exit %d", name, r.code)
		}
	}
}

func TestExampleProfiles(t *testing.T) {
	for _, name := range []string{"cloud", "edge"} {
		l, err := profile.Load(t.Context(), testkit.Path("profiles", "examples", name+".json"))
		if err != nil {
			t.Fatal(err)
		}
		if l.Profile.Origin != contract.OriginExample || !l.Verified {
			t.Errorf("%s: origin %s, verified %v", name, l.Profile.Origin, l.Verified)
		}
	}
	if r := run("", "profile", "merge", "--profile", testkit.Path("profiles", "examples", "edge.json"), "--declarations", testkit.Path("profiles", "examples", "declarations.yaml")); r.code != cli.ExitOK {
		t.Errorf("example declarations: exit %d: %s", r.code, r.stderr)
	}
}

func TestCompareProfiles(t *testing.T) {
	kind, k3s := recorded("kind-1.37"), recorded("k3s-1.37")
	for _, format := range []string{"text", "markdown", "json"} {
		r := run("", "compare", "--before", kind, "--after", k3s, "--output", format)
		if r.code != cli.ExitOK {
			t.Fatalf("exit %d: %s", r.code, r.stderr)
		}
		contains(t, r.stdout, "traefik", "standard", "local-path")
	}
	early := run("", "compare", "--before", recorded("k3s-1.37-early"), "--after", k3s)
	contains(t, early.stdout, "partial", "complete")
}

func TestConfiguration(t *testing.T) {
	manifests := write(t, "m.yaml", claim(", storageClassName: gp3"))
	config := func(body string) string {
		return write(t, "config.yaml", "schemaVersion: 0.1.0\nkind: KubeTraverseConfig\n"+body)
	}
	check := func(body string, args ...string) result {
		return run("", append([]string{"assess", "--input", manifests, "--target", target(t), "--config", config(body), "--output", "json"}, args...)...)
	}
	if r := check("failOn: never\nnamespace: demo\nmaxEvidenceAge: 24h\n"); r.code != cli.ExitOK {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	} else if report := decode(t, r); report.Policy.FailOn != "never" || report.Input.DefaultNamespace != "demo" || testkit.One(t, report, "KT-STOR-001").Outcome != contract.OutcomeUnknown {
		t.Errorf("settings were not applied: %+v", report.Policy)
	}
	if r := check("failOn: never\n", "--fail-on", "blocker"); r.code != cli.ExitPolicy {
		t.Errorf("the flag does not override the file: exit %d", r.code)
	}
	suppression := "namespace: demo\nsuppressions:\n  - ruleId: KT-STOR-001\n    resource: {kind: PersistentVolumeClaim, namespace: demo, name: data}\n    reason: Accepted for the demo\n    author: platform\n"
	r := check(suppression)
	if r.code != cli.ExitOK {
		t.Errorf("suppressed: exit %d: %s", r.code, r.stderr)
	}
	if f := testkit.One(t, decode(t, r), "KT-STOR-001"); f.Outcome != contract.OutcomeFail || f.Suppression == nil {
		t.Errorf("a suppressed finding must stay visible: %+v", f)
	}
	if r := check(suppression + "    expires: \"2026-12-24T00:00:00Z\"\n"); r.code != cli.ExitPolicy {
		t.Errorf("expired suppression: exit %d", r.code)
	}
	if r := check("limits: {maxFileBytes: 10}\n"); r.code != cli.ExitInvalid || !strings.Contains(r.stderr, "limit") {
		t.Errorf("limits: exit %d: %s", r.code, r.stderr)
	}
	for _, body := range []string{"unknownField: 1\n", "failOn: sometimes\n", "maxEvidenceAge: -5h\n", "maxEvidenceAge: soon\n", "storageClassMappings: [{from: a, to: b, reason: r}, {from: a, to: c, reason: r}]\n", "suppressions: [{ruleId: KT-STOR-001}]\n"} {
		if r := check(body); r.code != cli.ExitInvalid || r.stdout != "" {
			t.Errorf("%q: exit %d", body, r.code)
		}
	}
}

func TestStorageClassMapping(t *testing.T) {
	config := write(t, "config.yaml", "schemaVersion: 0.1.0\nkind: KubeTraverseConfig\nstorageClassMappings:\n  - {from: gp3, to: local-path, reason: Reviewed for the edge site}\n")
	r := assess(t, claim(", storageClassName: gp3"), target(t), "--config", config)
	f := testkit.One(t, r, "KT-STOR-001")
	if f.Outcome == contract.OutcomePass && !strings.Contains(f.Message, "local-path") {
		t.Errorf("the mapping is not visible: %s", f.Message)
	}
	if f.Severity == contract.SeverityBlocker && f.Outcome == contract.OutcomeFail && !strings.Contains(f.Message+f.Remediation, "local-path") {
		t.Errorf("the mapping was ignored: %s", f.Message)
	}
}

func TestBaseline(t *testing.T) {
	manifests := claim(", storageClassName: gp3")
	base := saved(t, manifests, target(t))
	args := []string{"assess", "--input", "-", "--namespace", "demo", "--target", target(t), "--baseline", base, "--output", "json"}
	if r := run(manifests, args...); r.code != cli.ExitOK {
		t.Errorf("a known blocker failed the run: exit %d: %s", r.code, r.stderr)
	}
	if r := run(manifests+"---\n"+strings.Replace(manifests, "name: data", "name: extra", 1), args...); r.code != cli.ExitPolicy {
		t.Errorf("a new blocker passed: exit %d", r.code)
	}
}

func TestValidationReportFeedsAssessment(t *testing.T) {
	s, r, _ := validate(t, testkit.Status(403, "Forbidden", `admission webhook "x.example" denied the request: canary`))
	_ = s
	path := write(t, "validation.json", r.stdout)
	report := assess(t, workload, target(t), "--validation", path)
	expect(t, report, "KT-ADM-002", "fail/blocker")
	if r := run(workload, "assess", "--input", "-", "--target", target(t), "--validation", write(t, "bad.json", "{}")); r.code != cli.ExitInvalid {
		t.Errorf("invalid validation report: exit %d", r.code)
	}
}

func TestOutputFiles(t *testing.T) {
	dir := t.TempDir()
	for name, out := range map[string]string{"directory": dir, "missing directory": filepath.Join(dir, "no", "r.json")} {
		if r := run("", "assess", "--input", fixture("stateless"), "--target", target(t), "--out", out); r.code != cli.ExitInvalid {
			t.Errorf("%s: exit %d", name, r.code)
		}
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Errorf("left %d files behind, %v", len(entries), err)
	}
}
