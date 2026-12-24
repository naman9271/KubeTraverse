package input

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
	"time"

	"sigs.k8s.io/yaml"

	"github.com/naman9271/kubetraverse/pkg/contract"
)

func load(text string, limits Limits) (*Bundle, error) {
	return Load(context.Background(), Options{Path: "-", Stdin: strings.NewReader(text), Limits: limits})
}

func mustLoad(t *testing.T, text string) *Bundle {
	t.Helper()
	b, err := load(text, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func diagnostic(t *testing.T, err error, contains string) Diagnostic {
	t.Helper()
	var invalid *Error
	if !errors.As(err, &invalid) {
		t.Fatalf("want an input error mentioning %q, got %v", contains, err)
	}
	for _, d := range invalid.Diagnostics {
		if strings.Contains(d.Message, contains) {
			return d
		}
	}
	t.Fatalf("no diagnostic mentions %q: %v", contains, err)
	return Diagnostic{}
}

const configMap = "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\n"

func TestMultipleDocumentsAndLists(t *testing.T) {
	b := mustLoad(t, "---\n"+configMap+"---\n# nothing here\n---\napiVersion: v1\nkind: List\nitems:\n  - apiVersion: v1\n    kind: Secret\n    metadata: {name: b}\n  - apiVersion: v1\n    kind: Service\n    metadata: {name: c}\n---\napiVersion: v1\nkind: ConfigMapList\nitems:\n  - metadata: {name: d}\n")
	if len(b.Objects) != 4 || b.EmptyDocuments != 1 {
		t.Fatalf("want 4 objects and 1 empty document, got %d and %d", len(b.Objects), b.EmptyDocuments)
	}
	second := b.Objects[1].Origin
	if second.DocumentIndex != 2 || second.ItemPath != "/items/0" || second.Line != 11 {
		t.Errorf("unexpected origin %+v", second)
	}
	if k := b.Objects[3].Key; k.Kind != "ConfigMap" || k.Version != "v1" {
		t.Errorf("typed list item has key %+v", k)
	}
}

func TestTemplateSource(t *testing.T) {
	b := mustLoad(t, "---\n# Source: chart/templates/a.yaml\n"+configMap)
	if got := b.Objects[0].Origin.Template; got != "chart/templates/a.yaml" {
		t.Fatalf("got template %q", got)
	}
}

func TestRejectedInput(t *testing.T) {
	cases := []struct{ name, text, want string }{
		{"duplicate key", "apiVersion: v1\nkind: ConfigMap\nmetadata:\n  name: a\n  name: b\n", "duplicate mapping key"},
		{"nested duplicate key", configMap + "data:\n  x: '1'\n  x: '2'\n", "duplicate mapping key"},
		{"duplicate JSON key", `{"apiVersion":"v1","kind":"ConfigMap","kind":"Secret","metadata":{"name":"a"}}`, "duplicate mapping key"},
		{"malformed YAML", "apiVersion: v1\nkind: [\n", "malformed YAML"},
		{"malformed JSON", `{"apiVersion": "v1",`, "malformed JSON"},
		{"not an object", "- a\n- b\n", "not a Kubernetes object"},
		{"no kind", "replicas: 1\n", "no apiVersion and kind"},
		{"no name", "apiVersion: v1\nkind: ConfigMap\nmetadata: {}\n", "no metadata.name"},
		{"boolean name", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: no}\n", "quote values"},
		{"bad namespace", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a, namespace: ../x}\n", "invalid metadata.namespace"},
		{"bad kind", "apiVersion: v1\nkind: Config/Map\nmetadata: {name: a}\n", "kind is not valid"},
		{"path in name", "apiVersion: example.test/v1\nkind: Widget\nmetadata: {name: a/b}\n", "invalid metadata.name"},
		{"kustomization", "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: [a.yaml]\n", "rendered first"},
		{"custom tag", "apiVersion: v1\nkind: ConfigMap\nmetadata: !evil {name: a}\n", "unsupported YAML tag"},
		{"self alias", "apiVersion: v1\nkind: ConfigMap\nmetadata: &m\n  name: a\n  labels: *m\n", "alias"},
		{"infinity", configMap + "data: {x: .inf}\n", "infinity"},
		{"invalid UTF-8", "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: \xff}\n", "UTF-8"},
		{"kustomization without a version", "kind: Kustomization\nresources: [a.yaml]\n", "rendered first"},
		{"unknown anchor", configMap + "data:\n  x: *missing\n", "quote values that start with *"},
		{"empty", "---\n---\n", "no Kubernetes objects"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			b, err := load(c.text, Limits{})
			if err == nil {
				t.Fatalf("input was accepted: %+v", b.Objects)
			}
			diagnostic(t, err, c.want)
		})
	}
}

func TestErrorsNeverRepeatInput(t *testing.T) {
	secret := "apiVersion: v1\nkind: Secret\nmetadata: {name: a}\nstringData:\n"
	for name, text := range map[string]string{
		"alias":          secret + "  password: *CANARY\n",
		"anchor":         secret + "  password: &CANARY\n  b: *CANARYb\n",
		"tag":            secret + "  password: !CANARY x\n",
		"tag handle":     secret + "  password: !CANARY!x y\n",
		"directive":      "%CANARY 1\n---\n" + secret,
		"mapping":        secret + "  password: CANARY: x\n",
		"quote":          secret + "  password: \"CANARY\n",
		"escape":         secret + "  password: \"CANARY\\q\"\n",
		"duplicate":      secret + "  CANARY: a\n  CANARY: b\n",
		"duplicate root": secret + "CANARY-x: a\nCANARY-x: b\n",
		"duplicate list": "apiVersion: v1\nkind: List\nitems:\n- apiVersion: v1\n  kind: Secret\n  metadata: {name: a}\n  data: {CANARY: a, CANARY: b}\n",
		"duplicate JSON": `{"apiVersion":"v1","kind":"Secret","metadata":{"name":"a"},"data":{"CANARY":"a","CANARY":"b"}}`,
		"broken JSON":    `{"apiVersion":"v1","kind":"Secret","data":{"a":CANARY}}`,
		"dedent":         secret + "  password: |\n    a\n CANARY\n",
	} {
		t.Run(name, func(t *testing.T) {
			_, err := load(text, Limits{})
			if err == nil {
				t.Skip("accepted")
			}
			if strings.Contains(err.Error(), "CANARY") {
				t.Fatalf("the error repeats the input: %v", err)
			}
		})
	}
}

func TestSimilarKindsAreAccepted(t *testing.T) {
	b := mustLoad(t, "apiVersion: kustomize.toolkit.fluxcd.io/v1\nkind: Kustomization\nmetadata: {name: apps}\n---\napiVersion: certificates.k8s.io/v1beta1\nkind: ClusterTrustBundle\nmetadata: {name: \"example.test:signer:v1\"}\n---\napiVersion: networking.k8s.io/v1\nkind: IPAddress\nmetadata: {name: \"2001:db8::1\"}\n")
	if len(b.Objects) != 3 {
		t.Fatalf("got %d objects", len(b.Objects))
	}
}

func TestEveryProblemIsReported(t *testing.T) {
	_, err := load("apiVersion: v1\nkind: ConfigMap\nmetadata: {}\n---\nkind: Secret\n---\n"+configMap, Limits{})
	var invalid *Error
	if !errors.As(err, &invalid) || len(invalid.Diagnostics) != 2 {
		t.Fatalf("want two diagnostics, got %v", err)
	}
	if invalid.Diagnostics[1].Document != 1 || invalid.Diagnostics[1].Line != 5 {
		t.Errorf("unexpected position %+v", invalid.Diagnostics[1])
	}
}

func TestLimits(t *testing.T) {
	limits := func(edit func(*Limits)) Limits {
		l := DefaultLimits()
		edit(&l)
		return l
	}
	bomb := "apiVersion: v1\nkind: ConfigMap\nmetadata: {name: a}\nx0: &x0 [a,a,a,a,a,a,a,a,a,a]\n"
	for i := 1; i < 9; i++ {
		bomb += "x" + string(rune('0'+i)) + ": &x" + string(rune('0'+i)) + " [" + strings.TrimSuffix(strings.Repeat("*x"+string(rune('0'+i-1))+",", 10), ",") + "]\n"
	}
	cases := []struct {
		name, text, want string
		limits           Limits
	}{
		{"file size", configMap, "limit of 10 bytes", limits(func(l *Limits) { l.MaxFileBytes = 10 })},
		{"total size", configMap, "aggregate limit", limits(func(l *Limits) { l.MaxTotalBytes = 10 })},
		{"objects", configMap + "---\n" + configMap, "limit of 1 objects", limits(func(l *Limits) { l.MaxObjects = 1 })},
		{"YAML depth", configMap + "x: " + strings.Repeat("[", 100) + strings.Repeat("]", 100) + "\n", "nesting", DefaultLimits()},
		{"JSON depth", `{"a":` + strings.Repeat("[", 5000) + strings.Repeat("]", 5000) + "}", "nesting", DefaultLimits()},
		{"nodes", configMap + "x: [1,2,3,4,5,6,7,8,9]\n", "limit of 10 nodes", limits(func(l *Limits) { l.MaxNodes = 10 })},
		{"alias bomb", bomb, "alias expansion", DefaultLimits()},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := load(c.text, c.limits)
			if err == nil {
				t.Fatal("input was accepted")
			}
			diagnostic(t, err, c.want)
		})
	}
}

