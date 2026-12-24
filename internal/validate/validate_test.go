package validate_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/internal/validate"
	"github.com/naman9271/kubetraverse/pkg/contract"

	"github.com/naman9271/kubetraverse/internal/input"
)

const (
	deployments = "/apis/apps/v1/namespaces/demo/deployments"
	workload    = `apiVersion: apps/v1
kind: Deployment
metadata: {name: web, resourceVersion: "7", annotations: {kubectl.kubernetes.io/last-applied-configuration: canary-applied, example.test/kept: "yes"}}
spec:
  template:
    spec:
      serviceAccountName: runner
      containers: [{name: app, image: example.test/app, env: [{name: PASSWORD, value: canary-value}]}]
status: {replicas: 3}
`
)

func server(t *testing.T) *testkit.Server {
	t.Helper()
	s := testkit.NewServer(t)
	s.Handle("GET /api/v1/namespaces/demo", testkit.JSON(200, map[string]any{"kind": "Namespace", "metadata": map[string]any{"name": "demo"}, "status": map[string]any{"phase": "Active"}}))
	return s
}

func run(t *testing.T, s *testkit.Server, manifests string) (*contract.ValidationReport, error) {
	t.Helper()
	bundle, err := input.Load(context.Background(), input.Options{Path: "-", Stdin: strings.NewReader(manifests), Limits: input.DefaultLimits(), RetainRaw: true})
	if err != nil {
		t.Fatal(err)
	}
	namespaces := []string{"demo"}
	r, err := validate.Run(context.Background(), s.Client(t, validate.Policy(namespaces)), validate.Options{Bundle: bundle, ProfileID: "target", Namespaces: namespaces, Now: func() time.Time { return testkit.Now }})
	if r != nil {
		if invalid := schema.Validate(contract.KindValidation, r); invalid != nil {
			t.Fatalf("the report does not match its schema: %v", invalid)
		}
		if raw, _ := json.Marshal(r); strings.Contains(string(raw), "canary") {
			t.Errorf("a value leaked: %s", raw)
		}
	}
	return r, err
}

func writes(s *testkit.Server) []testkit.Request {
	var out []testkit.Request
	for _, r := range s.Requests() {
		if r.Method != http.MethodGet {
			out = append(out, r)
		}
	}
	return out
}

func TestAcceptedDryRun(t *testing.T) {
	s := server(t)
	s.Handle("POST "+deployments, func(w http.ResponseWriter, _ *http.Request) {
		sent := writes(s)
		var body map[string]any
		_ = json.Unmarshal([]byte(sent[len(sent)-1].Body), &body)
		body["metadata"].(map[string]any)["uid"] = "canary-uid"
		body["metadata"].(map[string]any)["labels"] = map[string]any{"injected": "canary-label"}
		body["spec"].(map[string]any)["replicas"] = 1
		testkit.JSON(201, body)(w, nil)
	})
	r, err := run(t, s, workload)
	if err != nil {
		t.Fatal(err)
	}
	result := r.Results[0]
	if result.Outcome != contract.DryRunAccepted || result.HTTPStatus != 201 || len(result.Mutations) == 0 {
		t.Errorf("result: %+v", result)
	}
	sent := writes(s)
	if len(sent) != 1 || sent[0].Method != "POST" {
		t.Fatalf("writes: %+v", sent)
	}
	q := sent[0].Query
	if len(q["dryRun"]) != 1 || q.Get("dryRun") != "All" || q.Get("fieldValidation") != "Strict" || q.Get("fieldManager") != "kubetraverse" {
		t.Errorf("query: %v", q)
	}
	if strings.Contains(sent[0].Body, "resourceVersion") || strings.Contains(sent[0].Body, "status") {
		t.Errorf("server-owned fields were sent: %s", sent[0].Body)
	}
	if strings.Contains(sent[0].Body, "canary-applied") || !strings.Contains(sent[0].Body, "example.test/kept") {
		t.Errorf("annotations: %s", sent[0].Body)
	}
	joined := strings.Join(result.Limitations, " ")
	if !strings.Contains(joined, "ServiceAccount") || !strings.Contains(joined, "none were created") || !strings.Contains(joined, "Pods are created later") {
		t.Errorf("limitations: %q", joined)
	}
}

