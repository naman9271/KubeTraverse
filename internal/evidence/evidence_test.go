package evidence

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

const canary = "CANARY-7f3a"

func decode(t *testing.T, text string) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal([]byte(text), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSanitizeRemovesValues(t *testing.T) {
	podSpec := `{"containers":[{"name":"a","image":"b","command":["CANARY"],"args":["CANARY"],"env":[{"name":"A","value":"CANARY"},{"name":"B","valueFrom":{"secretKeyRef":{"name":"s","key":"k"}}}],"livenessProbe":{"httpGet":{"port":1,"httpHeaders":[{"name":"Authorization","value":"CANARY"}]},"exec":{"command":["CANARY"]}},"lifecycle":{"preStop":{"exec":{"command":["CANARY"]}}}}]}`
	cases := []struct{ name, group, kind, body, keeps string }{
		{"secret", "", "Secret", `{"metadata":{"name":"x"},"type":"Opaque","data":{"k":"CANARY"},"stringData":{"k":"CANARY"}}`, `"type":"Opaque"`},
		{"config map", "", "ConfigMap", `{"metadata":{"name":"x"},"data":{"k":"CANARY"},"binaryData":{"b":"CANARY"}}`, `"k":"<redacted>"`},
		{"annotations", "", "Service", `{"metadata":{"name":"x","annotations":{"example.test/a":"CANARY","kubectl.kubernetes.io/last-applied-configuration":"CANARY"}},"spec":{"externalName":"CANARY"}}`, `"example.test/a":"<redacted>"`},
		{"pod", "", "Pod", `{"metadata":{"name":"x"},"spec":` + podSpec + `,"status":{"message":"CANARY"}}`, `"secretKeyRef"`},
		{"pod template", "apps", "Deployment", `{"metadata":{"name":"x","managedFields":[{"manager":"CANARY"}]},"spec":{"template":{"metadata":{"annotations":{"a":"CANARY"}},"spec":` + podSpec + `}}}`, `"image":"b"`},
		{"cron job", "batch", "CronJob", `{"metadata":{"name":"x"},"spec":{"jobTemplate":{"spec":{"template":{"spec":` + podSpec + `}}}}}`, `"image":"b"`},
		{"custom resource", "example.test", "Widget", `{"metadata":{"name":"x"},"spec":{"password":"CANARY"},"extra":"CANARY"}`, `"name":"x"`},
		{"storage class", "storage.k8s.io", "StorageClass", `{"metadata":{"name":"x"},"provisioner":"p","parameters":{"secret":"CANARY"}}`, `"provisioner":"p"`},
		{"webhook", "admissionregistration.k8s.io", "MutatingWebhookConfiguration", `{"metadata":{"name":"x"},"webhooks":[{"name":"w","clientConfig":{"caBundle":"CANARY"}}]}`, `"name":"w"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			raw, err := json.Marshal(Sanitize(c.group, c.kind, decode(t, strings.ReplaceAll(c.body, "CANARY", canary))))
			if err != nil {
				t.Fatal(err)
			}
			text := strings.ReplaceAll(strings.ReplaceAll(string(raw), `\u003c`, "<"), `\u003e`, ">")
			if strings.Contains(text, canary) {
				t.Errorf("value survived: %s", text)
			}
			if !strings.Contains(text, c.keeps) {
				t.Errorf("%s is missing from %s", c.keeps, text)
			}
		})
	}
}

func TestSanitizeDoesNotChangeItsInput(t *testing.T) {
	body := decode(t, `{"metadata":{"name":"x","annotations":{"a":"v"}},"data":{"k":"v"},"status":{}}`)
	before, _ := json.Marshal(body)
	Sanitize("", "ConfigMap", body)
	if after, _ := json.Marshal(body); string(before) != string(after) {
		t.Fatalf("input changed from %s to %s", before, after)
	}
}

func TestSafeText(t *testing.T) {
	cases := map[string]string{
		"plain text":           "plain text",
		"été":                  "été",
		"\x1b[31mred":          `\u{1b}[31mred`,
		"a\nb\tc":              `a\u{a}b\u{9}c`,
		"right\u202eleft":      `right\u{202e}left`,
		"zero\u200bwidth":      `zero\u{200b}width`,
		"bad\xffbyte":          `bad\xffbyte`,
		"\u2028line":           `\u{2028}line`,
		strings.Repeat("a", 5): "aaaaa",
	}
	for in, want := range cases {
		if got := SafeText(in); got != want {
			t.Errorf("%q: want %q, got %q", in, want, got)
		}
	}
	if got := SafeText(strings.Repeat("a", 5000)); len(got) != MaxTextRunes+3 {
		t.Errorf("long text has %d bytes", len(got))
	}
}

func FuzzSafeText(f *testing.F) {
	f.Add("\x1b]0;title\x07")
	f.Add("a\u202eb")
	f.Fuzz(func(t *testing.T, s string) {
		out := SafeText(s)
		if !utf8.ValidString(out) {
			t.Fatalf("invalid UTF-8 in %q", out)
		}
		for _, r := range out {
			if !SafeRune(r) {
				t.Fatalf("unsafe rune %U in %q", r, out)
			}
		}
		if SafeText(out) != out && len(out) < MaxTextRunes {
			t.Fatalf("not idempotent for %q", s)
		}
	})
}

func TestDigestIsCanonical(t *testing.T) {
	a, err := Digest(map[string]any{"b": 1, "a": []any{"<x>", nil}})
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Digest(struct {
		A []any `json:"a"`
		B int   `json:"b"`
	}{[]any{"<x>", nil}, 1})
	if a != b {
		t.Fatalf("equal values have digests %s and %s", a, b)
	}
}