func TestDirectory(t *testing.T) {
	dir := t.TempDir()
	outside := filepath.Join(t.TempDir(), "outside.yaml")
	write := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	named := func(name string) string { return strings.Replace(configMap, "name: a", "name: "+name, 1) }
	write(outside, named("outside"))
	write(filepath.Join(dir, "b.yaml"), named("b"))
	write(filepath.Join(dir, "a", "z.yml"), named("z"))
	write(filepath.Join(dir, "c.json"), `{"apiVersion":"v1","kind":"ConfigMap","metadata":{"name":"c"}}`)
	write(filepath.Join(dir, "notes.txt"), "ignored")
	write(filepath.Join(dir, ".hidden.yaml"), named("hidden"))
	write(filepath.Join(dir, ".git", "x.yaml"), named("git"))
	if err := os.Symlink(outside, filepath.Join(dir, "link.yaml")); err != nil {
		t.Skip("symbolic links are not available")
	}
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(dir, "linkdir")); err != nil {
		t.Fatal(err)
	}
	b, err := Load(context.Background(), Options{Path: dir})
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, o := range b.Objects {
		got = append(got, o.Origin.Path+"="+o.Key.Name)
	}
	if want := []string{"a/z.yml=z", "b.yaml=b", "c.json=c"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("want %v, got %v", want, got)
	}
	if len(b.Skipped) != 2 {
		t.Errorf("want both links listed as skipped, got %+v", b.Skipped)
	}
	if _, err := Load(context.Background(), Options{Path: filepath.Join(dir, "link.yaml")}); err == nil {
		t.Error("a symbolic link was accepted as input")
	}
	if _, err := Load(context.Background(), Options{Path: filepath.Join(dir, "absent")}); err == nil || strings.Contains(err.Error(), dir) {
		t.Errorf("want an error without the absolute path, got %v", err)
	}
}