func TestRejectionsAreClassifiedAndNeverRepeated(t *testing.T) {
	cases := []struct {
		name     string
		handler  http.HandlerFunc
		outcome  contract.DryRunOutcome
		category string
	}{
		{"no permission", testkit.Status(403, "Forbidden", `deployments.apps is forbidden: User "canary" cannot create resource "deployments" in API group "apps" in the namespace "demo"`), contract.DryRunUnauthorized, "authorization"},
		{"bad credentials", testkit.Status(401, "Unauthorized", "canary"), contract.DryRunUnauthorized, "authentication"},
		{"webhook", testkit.Status(403, "Forbidden", `admission webhook "x.example" denied the request: canary`), contract.DryRunDenied, "webhook"},
		{"webhook with own status", testkit.Status(418, "Teapot", `admission webhook "x.example" denied the request: canary`), contract.DryRunDenied, "webhook"},
		{"webhook without dry run", testkit.Status(400, "BadRequest", `admission webhook "x.example" does not support dry run`), contract.DryRunUnsupported, "webhook-without-dry-run"},
		{"webhook unavailable", testkit.Status(500, "InternalError", `Internal error occurred: failed calling webhook "x.example": canary`), contract.DryRunError, "webhook-unavailable"},
		{"pod security", testkit.Status(403, "Forbidden", `pods "x" is forbidden: violates PodSecurity "restricted:latest": canary`), contract.DryRunDenied, "pod-security"},
		{"quota", testkit.Status(403, "Forbidden", `deployments "x" is forbidden: exceeded quota: canary`), contract.DryRunDenied, "quota"},
		{"policy", testkit.Status(422, "Invalid", `deployments.apps "web" is forbidden: ValidatingAdmissionPolicy 'canary' denied request`), contract.DryRunDenied, "admission-policy"},
		{"exists", testkit.Status(409, "AlreadyExists", "canary"), contract.DryRunConflict, "already-exists"},
		{"invalid", testkit.Status(422, "Invalid", "canary"), contract.DryRunDenied, "validation"},
		{"strict fields", testkit.Status(400, "BadRequest", `strict decoding error: unknown field "spec.replica"`), contract.DryRunDenied, "field-validation"},
		{"overloaded", testkit.Status(503, "ServiceUnavailable", "canary"), contract.DryRunError, "server"},
		{"throttled", testkit.Status(429, "TooManyRequests", "canary"), contract.DryRunError, "server"},
		{"dropped", func(w http.ResponseWriter, _ *http.Request) {
			c, _, _ := w.(http.Hijacker).Hijack()
			_ = c.Close()
		}, contract.DryRunError, "transport"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := server(t)
			s.Handle("POST "+deployments, c.handler)
			r, err := run(t, s, workload)
			if err != nil {
				t.Fatal(err)
			}
			if got := r.Results[0]; got.Outcome != c.outcome || got.Category != c.category {
				t.Errorf("%s/%s, expected %s/%s", got.Outcome, got.Category, c.outcome, c.category)
			}
			if c.name == "strict fields" && (len(r.Results[0].FieldPaths) != 1 || r.Results[0].FieldPaths[0] != "spec.replica") {
				t.Errorf("fields: %v", r.Results[0].FieldPaths)
			}
			if sent := writes(s); len(sent) != 1 || sent[0].Method != "POST" {
				t.Errorf("%d write requests", len(sent))
			}
		})
	}
}

func TestOnlyApprovedObjectsAreSent(t *testing.T) {
	s := server(t)
	s.Handle("POST /api/v1/namespaces/demo/configmaps", testkit.JSON(201, map[string]any{}))
	r, err := run(t, s, `apiVersion: v1
kind: Secret
metadata: {name: s}
stringData: {password: canary}
---
apiVersion: v1
kind: Pod
metadata: {name: p}
---
apiVersion: v1
kind: Namespace
metadata: {name: created}
---
apiVersion: apps/v1beta1
kind: Deployment
metadata: {name: old}
---
apiVersion: apps/v1
kind: Deployment
metadata: {name: elsewhere, namespace: production}
---
apiVersion: batch/v1
kind: Job
metadata: {generateName: run-}
---
apiVersion: batch/v1
kind: Job
metadata: {generateName: run-}
---
apiVersion: v1
kind: ConfigMap
metadata: {name: c}
data: {key: canary}
binaryData: {other: Y2FuYXJ5}
`)
	if err != nil {
		t.Fatal(err)
	}
	accepted := 0
	for _, result := range r.Results {
		if result.Outcome == contract.DryRunAccepted {
			accepted++
		} else if result.Outcome != contract.DryRunSkipped || result.Reason == "" {
			t.Errorf("%s: %s", result.Resource, result.Outcome)
		}
	}
	sent := writes(s)
	if accepted != 1 || len(sent) != 1 || strings.Contains(sent[0].Body, "canary") || strings.Contains(sent[0].Body, "Y2Fu") {
		t.Errorf("%d accepted, writes %+v", accepted, sent)
	}
}

func TestUnreadableResponse(t *testing.T) {
	s := server(t)
	s.Handle("POST "+deployments, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(201)
		_, _ = w.Write([]byte("canary"))
	})
	r, err := run(t, s, workload)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.Results[0]; got.Outcome != contract.DryRunAccepted || !got.MutationsUnknown {
		t.Errorf("result: %+v", got)
	}
}

func TestNamespaceMustExist(t *testing.T) {
	for name, h := range map[string]http.HandlerFunc{
		"missing":         testkit.Status(404, "NotFound", "canary"),
		"forbidden":       testkit.Forbidden(),
		"terminating":     testkit.JSON(200, map[string]any{"kind": "Namespace", "status": map[string]any{"phase": "Terminating"}}),
		"not a namespace": testkit.JSON(200, map[string]any{}),
	} {
		s := server(t)
		s.Handle("GET /api/v1/namespaces/demo", h)
		r, err := run(t, s, workload)
		var prerequisite *validate.PrerequisiteError
		if r != nil || !errors.As(err, &prerequisite) || strings.Contains(err.Error(), "canary") || len(writes(s)) != 0 {
			t.Errorf("%s: %v, %d writes", name, err, len(writes(s)))
		}
	}
}
