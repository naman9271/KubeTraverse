package acceptance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/cli"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func service(name, extra string) string {
	return "apiVersion: v1\nkind: Service\nmetadata: {name: " + name + extra + "}\nspec: {type: LoadBalancer, ports: [{port: 80}]}\n"
}

func TestAT01MultiDocumentYAMLAndList(t *testing.T) {
	r := assess(t, `apiVersion: v1
kind: List
items:
  - {apiVersion: v1, kind: ConfigMap, metadata: {name: a}}
  - {apiVersion: v1, kind: ConfigMap, metadata: {name: b}}
---
---
apiVersion: v1
kind: ConfigMap
metadata: {name: c}
`, target(t))
	if r.Input.Objects != 3 || r.Input.EmptyDocuments != 1 {
		t.Fatalf("%d objects, %d empty documents", r.Input.Objects, r.Input.EmptyDocuments)
	}
	want := map[string]string{"a": "0:4", "b": "0:5", "c": "2:8"}
	for _, item := range r.Input.Inventory {
		if got := fmt.Sprintf("%d:%d", item.Origin.DocumentIndex, item.Origin.Line); got != want[item.Resource.Name] {
			t.Errorf("%s comes from %s, expected %s", item.Resource.Name, got, want[item.Resource.Name])
		}
	}
}

func TestAT02InvalidYAMLAndDuplicateKeys(t *testing.T) {
	for _, name := range []string{"invalid.yaml", "duplicate-key.yaml"} {
		r := run("", "assess", "--input", filepath.Join(fixture("hostile"), name), "--target", target(t), "--output", "json")
		if r.code != cli.ExitInvalid || r.stdout != "" || !strings.Contains(r.stderr, name+":") {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", name, r.code, r.stdout, r.stderr)
		}
	}
}

func TestAT03DuplicateIdentity(t *testing.T) {
	r := run("", "assess", "--input", filepath.Join(fixture("hostile"), "duplicate-object.yaml"), "--target", target(t))
	if r.code != cli.ExitInvalid || r.stdout != "" {
		t.Fatalf("exit %d, stdout %q", r.code, r.stdout)
	}
	contains(t, r.stderr, "duplicate resource identity ConfigMap/demo/same", "duplicate-object.yaml:1")
}

func TestAT04OmittedNamespace(t *testing.T) {
	r := assess(t, "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n---\napiVersion: v1\nkind: Namespace\nmetadata: {name: b}\n", target(t), "--namespace", "chosen")
	if r.Input.DefaultNamespace != "chosen" {
		t.Errorf("the default is not recorded: %q", r.Input.DefaultNamespace)
	}
	for _, item := range r.Input.Inventory {
		want := map[string]string{"ConfigMap": "chosen", "Namespace": ""}[item.Resource.Kind]
		if item.Resource.Namespace != want {
			t.Errorf("%s has namespace %q", item.Resource.Kind, item.Resource.Namespace)
		}
	}
	bare := run("apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n", "assess", "--input", "-", "--target", target(t), "--output", "json")
	if ns := decode(t, bare).Input.Inventory[0].Resource.Namespace; ns != "" {
		t.Errorf("namespace %q was invented", ns)
	}
}

func TestAT05UnknownCustomScope(t *testing.T) {
	r := assess(t, "apiVersion: x.example.test/v1\nkind: Thing\nmetadata: {name: a}\n", target(t, testkit.FailGroup("x.example.test/v1")))
	item := r.Input.Inventory[0]
	if item.Scope != contract.ScopeUnknown || item.Resource.Namespace != "" {
		t.Errorf("scope %s, namespace %q", item.Scope, item.Resource.Namespace)
	}
}