func TestNamespaces(t *testing.T) {
	b := mustLoad(t, configMap+"---\napiVersion: v1\nkind: Namespace\nmetadata: {name: x}\n---\napiVersion: v1\nkind: Secret\nmetadata: {name: s, namespace: other}\n---\napiVersion: example.test/v1\nkind: Widget\nmetadata: {name: w}\n")
	if err := b.Normalize("demo"); err != nil {
		t.Fatal(err)
	}
	want := []struct {
		scope     contract.Scope
		namespace string
	}{{contract.ScopeNamespaced, "demo"}, {contract.ScopeCluster, ""}, {contract.ScopeNamespaced, "other"}, {contract.ScopeUnknown, ""}}
	for i, w := range want {
		if o := b.Objects[i]; o.Scope != w.scope || o.Key.Namespace != w.namespace {
			t.Errorf("%s: want %v, got scope %s namespace %q", o.Key.String(), w, o.Scope, o.Key.Namespace)
		}
	}
}

func TestScopeFromSuppliedDefinition(t *testing.T) {
	b := mustLoad(t, "apiVersion: apiextensions.k8s.io/v1\nkind: CustomResourceDefinition\nmetadata: {name: widgets.example.test}\nspec: {group: example.test, scope: Namespaced, names: {kind: Widget, plural: widgets}, versions: [{name: v1, served: true, storage: true}]}\n---\napiVersion: example.test/v1\nkind: Widget\nmetadata: {name: w}\n")
	if err := b.Normalize("demo"); err != nil {
		t.Fatal(err)
	}
	if o := b.Objects[1]; o.Scope != contract.ScopeNamespaced || o.Key.Namespace != "demo" {
		t.Fatalf("got scope %s namespace %q", o.Scope, o.Key.Namespace)
	}
}

