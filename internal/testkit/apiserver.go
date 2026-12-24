package testkit

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"k8s.io/client-go/rest"

	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/safety"
)

type Request struct {
	Method string
	Path   string
	Query  url.Values
	Header http.Header
	Body   string
}

type Server struct {
	*httptest.Server

	mu       sync.Mutex
	handlers map[string]http.HandlerFunc
	requests []Request
}

func Status(code int, reason, message string) http.HandlerFunc {
	return JSON(code, map[string]any{"kind": "Status", "apiVersion": "v1", "metadata": map[string]any{}, "status": "Failure", "reason": reason, "message": message, "code": code})
}

func JSON(code int, body any) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(body)
	}
}

func List(items ...any) http.HandlerFunc {
	return JSON(200, map[string]any{"kind": "List", "apiVersion": "v1", "metadata": map[string]any{}, "items": items})
}

func Forbidden() http.HandlerFunc {
	return Status(403, "Forbidden", `storageclasses is forbidden: User "canary-user" cannot list resource`)
}

func Named(name string, extra map[string]any) map[string]any {
	out := map[string]any{"metadata": map[string]any{"name": name}}
	for k, v := range extra {
		out[k] = v
	}
	return out
}

func NewServer(t testing.TB) *Server {
	t.Helper()
	s := &Server{handlers: map[string]http.HandlerFunc{}}
	s.Server = httptest.NewServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.Close)
	s.Handle("/version", JSON(200, map[string]any{"major": "1", "minor": "37", "gitVersion": "v1.37.0"}))
	s.Handle("/api", JSON(200, map[string]any{"kind": "APIVersions", "versions": []string{"v1"}}))
	s.Discovery(map[string][]string{
		"v1":                   {"ConfigMap", "Namespace", "Node", "Secret", "Service"},
		"apps/v1":              {"Deployment"},
		"networking.k8s.io/v1": {"Ingress", "IngressClass"},
		"node.k8s.io/v1":       {"RuntimeClass"},
		"storage.k8s.io/v1":    {"CSIDriver", "StorageClass"},
	})
	for _, p := range []string{"storage.k8s.io/v1/storageclasses", "storage.k8s.io/v1/csidrivers", "networking.k8s.io/v1/ingressclasses", "node.k8s.io/v1/runtimeclasses"} {
		s.Handle("/apis/"+p, List())
	}
	return s
}

func plural(kind string) string {
	if strings.HasSuffix(kind, "s") {
		return strings.ToLower(kind) + "es"
	}
	if strings.HasSuffix(kind, "Policy") {
		return strings.ToLower(strings.TrimSuffix(kind, "y")) + "ies"
	}
	return strings.ToLower(kind) + "s"
}

func (s *Server) Discovery(groups map[string][]string) {
	list := []any{}
	for gv, kinds := range groups {
		resources := []any{}
		for _, k := range kinds {
			resources = append(resources, map[string]any{"name": plural(k), "kind": k, "namespaced": k != "Namespace" && k != "Node" && !strings.HasSuffix(k, "Class"), "verbs": []string{"list", "get"}})
		}
		resources = append(resources, map[string]any{"name": "things/status", "kind": "Thing", "namespaced": true, "verbs": []string{"get"}})
		body := map[string]any{"kind": "APIResourceList", "apiVersion": "v1", "groupVersion": gv, "resources": resources}
		group, version, named := strings.Cut(gv, "/")
		if !named {
			s.Handle("/api/"+gv, JSON(200, body))
			continue
		}
		s.Handle("/apis/"+gv, JSON(200, body))
		entry := map[string]any{"groupVersion": gv, "version": version}
		list = append(list, map[string]any{"name": group, "versions": []any{entry}, "preferredVersion": entry})
	}
	s.Handle("/apis", JSON(200, map[string]any{"kind": "APIGroupList", "apiVersion": "v1", "groups": list}))
}

func (s *Server) Handle(path string, h http.HandlerFunc) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.handlers[path] = h
}

func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	s.requests = append(s.requests, Request{r.Method, r.URL.Path, r.URL.Query(), r.Header.Clone(), string(body)})
	h, ok := s.handlers[r.Method+" "+r.URL.Path]
	if !ok {
		h, ok = s.handlers[r.URL.Path]
	}
	s.mu.Unlock()
	if !ok {
		h = Status(404, "NotFound", "the server could not find the requested resource")
	}
	h(w, r)
}

func (s *Server) Requests() []Request {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Request{}, s.requests...)
}

func (s *Server) Count(path string) int {
	n := 0
	for _, r := range s.Requests() {
		if r.Path == path {
			n++
		}
	}
	return n
}

func FastBackoff() safety.Backoff {
	return safety.Backoff{Attempts: 3, Base: time.Millisecond, Max: 5 * time.Millisecond}
}

func (s *Server) Client(t testing.TB, policy safety.Policy) *cluster.Client {
	t.Helper()
	c, err := cluster.FromConfig(&rest.Config{Host: s.URL, BearerToken: "canary-token"}, cluster.Options{RequestTimeout: 5 * time.Second, Backoff: FastBackoff()}, policy)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (s *Server) Kubeconfig(t testing.TB) string {
	t.Helper()
	return WriteKubeconfig(t, s.URL)
}