func TestAT11MissingNamedClass(t *testing.T) {
	r := run("", "assess", "--input", fixture("stateful"), "--target", recorded("k3s-1.37"), "--output", "json")
	if r.code != cli.ExitPolicy {
		t.Fatalf("exit %d", r.code)
	}
	f := expect(t, decode(t, r), "KT-STOR-001", "fail/blocker")
	if strings.Join(f.DependencyPath, " -> ") != "StatefulSet/demo/database -> PVC template/data -> StorageClass/gp3" || f.Remediation == "" || f.Origin == nil || f.Origin.Line == 0 {
		t.Errorf("path %q, remediation %q, origin %+v", f.DependencyPath, f.Remediation, f.Origin)
	}
}

func TestAT12PlannedClass(t *testing.T) {
	f := expect(t, assess(t, claim(", storageClassName: gp3")+"---\napiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: gp3}\nprovisioner: x.example/csi\n", target(t)), "KT-STOR-001", "unknown/information")
	contains(t, f.Message, "planned")
	if len(f.MissingEvidence) == 0 {
		t.Error("runtime availability is not marked as missing evidence")
	}
}

func TestAT13OmittedAndEmptyClass(t *testing.T) {
	withDefault, withoutDefault := target(t), target(t, testkit.StorageClasses(contract.StorageClass{Name: "x", Provisioner: "x.example/csi"}))
	omitted := testkit.One(t, assess(t, claim(""), withoutDefault), "KT-STOR-002")
	empty := testkit.One(t, assess(t, claim(`, storageClassName: ""`), withoutDefault), "KT-STOR-002")
	if omitted.Message == empty.Message || omitted.Outcome != contract.OutcomeFail || empty.Outcome == contract.OutcomeFail {
		t.Errorf("omitted: %s %s\nempty: %s %s", omitted.Outcome, omitted.Message, empty.Outcome, empty.Message)
	}
	expect(t, assess(t, claim(""), withDefault), "KT-STOR-002", "pass")
}

func TestAT14ProvisionerChange(t *testing.T) {
	source := target(t, testkit.ID("source"), testkit.StorageClasses(contract.StorageClass{Name: "local-path", Provisioner: "ebs.csi.aws.com"}))
	f := expect(t, assess(t, claim(", storageClassName: local-path"), target(t), "--source", source), "KT-STOR-003", "fail/warning")
	contains(t, strings.ToLower(f.Message+f.Remediation+strings.Join(f.Limitations, " ")), "data")
}

func TestAT15And16AccessModes(t *testing.T) {
	manifests := claim(", storageClassName: local-path, volumeMode: Block")
	declared := testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "local-path", Available: true, AccessModes: []string{"ReadWriteOnce"}, VolumeModes: []string{"Filesystem"}})
	f := testkit.One(t, assess(t, manifests, target(t, declared)), "KT-STOR-004")
	if f.Outcome != contract.OutcomeFail || !strings.Contains(strings.Join(f.EvidenceIDs, " "), "decl-test") {
		t.Errorf("with evidence: %s, %v", f.Outcome, f.EvidenceIDs)
	}
	f = testkit.One(t, assess(t, manifests, target(t)), "KT-STOR-004")
	if f.Outcome != contract.OutcomeUnknown || len(f.MissingEvidence) == 0 {
		t.Errorf("without evidence: %s, %v", f.Outcome, f.MissingEvidence)
	}
}