func TestDuplicateIdentity(t *testing.T) {
	for name, text := range map[string]string{
		"same object":        configMap + "---\n" + configMap,
		"default namespace":  configMap + "---\napiVersion: v1\nkind: ConfigMap\nmetadata: {name: a, namespace: demo}\n",
		"two API versions":   "apiVersion: extensions/v1beta1\nkind: Ingress\nmetadata: {name: i}\n---\napiVersion: networking.k8s.io/v1\nkind: Ingress\nmetadata: {name: i}\n",
		"two beta versions":  "apiVersion: apps/v1beta1\nkind: Deployment\nmetadata: {name: i}\n---\napiVersion: apps/v1\nkind: Deployment\nmetadata: {name: i}\n",
		"cluster scope name": "apiVersion: v1\nkind: Namespace\nmetadata: {name: ns, namespace: x}\n---\napiVersion: v1\nkind: Namespace\nmetadata: {name: ns}\n",
	} {
		t.Run(name, func(t *testing.T) {
			if d := diagnostic(t, mustLoad(t, text).Normalize("demo"), "duplicate resource identity"); d.Line == 0 {
				t.Errorf("no position in %+v", d)
			}
		})
	}
}

func TestGeneratedNamesAreNotDuplicates(t *testing.T) {
	job := "apiVersion: batch/v1\nkind: Job\nmetadata: {generateName: run-}\n"
	b := mustLoad(t, job+"---\n"+job)
	if err := b.Normalize("demo"); err != nil {
		t.Fatal(err)
	}
	if a, c := b.Objects[0].Key.Name, b.Objects[1].Key.Name; a == c {
		t.Fatalf("both objects are called %q", a)
	}
}

func TestGeneratedNamesDoNotTakeRealNames(t *testing.T) {
	widget := "apiVersion: example.test/v1\nkind: Widget\nmetadata: "
	b := mustLoad(t, widget+"{generateName: a-}\n---\n"+widget+"{name: 'a-*'}\n---\n"+widget+"{generateName: a-}\n---\n"+widget+"{name: 'a-*#2'}\n")
	if err := b.Normalize("demo"); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, o := range b.Objects {
		if seen[o.Identity()] {
			t.Errorf("%s is used twice", o.Key.Name)
		}
		seen[o.Identity()] = true
	}
}

