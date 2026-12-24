package discovery_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/discovery"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const storagePath = "/apis/storage.k8s.io/v1/storageclasses"

func collect(t *testing.T, s *testkit.Server, opts discovery.Options) (*discovery.Result, error) {
	t.Helper()
	opts.ProfileID = "target"
	opts.Now = func() time.Time { return testkit.Now }
	result, err := discovery.Collect(context.Background(), s.Client(t, opts.Policy()), opts)
	if result == nil {
		t.Fatalf("no result: %v", err)
	}
	if invalid := schema.Validate(contract.KindProfile, result.Profile); invalid != nil {
		t.Fatalf("the profile does not match its schema: %v", invalid)
	}
	return result, err
}

func class(name, provisioner string) map[string]any {
	return testkit.Named(name, map[string]any{"provisioner": provisioner})
}

func TestCollectCompleteInventory(t *testing.T) {
	s := testkit.NewServer(t)
	s.Handle(storagePath, testkit.List(class("slow", "x.example/csi"), map[string]any{
		"metadata":    map[string]any{"name": "fast", "annotations": map[string]string{"storageclass.kubernetes.io/is-default-class": "true", "note": "canary-annotation"}},
		"provisioner": "x.example/csi", "parameters": map[string]string{"password": "canary-parameter"}, "allowVolumeExpansion": true, "volumeBindingMode": "WaitForFirstConsumer",
	}))
	result, err := collect(t, s, discovery.Options{})
	if err != nil {
		t.Fatal(err)
	}
	p := result.Profile
	classes := p.Capabilities.StorageClasses.Value
	if len(classes) != 2 || classes[0].Name != "fast" || !classes[0].Default || classes[1].Default {
		t.Errorf("storage classes: %+v", classes)
	}
	if p.Coverage[contract.SectionStorageClasses] != contract.CoverageComplete || p.Coverage[contract.SectionVolumeSnapshotClasses] != contract.CoverageNotServed || p.Coverage[contract.SectionNodePlatforms] != contract.CoverageNotCollected {
		t.Errorf("coverage: %v", p.Coverage)
	}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"canary", s.Listener.Addr().String(), "127.0.0.1"} {
		if strings.Contains(string(raw), leak) {
			t.Errorf("the profile contains %q", leak)
		}
	}
	for _, r := range s.Requests() {
		if r.Method != http.MethodGet || r.Body != "" {
			t.Errorf("unexpected request %s %s", r.Method, r.Path)
		}
		if strings.Contains(r.Path, "secrets") || strings.Contains(r.Path, "configmaps") {
			t.Errorf("collected %s", r.Path)
		}
	}
}

func TestEveryFailureKeepsItsMeaning(t *testing.T) {
	cases := []struct {
		name     string
		handler  http.HandlerFunc
		coverage contract.Coverage
	}{
		{"forbidden", testkit.Forbidden(), contract.CoverageForbidden},
		{"unauthorized", testkit.Status(401, "Unauthorized", "Unauthorized"), contract.CoverageUnavailable},
		{"server error", testkit.Status(500, "InternalError", "canary"), contract.CoverageUnavailable},
		{"temporary error", testkit.Status(503, "ServiceUnavailable", "canary"), contract.CoverageUnavailable},
		{"rate limited", testkit.Status(429, "TooManyRequests", "canary"), contract.CoverageUnavailable},
		{"not found", testkit.Status(404, "NotFound", "canary"), contract.CoverageUnavailable},
		{"not JSON", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>canary login</html>")) }, contract.CoverageUnavailable},
		{"not a list", testkit.JSON(200, map[string]any{}), contract.CoverageUnavailable},
		{"redirect", func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Location", "http://127.0.0.1:1/canary")
			w.WriteHeader(302)
		}, contract.CoverageUnavailable},
		{"empty", testkit.List(), contract.CoverageComplete},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			s := testkit.NewServer(t)
			s.Handle(storagePath, c.handler)
			result, err := collect(t, s, discovery.Options{})
			if err != nil {
				t.Fatal(err)
			}
			if got := result.Profile.Coverage[contract.SectionStorageClasses]; got != c.coverage {
				t.Errorf("coverage is %s, expected %s", got, c.coverage)
			}
			if c.coverage != contract.CoverageComplete && len(result.Failures) == 0 {
				t.Error("the failure was not reported")
			}
			if raw, _ := json.Marshal(result.Profile); strings.Contains(string(raw), "canary") {
				t.Error("server text reached the profile")
			}
			_, err = collect(t, s, discovery.Options{Require: []contract.Section{contract.SectionStorageClasses}})
			var required *discovery.RequiredError
			if errors.As(err, &required) == c.coverage.Conclusive() {
				t.Errorf("--require returned %v", err)
			}
		})
	}
}