func TestAT17And18And41IngressAcrossTargets(t *testing.T) {
	r := run("", "assess", "--input", fixture("ingress"), "--target", recorded("kind-1.37"), "--target", recorded("k3s-1.37"), "--output", "json")
	if r.code != cli.ExitPolicy {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	verdicts := map[string]contract.Finding{}
	for _, f := range testkit.Findings(decode(t, r), "KT-NET-001") {
		verdicts[f.TargetProfile] = f
	}
	if testkit.Verdict(verdicts["kind"]) != "fail/blocker" || testkit.Verdict(verdicts["k3s"]) != "pass" {
		t.Fatalf("kind %s, k3s %s", testkit.Verdict(verdicts["kind"]), testkit.Verdict(verdicts["k3s"]))
	}
	contains(t, strings.ToLower(verdicts["k3s"].Message+strings.Join(verdicts["k3s"].Limitations, " ")), "controller")
}

func TestAT19LoadBalancer(t *testing.T) {
	f := testkit.One(t, assess(t, service("web", ""), target(t)), "KT-NET-003")
	if f.Outcome != contract.OutcomeUnknown || f.Remediation == "" || len(f.MissingEvidence) == 0 {
		t.Errorf("%+v", f)
	}
}

func TestAT20CloudIdentityAnnotation(t *testing.T) {
	for _, format := range []string{"text", "json", "sarif", "markdown"} {
		r := run("", "assess", "--input", fixture("identity"), "--target", recorded("k3s-1.37"), "--output", format, "--include-graph=false")
		if strings.Contains(r.all(), "canary") || strings.Contains(r.all(), "000000000000") {
			t.Errorf("%s output contains the annotation value", format)
		}
		contains(t, r.stdout, "KT-ID-001", "eks.amazonaws.com/role-arn")
	}
}

func TestAT21OptionalReferences(t *testing.T) {
	pod := func(optional string) string {
		return "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: c, image: i, env: [{name: A, valueFrom: {secretKeyRef: {name: s, key: k" + optional + "}}}]}]}\n"
	}
	required := testkit.One(t, assess(t, pod(""), target(t)), "KT-GRAPH-001")
	optional := testkit.One(t, assess(t, pod(", optional: true"), target(t)), "KT-GRAPH-001")
	if required.Severity.Rank() <= optional.Severity.Rank() || required.Outcome == contract.OutcomeFail {
		t.Errorf("required %s, optional %s", testkit.Verdict(required), testkit.Verdict(optional))
	}
}

func TestAT22SharedRootCause(t *testing.T) {
	r := assess(t, strings.Replace(claim(", storageClassName: gp3"), "name: data", "name: a", 1)+"---\n"+strings.Replace(claim(", storageClassName: gp3"), "name: data", "name: b", 1), target(t))
	for _, c := range r.RootCauses {
		if c.Requirement == "StorageClass/gp3" {
			if len(c.ImpactPaths) != 2 {
				t.Errorf("impact paths: %v", c.ImpactPaths)
			}
			return
		}
	}
	t.Errorf("no root cause for the class: %+v", r.RootCauses)
}

func TestAT23Cycle(t *testing.T) {
	cycle := `apiVersion: x.example.test/v1
kind: Thing
metadata: {name: a, ownerReferences: [{apiVersion: x.example.test/v1, kind: Thing, name: b, uid: u}]}
---
apiVersion: x.example.test/v1
kind: Thing
metadata: {name: b, ownerReferences: [{apiVersion: x.example.test/v1, kind: Thing, name: a, uid: u}]}
`
	first := assess(t, cycle, target(t), "--include-graph")
	second := assess(t, cycle, target(t), "--include-graph")
	if first.FindingsDigest != second.FindingsDigest || len(first.Dependencies) != len(second.Dependencies) {
		t.Error("the output is not stable")
	}
}

func TestAT24ConflictingEvidence(t *testing.T) {
	declared := testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "gp3", Available: true})
	r := assess(t, claim(", storageClassName: gp3"), target(t, declared))
	f := testkit.One(t, r, "KT-STOR-001")
	ids := strings.Join(f.EvidenceIDs, " ")
	if f.Outcome != contract.OutcomeUnknown || !strings.Contains(ids, "ev-storage") || !strings.Contains(ids, "decl-test") {
		t.Errorf("%s from %s", f.Outcome, ids)
	}
	if len(testkit.Findings(r, "KT-EVID-002")) == 0 {
		t.Error("the conflict itself is not reported")
	}
}

func TestAT25StaleProfile(t *testing.T) {
	manifests := claim(", storageClassName: gp3")
	expect(t, assess(t, manifests, target(t), "--max-evidence-age", "168h"), "KT-STOR-001", "fail/blocker")
	r := assess(t, manifests, target(t), "--max-evidence-age", "24h")
	if f := testkit.One(t, r, "KT-STOR-001"); f.Outcome != contract.OutcomeUnknown {
		t.Errorf("stale evidence produced %s", f.Outcome)
	}
}