func TestDigestIgnoresOrderAndFormat(t *testing.T) {
	digest := func(text string) string {
		b := mustLoad(t, text)
		if err := b.Normalize("demo"); err != nil {
			t.Fatal(err)
		}
		d, err := b.Digest()
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	service := "apiVersion: v1\nkind: Service\nmetadata: {name: s}\nspec: {ports: [{port: 80}]}\n"
	a := digest(configMap + "---\n" + service)
	if b := digest(`{"kind":"Service","spec":{"ports":[{"port":80.0}]},"apiVersion":"v1","metadata":{"name":"s"}}` + "\n" + `{"kind":"ConfigMap","apiVersion":"v1","metadata":{"name":"a"}}`); a != b {
		t.Errorf("equal content has different digests %s and %s", a, b)
	}
	if b := digest(configMap + "---\n" + strings.Replace(service, "80", "81", 1)); a == b {
		t.Error("different content has the same digest")
	}
}

func TestCancelledLoad(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Load(ctx, Options{Path: "-", Stdin: strings.NewReader(configMap)}); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

var scalarSamples = []string{
	"yes", "no", "on", "off", "y", "Y", "n", "N", "true", "TRUE", "null", "~", "''", "'yes'", "0", "0o17", "0o-00", "017", "0x1F", "1_000", "1e3", "1.5", "-1", "+1", ".5", "1.", "9223372036854775807", "18446744073709551615",
	"2026-01-01", "12:30", "a: b", "\"\\u00e9\"", "|\n  text\n  more", ">\n  folded\n  text", "!!str 1", "!!binary aGk=",
}

func TestScalarsMatchKubernetesYAML(t *testing.T) {
	for _, s := range scalarSamples {
		text := "v: " + s + "\n"
		if strings.HasPrefix(s, "a: ") {
			text = "v: {" + s + "}\n"
		}
		compareYAML(t, []byte(text), true)
	}
}

func normalise(t testing.TB, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func compareYAML(t testing.TB, text []byte, both bool) {
	t.Helper()
	ours, err := ParseDocument(context.Background(), "x.yaml", text, "yaml", DefaultLimits())
	reference, referenceErr := yaml.YAMLToJSONStrict(text)
	if err != nil {
		if both && referenceErr == nil {
			t.Errorf("%q: Kubernetes accepts it and we reject it: %v", text, err)
		}
		return
	}
	if referenceErr != nil {
		return
	}
	var want any
	if err := json.Unmarshal(reference, &want); err != nil {
		t.Fatal(err)
	}
	if got := normalise(t, ours); !reflect.DeepEqual(got, want) {
		t.Errorf("%q: want %v, got %v", text, want, got)
	}
}

var bareTag = regexp.MustCompile(`!([\s,\]}]|$)`)

func FuzzYAMLMatchesKubernetes(f *testing.F) {
	for _, s := range scalarSamples {
		f.Add([]byte("v: " + s + "\n"))
	}
	f.Add([]byte("a: &x {b: 1}\nc:\n  <<: *x\n  d: 2\n"))
	f.Add([]byte("a: [1, two, {three: 3}]\n"))
	f.Fuzz(func(t *testing.T, text []byte) {
		if len(text) > 4096 || strings.Count(string(text), "---") > 0 || strings.Contains(string(text), "...") || bareTag.Match(text) {
			t.Skip()
		}
		compareYAML(t, text, false)
	})
}

func FuzzLoad(f *testing.F) {
	f.Add([]byte(configMap))
	f.Add([]byte(`{"apiVersion":"v1","kind":"List","items":[{"apiVersion":"v1","kind":"Secret","metadata":{"name":"a"}}]}`))
	f.Add([]byte("---\n# Source: a/b.yaml\n" + configMap + "---\n"))
	limits := Limits{MaxFileBytes: 1 << 16, MaxTotalBytes: 1 << 16, MaxFiles: 1, MaxObjects: 100, MaxDepth: 32, MaxAliases: 50, MaxNodes: 10_000}
	f.Fuzz(func(t *testing.T, text []byte) {
		started := time.Now()
		defer func() {
			if spent := time.Since(started); spent > 5*time.Second {
				t.Fatalf("input took %s", spent)
			}
		}()
		b, err := load(string(text), limits)
		if err != nil {
			return
		}
		if len(b.Objects) == 0 || len(b.Objects) > limits.MaxObjects {
			t.Fatalf("%d objects", len(b.Objects))
		}
		if err := b.Normalize("demo"); err != nil {
			return
		}
		if _, err := b.Digest(); err != nil {
			t.Fatal(err)
		}
	})
}

func TestGeneratedNamesIgnoreOrder(t *testing.T) {
	a := "apiVersion: batch/v1\nkind: Job\nmetadata: {generateName: x-}\nspec: {parallelism: 1}\n"
	b := strings.Replace(a, "parallelism: 1", "parallelism: 2", 1)
	names := func(text string) map[int64]string {
		bundle := mustLoad(t, text)
		if err := bundle.Normalize("demo"); err != nil {
			t.Fatal(err)
		}
		out := map[int64]string{}
		for _, o := range bundle.Objects {
			n, _ := Int(o.Body, "spec", "parallelism")
			out[n] = o.Key.Name
		}
		return out
	}
	if x, y := names(a+"---\n"+b), names(b+"---\n"+a); !reflect.DeepEqual(x, y) {
		t.Errorf("names depend on the order: %v and %v", x, y)
	}
}
