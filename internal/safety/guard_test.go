package safety

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type trip func(*http.Request) (*http.Response, error)

func (f trip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func respond(code int, header http.Header) *http.Response {
	if header == nil {
		header = http.Header{}
	}
	return &http.Response{StatusCode: code, Header: header, Body: io.NopCloser(strings.NewReader("{}"))}
}

func guard(t *testing.T, policy Policy, next trip) *Guard {
	t.Helper()
	server, err := url.Parse("https://api.example.test/prefix")
	if err != nil {
		t.Fatal(err)
	}
	return NewGuard(next, server, policy, Backoff{Attempts: 3, Base: time.Millisecond, Max: 2 * time.Millisecond})
}

func send(t *testing.T, g *Guard, method, target string) (*http.Response, error) {
	t.Helper()
	req, err := http.NewRequest(method, target, nil)
	if err != nil {
		t.Fatal(err)
	}
	return g.RoundTrip(req)
}

func TestReadOnlyPolicy(t *testing.T) {
	const base = "https://api.example.test/prefix"
	policy := ReadOnly{Namespaces: []string{"demo"}}
	cases := []struct {
		method, target string
		allowed        bool
	}{
		{"GET", base + "/version", true},
		{"GET", base + "/apis?timeout=15s", true},
		{"GET", base + "/apis/apps/v1", true},
		{"GET", base + "/apis/storage.k8s.io/v1/storageclasses?limit=250&continue=x", true},
		{"GET", base + "/api/v1/namespaces/demo", true},
		{"POST", base + "/apis/storage.k8s.io/v1/storageclasses", false},
		{"PUT", base + "/api/v1/namespaces/demo", false},
		{"PATCH", base + "/api/v1/namespaces/demo", false},
		{"DELETE", base + "/api/v1/namespaces/demo", false},
		{"HEAD", base + "/version", false},
		{"CONNECT", base + "/version", false},
		{"GET", base + "/api/v1/namespaces/other", false},
		{"GET", base + "/api/v1/namespaces", false},
		{"GET", base + "/api/v1/secrets", false},
		{"GET", base + "/api/v1/namespaces/demo/secrets", false},
		{"GET", base + "/api/v1/namespaces/demo/configmaps", false},
		{"GET", base + "/api/v1/namespaces/demo/pods/x/log", false},
		{"GET", base + "/api/v1/nodes", false},
		{"GET", base + "/api/v1/namespaces/demo/resourcequotas", false},
		{"GET", base + "/apis/apps/v1/deployments", false},
		{"GET", base + "/apis/storage.k8s.io/v1/storageclasses?watch=true", false},
		{"GET", base + "/apis/storage.k8s.io/v1/storageclasses/x", false},
		{"GET", base + "/apis/../api/v1/secrets", false},
		{"GET", base + "/api/v1/namespaces/demo%2Fsecrets", false},
		{"GET", "https://api.example.test/version", false},
		{"GET", "https://other.example.test/prefix/version", false},
		{"GET", "http://api.example.test/prefix/version", false},
		{"GET", "https://169.254.169.254/prefix/version", false},
	}
	for _, c := range cases {
		sent := 0
		g := guard(t, policy, func(*http.Request) (*http.Response, error) { sent++; return respond(200, nil), nil })
		_, err := send(t, g, c.method, c.target)
		if c.allowed && (err != nil || sent != 1) {
			t.Errorf("%s %s was blocked: %v", c.method, c.target, err)
		}
		if !c.allowed && (!errors.Is(err, ErrBlocked) || sent != 0 || g.Stats().Blocked != 1) {
			t.Errorf("%s %s was not blocked: %v", c.method, c.target, err)
		}
	}
}

func TestOptionalCollections(t *testing.T) {
	const base = "https://api.example.test/prefix"
	g := guard(t, ReadOnly{Namespaces: []string{"demo"}, Nodes: true, Quotas: true}, func(*http.Request) (*http.Response, error) { return respond(200, nil), nil })
	for _, path := range []string{"/api/v1/nodes", "/api/v1/namespaces/demo/resourcequotas"} {
		if _, err := send(t, g, "GET", base+path); err != nil {
			t.Errorf("%s: %v", path, err)
		}
	}
	if _, err := send(t, g, "GET", base+"/api/v1/nodes/x"); err == nil {
		t.Error("a single node was readable")
	}
}

func TestDryRunPolicy(t *testing.T) {
	const deployments = "https://api.example.test/prefix/apis/apps/v1/namespaces/demo/deployments"
	policy := DryRun{Namespaces: []string{"demo"}, Kinds: []string{"Deployment", "Secret"}}
	cases := []struct {
		method, target string
		allowed        bool
	}{
		{"POST", deployments + "?dryRun=All&fieldValidation=Strict&fieldManager=x&timeout=5s", true},
		{"GET", "https://api.example.test/prefix/api/v1/namespaces/demo?timeout=5s", true},
		{"POST", deployments, false},
		{"POST", deployments + "?dryRun=", false},
		{"POST", deployments + "?dryRun=None", false},
		{"POST", deployments + "?dryrun=All", false},
		{"POST", deployments + "?dryRun=All&dryRun=None", false},
		{"POST", deployments + "?dryRun=All&force=true", false},
		{"POST", deployments + "/web?dryRun=All", false},
		{"POST", strings.Replace(deployments, "demo", "prod", 1) + "?dryRun=All", false},
		{"POST", strings.Replace(deployments, "deployments", "daemonsets", 1) + "?dryRun=All", false},
		{"POST", "https://api.example.test/prefix/api/v1/namespaces/demo/secrets?dryRun=All", false},
		{"POST", "https://api.example.test/prefix/api/v1/namespaces?dryRun=All", false},
		{"PATCH", deployments + "?dryRun=All", false},
		{"PUT", deployments + "?dryRun=All", false},
		{"DELETE", deployments + "?dryRun=All", false},
		{"GET", deployments, false},
	}
	for _, c := range cases {
		g := guard(t, policy, func(*http.Request) (*http.Response, error) { return respond(201, nil), nil })
		if _, err := send(t, g, c.method, c.target); (err == nil) != c.allowed {
			t.Errorf("%s %s: allowed is %v, got %v", c.method, c.target, c.allowed, err)
		}
	}
}

func TestReadsAreRetriedAndWritesAreNot(t *testing.T) {
	attempts := 0
	flaky := func(*http.Request) (*http.Response, error) {
		attempts++
		return respond(503, http.Header{"Retry-After": {"0"}}), nil
	}
	g := guard(t, ReadOnly{}, flaky)
	resp, err := send(t, g, "GET", "https://api.example.test/prefix/version")
	if err != nil || resp.StatusCode != 503 || attempts != 3 || g.Stats().Retries != 2 {
		t.Errorf("read: %d attempts, %+v, %v", attempts, g.Stats(), err)
	}
	if resp != nil && resp.Header.Get("Retry-After") != "" {
		t.Error("Retry-After reaches the client library, which would retry again")
	}
	attempts = 0
	g = guard(t, DryRun{Namespaces: []string{"demo"}, Kinds: []string{"Deployment"}}, flaky)
	if _, err := send(t, g, "POST", "https://api.example.test/prefix/apis/apps/v1/namespaces/demo/deployments?dryRun=All"); err != nil || attempts != 1 {
		t.Errorf("write: %d attempts, %v", attempts, err)
	}
}

func TestRetryStopsOnCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	server, _ := url.Parse("https://api.example.test")
	g := NewGuard(trip(func(*http.Request) (*http.Response, error) { cancel(); return respond(503, nil), nil }), server, ReadOnly{}, Backoff{Attempts: 5, Base: time.Hour, Max: time.Hour})
	req, _ := http.NewRequestWithContext(ctx, "GET", "https://api.example.test/version", nil)
	done := make(chan struct{})
	go func() { _, _ = g.RoundTrip(req); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the backoff ignores cancellation")
	}
}

func TestResponseSizeIsLimited(t *testing.T) {
	l := &limitedBody{body: io.NopCloser(strings.NewReader("0123456789")), left: 4}
	if raw, err := io.ReadAll(l); !errors.Is(err, ErrTooLarge) || len(raw) != 4 {
		t.Fatalf("read %d bytes, %v", len(raw), err)
	}
}