func TestAT26Determinism(t *testing.T) {
	a := "apiVersion: v1\nkind: Service\nmetadata: {name: web}\nspec: {type: LoadBalancer, ports: [{port: 80}]}\n"
	b := claim(", storageClassName: gp3")
	first := assess(t, a+"---\n"+b, target(t))
	second := assess(t, b+"---\n# moved\n"+a, target(t))
	if first.Input.Digest != second.Input.Digest || first.FindingsDigest != second.FindingsDigest {
		t.Error("the order of documents changes the digests")
	}
	for i := range first.Findings {
		if first.Findings[i].ID != second.Findings[i].ID {
			t.Errorf("finding %d has IDs %s and %s", i, first.Findings[i].ID, second.Findings[i].ID)
		}
	}
	args := []string{"assess", "--input", fixture("stateful"), "--target", target(t), "--output", "json"}
	if one, two := run("", args...), run("", args...); one.stdout == "" || one.stdout != two.stdout {
		t.Error("two runs differ")
	}
}

func saved(t *testing.T, manifests, profile string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "report.json")
	if r := run(manifests, "assess", "--input", "-", "--namespace", "demo", "--target", profile, "--output", "json", "--fail-on", "never", "--out", path); r.code != cli.ExitOK || r.stdout != "" {
		t.Fatalf("exit %d: %s", r.code, r.all())
	}
	return path
}

func TestAT27RuleVersionChange(t *testing.T) {
	manifests := claim(", storageClassName: gp3")
	before := saved(t, manifests, target(t))
	raw, err := os.ReadFile(before)
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.ReplaceAll(string(raw), `"ruleVersion": "1"`, `"ruleVersion": "2"`)
	changed = strings.ReplaceAll(changed, `"version": "1"`, `"version": "2"`)
	r := run("", "diff", "--before", before, "--after", write(t, "after.json", changed))
	if r.code != cli.ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	contains(t, r.stdout, "KT-STOR-001 changed from version 1 to 2", "not equivalent")
}

func TestAT28Transitions(t *testing.T) {
	manifests := claim(", storageClassName: gp3")
	missing := saved(t, manifests, target(t))
	fixed := saved(t, manifests, target(t, testkit.StorageClasses(contract.StorageClass{Name: "gp3", Provisioner: "x.example/csi"})))
	unread := saved(t, manifests, target(t, testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden)))
	transition := func(before, after string) string {
		r := run("", "diff", "--before", before, "--after", after, "--output", "json")
		var c contract.ComparisonReport
		unmarshal(t, r.stdout, &c)
		for _, change := range c.FindingChanges {
			if change.RuleID == "KT-STOR-001" {
				return change.Transition
			}
		}
		return ""
	}
	for name, c := range map[string][3]string{
		"fixed":         {missing, fixed, "resolved"},
		"evidence lost": {missing, unread, "evidence_lost"},
		"regression":    {fixed, missing, "new"},
	} {
		if got := transition(c[0], c[1]); got != c[2] {
			t.Errorf("%s: %q, expected %q", name, got, c[2])
		}
	}
	if r := run("", "diff", "--before", fixed, "--after", missing, "--fail-on", "blocker"); r.code != cli.ExitPolicy {
		t.Errorf("a new blocker returned exit %d", r.code)
	}
}

func TestAT29OfflineCommandsRefuseTheNetwork(t *testing.T) {
	kubeconfig := testkit.WriteKubeconfig(t, "http://127.0.0.1:1")
	for _, args := range [][]string{
		{"snapshot", "--context", "test", "--kubeconfig", kubeconfig, "--offline"},
		{"validate", "--server-dry-run", "--context", "test", "--confirm-context", "test", "--namespace", "demo", "--input", "-", "--kubeconfig", kubeconfig, "--offline"},
	} {
		if r := run("", args...); r.code != cli.ExitInvalid || !strings.Contains(r.stderr, "--offline") {
			t.Errorf("%s: exit %d, %s", args[0], r.code, r.stderr)
		}
	}
	t.Setenv("KUBECONFIG", "/nonexistent/canary")
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	if r := run("", "assess", "--input", fixture("stateless"), "--target", recorded("k3s-1.37"), "--offline"); r.code != cli.ExitOK {
		t.Errorf("exit %d: %s", r.code, r.stderr)
	}
}

