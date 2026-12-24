package report_test

import (
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var update = flag.Bool("update", false, "rewrite golden files")

const application = `
apiVersion: apps/v1
kind: StatefulSet
metadata: {name: db}
spec:
  serviceName: db
  selector: {matchLabels: {app: db}}
  template:
    metadata: {labels: {app: db}}
    spec: {containers: [{name: db, image: db}]}
  volumeClaimTemplates:
    - metadata: {name: data}
      spec: {accessModes: [ReadWriteOnce], storageClassName: gp3, resources: {requests: {storage: 1Gi}}}
---
apiVersion: v1
kind: Service
metadata: {name: db}
spec: {type: LoadBalancer, selector: {app: db}, ports: [{port: 5432}]}
---
apiVersion: example.test/v1
kind: Widget
metadata: {name: w}
`

func sample(t *testing.T) *contract.Report {
	t.Helper()
	other := testkit.Profile(t, testkit.ID("restricted"), testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden))
	return testkit.Assess(t, application, assess.Options{}, testkit.Profile(t), other)
}

func golden(t *testing.T, name string, got []byte) {
	t.Helper()
	path := testkit.Path("testdata", "golden", name)
	if *update {
		if err := os.WriteFile(path, got, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, want) {
		t.Errorf("%s differs from the golden file; review the change and run go test ./internal/report -update", name)
	}
}

func encode(t *testing.T, v any) []byte {
	t.Helper()
	raw, err := output.JSON(v)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestGolden(t *testing.T) {
	r := sample(t)
	golden(t, "report.txt", report.Text(r, report.TextOptions{}))
	golden(t, "report-verbose.txt", report.Text(r, report.TextOptions{Verbose: true}))
	golden(t, "report.md", report.Markdown(r))
	golden(t, "report.json", encode(t, r))
	golden(t, "report.sarif", encode(t, report.SARIF(r, catalog.All())))
}

func sarifSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(testkit.Read(t, "testdata", "schemas", "sarif-schema-2.1.0.json")))
	if err != nil {
		t.Fatal(err)
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft4)
	if err := c.AddResource("urn:sarif", doc); err != nil {
		t.Fatal(err)
	}
	s, err := c.Compile("urn:sarif")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSARIFMatchesTheOfficialSchema(t *testing.T) {
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(encode(t, report.SARIF(sample(t), catalog.All()))))
	if err != nil {
		t.Fatal(err)
	}
	if err := sarifSchema(t).Validate(doc); err != nil {
		t.Fatal(err)
	}
}

func TestUnknownIsNeverASARIFError(t *testing.T) {
	var log struct {
		Runs []struct {
			Results []struct {
				Kind, Level string
				Properties  struct{ Outcome string }
			}
		}
	}
	if err := json.Unmarshal(encode(t, report.SARIF(sample(t), catalog.All())), &log); err != nil {
		t.Fatal(err)
	}
	unknown := 0
	for _, r := range log.Runs[0].Results {
		if r.Properties.Outcome == "unknown" {
			unknown++
			if r.Kind != "open" || r.Level != "none" {
				t.Errorf("unknown result has kind %s and level %s", r.Kind, r.Level)
			}
		} else if r.Kind != "fail" {
			t.Errorf("failed result has kind %s", r.Kind)
		}
	}
	if unknown == 0 {
		t.Fatal("the sample has no unknown result")
	}
}

func hostile(t *testing.T) *contract.Report {
	r := sample(t)
	const attack = "\x1b[2J\u202e<script>alert(1)</script>|[x](javascript:1)`\n# heading @team"
	for i := range r.Findings {
		f := &r.Findings[i]
		f.Message, f.Remediation, f.Field = attack, attack, attack
		f.Resource.Name = attack
		if f.Origin != nil {
			o := *f.Origin
			o.Path = "dir/a b\n%2e.yaml"
			f.Origin = &o
		}
	}
	for i := range r.RootCauses {
		r.RootCauses[i].Requirement, r.RootCauses[i].ImpactPaths = attack, []string{attack}
	}
	return r
}

func TestHostileStringsAreNeutral(t *testing.T) {
	r := hostile(t)
	for name, text := range map[string]string{
		"text":     string(report.Text(r, report.TextOptions{Verbose: true})),
		"markdown": string(report.Markdown(r)),
	} {
		for _, c := range text {
			if c != '\n' && !evidence.SafeRune(c) {
				t.Fatalf("%s contains the control character %U", name, c)
			}
		}
	}
	text := string(report.Markdown(r))
	for _, bad := range []string{"<script", "[x](", "\n# heading", "@team"} {
		if strings.Contains(text, bad) {
			t.Errorf("markdown contains %q", bad)
		}
	}
}

func TestSARIFPathsAreRelative(t *testing.T) {
	raw := string(encode(t, report.SARIF(hostile(t), catalog.All())))
	if strings.Contains(raw, `"uri": "/`) || strings.Contains(raw, "file:") || strings.Contains(raw, "..") && strings.Contains(raw, `"uri": "..`) {
		t.Fatal("SARIF contains an unsafe path")
	}
}

func TestLargeReportsAreSummarised(t *testing.T) {
	var b strings.Builder
	for i := range 40 {
		b.WriteString("---\napiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: c" + string(rune('a'+i%26)) + string(rune('a'+i/26)) + "}\nspec: {accessModes: [ReadWriteOnce], storageClassName: gp3}\n")
	}
	r := testkit.Assess(t, b.String(), assess.Options{}, testkit.Profile(t))
	if text := string(report.Text(r, report.TextOptions{})); !strings.Contains(text, "and 35 more") {
		t.Fatalf("long impact lists are not shortened:\n%s", text)
	}
}

func TestRuleDocumentationIsComplete(t *testing.T) {
	seen := map[string]bool{}
	for _, r := range catalog.All() {
		if seen[r.ID] {
			t.Errorf("%s is registered twice", r.ID)
		}
		seen[r.ID] = true
		d := r.Doc
		if r.Title == "" || r.Version == "" || r.Category == "" || d.Problem == "" || d.AppliesTo == "" || d.Evidence == "" || d.Semantics == "" || d.Remediation == "" || len(d.Fields) == 0 || len(d.Limitations) == 0 {
			t.Errorf("%s is missing documentation", r.ID)
		}
		for _, ref := range d.References {
			if !strings.HasPrefix(ref, "https://") {
				t.Errorf("%s has the reference %q", r.ID, ref)
			}
		}
		if len(report.RuleText(r)) == 0 || !strings.Contains(string(report.RuleMarkdown(r)), r.ID) {
			t.Errorf("%s cannot be rendered", r.ID)
		}
	}
}