func TestOlderVersionIsNotAnEmptyInventory(t *testing.T) {
	s := testkit.NewServer(t)
	s.Discovery(map[string][]string{"v1": {"Namespace"}, "networking.k8s.io/v1": {"Ingress"}, "networking.k8s.io/v1beta1": {"IngressClass"}, "storage.k8s.io/v1": {"CSIDriver", "StorageClass"}})
	result, err := collect(t, s, discovery.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if got := result.Profile.Coverage[contract.SectionIngressClasses]; got != contract.CoverageUnavailable {
		t.Errorf("ingress class coverage is %s", got)
	}
	if got := result.Profile.Coverage[contract.SectionRuntimeClasses]; got != contract.CoverageNotServed {
		t.Errorf("runtime class coverage is %s", got)
	}
}

func paged(pages int, failAt int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n := 0
		_, _ = fmt.Sscanf(r.URL.Query().Get("continue"), "p%d", &n)
		if n == failAt {
			testkit.Status(410, "Expired", "canary token expired")(w, r)
			return
		}
		meta := map[string]any{}
		if n+1 < pages {
			meta["continue"] = fmt.Sprintf("p%d", n+1)
		}
		testkit.JSON(200, map[string]any{"kind": "StorageClassList", "metadata": meta, "items": []any{class(fmt.Sprintf("class-%d", n), "x.example/csi")}})(w, r)
	}
}

func TestPagination(t *testing.T) {
	s := testkit.NewServer(t)
	s.Handle(storagePath, paged(3, -1))
	result, err := collect(t, s, discovery.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Profile.Capabilities.StorageClasses.Value) != 3 || s.Count(storagePath) != 3 {
		t.Errorf("%d classes in %d requests", len(result.Profile.Capabilities.StorageClasses.Value), s.Count(storagePath))
	}
	limits := map[string]struct {
		handler http.HandlerFunc
		opts    discovery.Options
		items   int
	}{
		"interrupted": {paged(3, 1), discovery.Options{}, 1},
		"page limit":  {paged(1000, -1), discovery.Options{MaxPages: 4}, 4},
		"item limit":  {paged(1000, -1), discovery.Options{MaxItems: 2}, 2},
	}
	for name, c := range limits {
		s := testkit.NewServer(t)
		s.Handle(storagePath, c.handler)
		result, err := collect(t, s, c.opts)
		if err != nil {
			t.Fatal(err)
		}
		if got := result.Profile.Coverage[contract.SectionStorageClasses]; got != contract.CoveragePartial || len(result.Profile.Capabilities.StorageClasses.Value) != c.items {
			t.Errorf("%s: %s with %d classes", name, got, len(result.Profile.Capabilities.StorageClasses.Value))
		}
	}
}

func TestPartialDiscovery(t *testing.T) {
	s := testkit.NewServer(t)
	s.Handle("/apis/storage.k8s.io/v1", testkit.Status(503, "ServiceUnavailable", "aggregated API down"))
	result, err := collect(t, s, discovery.Options{})
	if err != nil {
		t.Fatal(err)
	}
	api := result.Profile.Capabilities.APIResources.Value
	if len(api.FailedGroupVersions) != 1 || api.FailedGroupVersions[0] != "storage.k8s.io/v1" || !api.GroupListComplete {
		t.Errorf("API resources: %+v", api)
	}
	for section, want := range map[contract.Section]contract.Coverage{
		contract.SectionAPIDiscovery:   contract.CoveragePartial,
		contract.SectionStorageClasses: contract.CoverageUnavailable,
		contract.SectionIngressClasses: contract.CoverageComplete,
	} {
		if got := result.Profile.Coverage[section]; got != want {
			t.Errorf("%s is %s, expected %s", section, got, want)
		}
	}
	if _, err = collect(t, s, discovery.Options{Require: []contract.Section{contract.SectionAPIDiscovery}}); err == nil {
		t.Error("partial discovery satisfied --require apiDiscovery")
	}
}

func TestMandatorySections(t *testing.T) {
	for _, path := range []string{"/version", "/apis"} {
		s := testkit.NewServer(t)
		s.Handle(path, testkit.Forbidden())
		result, err := collect(t, s, discovery.Options{})
		var required *discovery.RequiredError
		if !errors.As(err, &required) {
			t.Errorf("%s: %v, coverage %v", path, err, result.Profile.Coverage)
		}
	}
}