func TestAT35Canaries(t *testing.T) {
	report := filepath.Join(t.TempDir(), "r.json")
	secrets := filepath.Join(fixture("hostile"), "secrets.yaml")
	for _, format := range []string{"text", "json", "sarif", "markdown"} {
		r := run("", "assess", "--input", secrets, "--target", recorded("kind-1.37"), "--output", format, "--verbose")
		if r.stdout == "" || strings.Contains(r.all(), "canary") {
			t.Errorf("%s: exit %d, a value leaked or nothing was printed", format, r.code)
		}
	}
	run("", "assess", "--input", secrets, "--target", recorded("kind-1.37"), "--output", "json", "--include-graph", "--out", report)
	raw, err := os.ReadFile(report)
	if err != nil || strings.Contains(string(raw), "canary") {
		t.Errorf("report file: %v", err)
	}
	if r := run("", "assess", "--input", filepath.Join(fixture("hostile"), "invalid.yaml"), "--target", recorded("kind-1.37"), "--verbose"); strings.Contains(r.all(), "canary") {
		t.Errorf("parse error repeats input: %s", r.stderr)
	}
}

func TestAT36BoundedInput(t *testing.T) {
	huge := write(t, "huge.yaml", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\ndata: {k: \""+strings.Repeat("x", 11<<20)+"\"}\n")
	for path, want := range map[string]string{
		filepath.Join(fixture("hostile"), "aliases.yaml"): "alias expansion",
		filepath.Join(fixture("hostile"), "deep.json"):    "nesting",
		huge: "limit",
	} {
		started := time.Now()
		r := run("", "assess", "--input", path, "--target", target(t))
		if r.code != cli.ExitInvalid || r.stdout != "" || !strings.Contains(r.stderr, want) || time.Since(started) > 10*time.Second {
			t.Errorf("%s: exit %d after %s: %s", filepath.Base(path), r.code, time.Since(started), r.stderr)
		}
	}
}

func TestAT37RootEscape(t *testing.T) {
	outside := write(t, "outside.yaml", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: canary}\n")
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "inside.yaml"), []byte("apiVersion: v1\nkind: ConfigMap\nmetadata: {name: inside}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for link, to := range map[string]string{"file.yaml": outside, "dir": filepath.Dir(outside), "up.yaml": "../" + filepath.Base(filepath.Dir(outside)) + "/outside.yaml"} {
		if err := os.Symlink(to, filepath.Join(dir, link)); err != nil {
			t.Skip("symbolic links are not available")
		}
	}
	r := run("", "assess", "--input", dir, "--target", target(t), "--output", "json")
	if strings.Contains(r.stdout, "canary") {
		t.Fatal("a link was followed out of the input directory")
	}
	if report := decode(t, r); report.Input.Objects != 1 || len(report.Skipped) == 0 {
		t.Errorf("%d objects, skipped %+v", report.Input.Objects, report.Skipped)
	}
	if r := run("", "assess", "--input", dir, "--target", target(t), "--out", filepath.Join(dir, "file.yaml")); r.code != cli.ExitInvalid {
		t.Errorf("writing through a link returned exit %d", r.code)
	}
	if raw, _ := os.ReadFile(outside); !strings.Contains(string(raw), "canary") {
		t.Error("the link target was overwritten")
	}
}

