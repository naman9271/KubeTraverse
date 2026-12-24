package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/cli"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type result struct {
	code           int
	stdout, stderr string
}

func (r result) all() string { return r.stdout + r.stderr }

var now = time.Date(2026, 12, 25, 10, 0, 0, 0, time.UTC)

func runWith(ctx context.Context, stdin string, args ...string) result {
	var stdout, stderr bytes.Buffer
	app := &cli.App{Stdin: strings.NewReader(stdin), Stdout: &stdout, Stderr: &stderr, Now: func() time.Time { return now }, Backoff: testkit.FastBackoff()}
	code := app.Run(ctx, args)
	return result{code, stdout.String(), stderr.String()}
}

func run(stdin string, args ...string) result { return runWith(context.Background(), stdin, args...) }

func write(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func target(t *testing.T, mods ...testkit.Mod) string {
	t.Helper()
	raw, err := json.Marshal(testkit.Profile(t, mods...).Profile)
	if err != nil {
		t.Fatal(err)
	}
	return write(t, "target.json", string(raw))
}

func fixture(name string) string { return testkit.Path("testdata", "fixtures", name, "manifests") }

func recorded(name string) string { return testkit.Path("testdata", "profiles", name+".json") }

func decode(t *testing.T, r result) *contract.Report {
	t.Helper()
	var body map[string]any
	if err := json.Unmarshal([]byte(r.stdout), &body); err != nil {
		t.Fatalf("standard output is not one JSON document: %v\n%s", err, r.all())
	}
	if err := schema.Validate(contract.KindReport, body); err != nil {
		t.Fatalf("the report does not match its schema: %v", err)
	}
	var out contract.Report
	if err := json.Unmarshal([]byte(r.stdout), &out); err != nil {
		t.Fatal(err)
	}
	return &out
}

func assess(t *testing.T, manifests, profile string, extra ...string) *contract.Report {
	t.Helper()
	r := run(manifests, append([]string{"assess", "--input", "-", "--target", profile, "--output", "json", "--namespace", "demo", "--fail-on", "never"}, extra...)...)
	if r.code != cli.ExitOK {
		t.Fatalf("exit %d: %s", r.code, r.stderr)
	}
	return decode(t, r)
}

func expect(t *testing.T, r *contract.Report, rule, verdict string) contract.Finding {
	t.Helper()
	f := testkit.One(t, r, rule)
	if got := testkit.Verdict(f); got != verdict {
		t.Fatalf("%s is %q, expected %q: %s", rule, got, verdict, f.Message)
	}
	return f
}

func contains(t *testing.T, text string, parts ...string) {
	t.Helper()
	for _, p := range parts {
		if !strings.Contains(text, p) {
			t.Errorf("%q is missing from:\n%s", p, text)
		}
	}
}

func claim(class string) string {
	return "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: data}\nspec: {accessModes: [ReadWriteOnce]" + class + ", resources: {requests: {storage: 1Gi}}}\n"
}

func unmarshal(t *testing.T, text string, out any) {
	t.Helper()
	if err := json.Unmarshal([]byte(text), out); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, text)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