func TestNamespacesQuotasAndNodes(t *testing.T) {
	s := testkit.NewServer(t)
	ns := testkit.Named("demo", map[string]any{"kind": "Namespace"})
	ns["metadata"].(map[string]any)["labels"] = map[string]string{"pod-security.kubernetes.io/enforce": "restricted", "owner": "canary-owner"}
	s.Handle("/api/v1/namespaces/demo", testkit.JSON(200, ns))
	s.Handle("/api/v1/namespaces/secret-team", testkit.Forbidden())
	s.Handle("/api/v1/namespaces/demo/resourcequotas", testkit.List(testkit.Named("q", map[string]any{"spec": map[string]any{"hard": map[string]string{"pods": "4"}}})))
	node := func(name, arch string) map[string]any {
		return map[string]any{
			"metadata": map[string]any{"name": name, "labels": map[string]string{"topology.kubernetes.io/zone": "zone-a", "kubernetes.io/hostname": name}},
			"status":   map[string]any{"nodeInfo": map[string]string{"operatingSystem": "linux", "architecture": arch}, "allocatable": map[string]string{"cpu": "4", "example.com/gpu": "1"}},
		}
	}
	s.Handle("/api/v1/nodes", testkit.List(node("canary-node-1", "amd64"), node("canary-node-2", "arm64")))
	result, err := collect(t, s, discovery.Options{Namespaces: []string{"missing", "demo"}, IncludeNodes: true, IncludeQuotas: true})
	if err != nil {
		t.Fatal(err)
	}
	caps := result.Profile.Capabilities
	if n := caps.NamespacePolicies.Value; len(n) != 2 || n[0].Name != "demo" || !n[0].Present || n[1].Present || n[0].PodSecurity["enforce"] != "restricted" {
		t.Errorf("namespaces: %+v", n)
	}
	if len(caps.NodePlatforms.Value.Platforms) != 2 {
		t.Errorf("nodes: %+v", caps.NodePlatforms.Value)
	}
	if len(caps.ResourceQuotas.Value) != 1 || result.Profile.Coverage[contract.SectionResourceQuotas] != contract.CoverageComplete && result.Profile.Coverage[contract.SectionResourceQuotas] != contract.CoveragePartial {
		t.Errorf("quotas: %+v", caps.ResourceQuotas)
	}
	raw, _ := json.Marshal(result.Profile)
	if strings.Contains(string(raw), "canary") {
		t.Errorf("node names or labels leaked: %s", raw)
	}
	result, err = collect(t, s, discovery.Options{Namespaces: []string{"demo", "secret-team"}})
	if err != nil || result.Profile.Coverage[contract.SectionNamespacePolicies] != contract.CoveragePartial {
		t.Errorf("mixed namespaces: %v, %v", result.Profile.Coverage, err)
	}
}

func TestCancellationReturnsWithoutLeaks(t *testing.T) {
	s := testkit.NewServer(t)
	release := make(chan struct{})
	block := func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-release:
		}
	}
	started := make(chan struct{}, 8)
	for _, p := range []string{storagePath, "/apis/storage.k8s.io/v1/csidrivers", "/apis/networking.k8s.io/v1/ingressclasses"} {
		s.Handle(p, func(w http.ResponseWriter, r *http.Request) { started <- struct{}{}; block(w, r) })
	}
	defer close(release)
	opts := discovery.Options{ProfileID: "target", Now: func() time.Time { return testkit.Now }}
	client := s.Client(t, opts.Policy())
	before := runtime.NumGoroutine()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := discovery.Collect(ctx, client, opts)
		done <- err
	}()
	<-started
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("returned %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("collection ignores cancellation")
	}
	limit := time.Now().Add(5 * time.Second)
	for runtime.NumGoroutine() > before+2 && time.Now().Before(limit) {
		s.CloseClientConnections()
		time.Sleep(10 * time.Millisecond)
	}
	if n := runtime.NumGoroutine(); n > before+2 {
		buf := make([]byte, 1<<16)
		t.Errorf("%d goroutines before, %d after\n%s", before, n, buf[:runtime.Stack(buf, true)])
	}
}