func TestAT38HostileCharacters(t *testing.T) {
	r := run("", "assess", "--input", filepath.Join(fixture("hostile"), "terminal.yaml"), "--target", target(t))
	if r.code != cli.ExitInvalid || strings.ContainsAny(r.all(), "\x1b\a") {
		t.Errorf("exit %d, output %q", r.code, r.all())
	}
	hostile := "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: data}\nspec: {accessModes: [ReadWriteOnce], storageClassName: \"x\\e[31m\\u202e|<img src=x>\"}\n"
	for _, format := range []string{"text", "markdown", "sarif", "json"} {
		r := run(hostile, "assess", "--input", "-", "--namespace", "demo", "--target", target(t), "--output", format)
		if strings.ContainsAny(r.all(), "\x1b\u202e") || format == "markdown" && strings.Contains(r.stdout, "<img") {
			t.Errorf("%s output carries control characters or HTML: %q", format, r.all())
		}
	}
}

func TestAT40PolicyAndExitCodes(t *testing.T) {
	blocker, unknown, clean := claim(", storageClassName: gp3"), service("web", ""), "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n"
	cases := []struct {
		name, manifests string
		args            []string
		code            int
	}{
		{"clean", clean, nil, cli.ExitOK},
		{"blocker", blocker, nil, cli.ExitPolicy},
		{"blocker, never", blocker, []string{"--fail-on", "never"}, cli.ExitOK},
		{"unknown, report", unknown, nil, cli.ExitOK},
		{"unknown, fail", unknown, []string{"--unknown-policy", "fail"}, cli.ExitPolicy},
		{"clean, unknown fail", clean, []string{"--unknown-policy", "fail"}, cli.ExitOK},
	}
	for _, c := range cases {
		r := run(c.manifests, append([]string{"assess", "--input", "-", "--namespace", "demo", "--target", target(t), "--output", "json"}, c.args...)...)
		if r.code != c.code {
			t.Errorf("%s: exit %d, expected %d: %s", c.name, r.code, c.code, r.stderr)
		}
		if report := decode(t, r); report.Policy.Passed != (c.code == cli.ExitOK) {
			t.Errorf("%s: the report says passed=%v", c.name, report.Policy.Passed)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if r := runWith(ctx, clean, "assess", "--input", "-", "--target", target(t)); r.code != cli.ExitOperational {
		t.Errorf("cancelled: exit %d", r.code)
	}
	for _, args := range [][]string{
		{"assess"}, {"nonsense"}, {"assess", "--input", "-"}, {"assess", "--unknown-flag"}, {"assess", "--input", "-", "--target", target(t), "--output", "xml"},
		{"assess", "--input", "-", "--target", "/nonexistent"}, {"assess", "--input", "-", "--target", target(t), "--fail-on", "sometimes"},
	} {
		if r := run(clean, args...); r.code != cli.ExitInvalid || r.stdout != "" || r.stderr == "" {
			t.Errorf("%v: exit %d, stdout %q", args, r.code, r.stdout)
		}
	}
}

func TestAT43MachineReadableOutput(t *testing.T) {
	for _, name := range []string{"stateless", "stateful", "ingress", "custom-controller", "identity", "restricted-namespace", "partial-access"} {
		decode(t, run("", "assess", "--input", fixture(name), "--target", recorded("kind-1.37"), "--output", "json", "--include-graph"))
		r := run("", "assess", "--input", fixture(name), "--target", recorded("kind-1.37"), "--output", "sarif")
		var log struct {
			Runs []struct {
				Results []struct {
					RuleID    string `json:"ruleId"`
					Locations []struct {
						Physical struct {
							Artifact struct {
								URI string `json:"uri"`
							} `json:"artifactLocation"`
						} `json:"physicalLocation"`
					} `json:"locations"`
				} `json:"results"`
			} `json:"runs"`
		}
		unmarshal(t, r.stdout, &log)
		if len(log.Runs) != 1 {
			t.Fatalf("%s: %d runs", name, len(log.Runs))
		}
		for _, item := range log.Runs[0].Results {
			for _, l := range item.Locations {
				if uri := l.Physical.Artifact.URI; strings.HasPrefix(uri, "/") || strings.Contains(uri, "..") || strings.Contains(uri, testkit.Root()) {
					t.Errorf("%s: %s has location %q", name, item.RuleID, uri)
				}
			}
		}
	}
}