func TestEveryInventoryIsReduced(t *testing.T) {
	s := testkit.NewServer(t)
	s.Discovery(map[string][]string{
		"v1":                           {"Service"},
		"storage.k8s.io/v1":            {"StorageClass", "CSIDriver"},
		"snapshot.storage.k8s.io/v1":   {"VolumeSnapshotClass"},
		"networking.k8s.io/v1":         {"IngressClass"},
		"gateway.networking.k8s.io/v1": {"GatewayClass"},
		"node.k8s.io/v1":               {"RuntimeClass"},
	})
	annotated := func(name, key string, extra map[string]any) map[string]any {
		out := testkit.Named(name, extra)
		out["metadata"].(map[string]any)["annotations"] = map[string]string{key: "true", "note": "canary"}
		return out
	}
	s.Handle("/apis/storage.k8s.io/v1/csidrivers", testkit.List(testkit.Named("x.example", map[string]any{"spec": map[string]any{"attachRequired": false, "volumeLifecycleModes": []string{"Persistent", "Ephemeral"}, "tokenRequests": []any{map[string]string{"audience": "canary"}}}}), testkit.Named("a.example", nil)))
	s.Handle("/apis/snapshot.storage.k8s.io/v1/volumesnapshotclasses", testkit.List(annotated("snap", "snapshot.storage.kubernetes.io/is-default-class", map[string]any{"driver": "x.example", "deletionPolicy": "Delete", "parameters": map[string]string{"k": "canary"}})))
	s.Handle("/apis/networking.k8s.io/v1/ingressclasses", testkit.List(annotated("web", "ingressclass.kubernetes.io/is-default-class", map[string]any{"spec": map[string]any{"controller": "x.example/web", "parameters": map[string]string{"name": "canary"}}})))
	s.Handle("/apis/gateway.networking.k8s.io/v1/gatewayclasses", testkit.List(testkit.Named("gw", map[string]any{
		"spec":   map[string]any{"controllerName": "x.example/gw", "description": "canary"},
		"status": map[string]any{"conditions": []any{map[string]string{"type": "Accepted", "status": "True", "message": "canary"}}, "supportedFeatures": []any{"TLSRoute", map[string]string{"name": "HTTPRoute"}}},
	})))
	s.Handle("/apis/node.k8s.io/v1/runtimeclasses", testkit.List(testkit.Named("gvisor", map[string]any{"handler": "runsc"})))
	result, err := collect(t, s, discovery.Options{})
	if err != nil {
		t.Fatal(err)
	}
	c := result.Profile.Capabilities
	if d := c.CSIDrivers.Value; len(d) != 2 || !d[0].AttachRequired || d[1].AttachRequired || len(d[1].VolumeLifecycleModes) != 2 {
		t.Errorf("CSI drivers: %+v", d)
	}
	if v := c.VolumeSnapshotClasses.Value; len(v) != 1 || !v[0].Default || v[0].Driver != "x.example" {
		t.Errorf("snapshot classes: %+v", v)
	}
	if v := c.IngressClasses.Value; len(v) != 1 || !v[0].Default || v[0].Controller != "x.example/web" {
		t.Errorf("ingress classes: %+v", v)
	}
	if v := c.GatewayClasses.Value; len(v) != 1 || v[0].Accepted != "True" || strings.Join(v[0].SupportedFeatures, ",") != "HTTPRoute,TLSRoute" {
		t.Errorf("gateway classes: %+v", v)
	}
	if v := c.RuntimeClasses.Value; len(v) != 1 || v[0].Handler != "runsc" {
		t.Errorf("runtime classes: %+v", v)
	}
	if raw, _ := json.Marshal(result.Profile); strings.Contains(string(raw), "canary") {
		t.Errorf("a field outside the allowlist was recorded: %s", raw)
	}
}

func TestRequestBudget(t *testing.T) {
	cases := []struct {
		name              string
		prepare           func(*testkit.Server)
		requests, retries int64
	}{
		{"complete", func(*testkit.Server) {}, 12, 0},
		{"one section forbidden", func(s *testkit.Server) { s.Handle(storagePath, testkit.Forbidden()) }, 12, 0},
		{"one section unavailable", func(s *testkit.Server) { s.Handle(storagePath, testkit.Status(503, "ServiceUnavailable", "")) }, 14, 2},
		{"one group unavailable", func(s *testkit.Server) {
			s.Handle("/apis/storage.k8s.io/v1", testkit.Status(503, "ServiceUnavailable", ""))
		}, 12, 2},
	}
	for _, c := range cases {
		s := testkit.NewServer(t)
		c.prepare(s)
		started := time.Now()
		result, err := collect(t, s, discovery.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := result.Stats; int64(got.Requests) != c.requests || int64(got.Retries) != c.retries || len(s.Requests()) != int(c.requests) {
			t.Errorf("%s: %d requests with %d retries, expected %d and %d; the server saw %d", c.name, got.Requests, got.Retries, c.requests, c.retries, len(s.Requests()))
		}
		t.Logf("%-24s %d requests, %d retries, %s", c.name, result.Stats.Requests, result.Stats.Retries, time.Since(started).Round(time.Millisecond))
	}
}
