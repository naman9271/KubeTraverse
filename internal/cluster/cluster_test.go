package cluster

import (
	"context"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"k8s.io/client-go/rest"
	clientcmdapi "k8s.io/client-go/tools/clientcmd/api"

	"github.com/naman9271/kubetraverse/internal/safety"
)

func kubeconfig(t *testing.T, server, extra string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config")
	text := "apiVersion: v1\nkind: Config\ncurrent-context: other\nclusters: [{name: c, cluster: {server: \"" + server + "\"" + extra + "}}]\nusers: [{name: canary-user, user: {token: canary-token}}]\ncontexts: [{name: test, context: {cluster: c, user: canary-user}}, {name: other, context: {cluster: c, user: canary-user}}, {name: broken, context: {cluster: gone, user: canary-user}}]\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestConnectRefusesUnsafeConfiguration(t *testing.T) {
	garbage := filepath.Join(t.TempDir(), "garbage")
	if err := os.WriteFile(garbage, []byte("{canary-token"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, want string
		opts       Options
	}{
		{"no context", "--context is required", Options{Kubeconfig: kubeconfig(t, "https://canary.example.test", "")}},
		{"unknown context", "does not exist", Options{Kubeconfig: kubeconfig(t, "https://canary.example.test", ""), Context: "canary"}},
		{"incomplete context", "incomplete or invalid", Options{Kubeconfig: kubeconfig(t, "https://canary.example.test", ""), Context: "broken"}},
		{"missing file", "could not be loaded", Options{Kubeconfig: filepath.Join(t.TempDir(), "canary"), Context: "test"}},
		{"invalid file", "could not be loaded", Options{Kubeconfig: garbage, Context: "test"}},
		{"TLS verification off", "disables TLS verification", Options{Kubeconfig: kubeconfig(t, "https://canary.example.test", ", insecure-skip-tls-verify: true"), Context: "test"}},
		{"plain HTTP", "unencrypted", Options{Kubeconfig: kubeconfig(t, "http://canary.example.test", ""), Context: "test"}},
	}
	for _, c := range cases {
		_, err := Connect(c.opts, safety.ReadOnly{})
		var config *ConfigError
		if !errors.As(err, &config) || !strings.Contains(err.Error(), c.want) || strings.Contains(err.Error(), "canary") {
			t.Errorf("%s: %v", c.name, err)
		}
	}
	for _, server := range []string{"https://canary.example.test", "http://127.0.0.1:1", "http://[::1]:1", "http://localhost:1"} {
		if _, err := Connect(Options{Kubeconfig: kubeconfig(t, server, ""), Context: "test"}, safety.ReadOnly{}); err != nil {
			t.Errorf("%s: %v", server, err)
		}
	}
	if _, err := Connect(Options{Kubeconfig: kubeconfig(t, "http://canary.example.test", ""), Context: "test", AllowInsecureTLS: true}, safety.ReadOnly{}); err != nil {
		t.Errorf("--allow-insecure-tls: %v", err)
	}
}

func TestCredentialPluginWarning(t *testing.T) {
	var warnings []string
	cfg := &rest.Config{Host: "https://api.example.test", ExecProvider: &clientcmdapi.ExecConfig{APIVersion: "client.authentication.k8s.io/v1", Command: "/nonexistent/canary", InteractiveMode: clientcmdapi.NeverExecInteractiveMode}}
	if _, err := FromConfig(cfg, Options{Warn: func(s string) { warnings = append(warnings, s) }}, safety.ReadOnly{}); err != nil {
		t.Fatal(err)
	}
	if len(warnings) != 1 || strings.Contains(warnings[0], "canary") {
		t.Errorf("warnings: %q", warnings)
	}
}

func TestDescribeNeverRepeatsServerText(t *testing.T) {
	fetch := func(host string, timeout time.Duration) string {
		c, err := FromConfig(&rest.Config{Host: host, BearerToken: "canary-token"}, Options{RequestTimeout: timeout, Backoff: safety.Backoff{Attempts: 1}}, safety.ReadOnly{})
		if err != nil {
			t.Fatal(err)
		}
		_, err = c.Discovery.RESTClient().Get().AbsPath("/version").Do(context.Background()).Raw()
		return Describe(err)
	}
	quiet := func(h http.HandlerFunc, start func(*httptest.Server)) string {
		s := httptest.NewUnstartedServer(h)
		s.Config.ErrorLog = log.New(io.Discard, "", 0)
		start(s)
		t.Cleanup(s.Close)
		return s.URL
	}
	seen := map[string]bool{}
	for _, status := range []int{401, 403, 404, 429, 500, 503} {
		host := quiet(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(status)
			_, _ = w.Write([]byte("canary body"))
		}, (*httptest.Server).Start)
		text := fetch(host, 10*time.Second)
		if text == "" || strings.Contains(text, "canary") || strings.Contains(text, "127.0.0.1") {
			t.Errorf("%d: %q", status, text)
		}
		seen[text] = true
	}
	if len(seen) != 6 {
		t.Errorf("causes are not distinguished: %v", seen)
	}
	slow := quiet(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, (*httptest.Server).Start)
	if text := fetch(slow, 100*time.Millisecond); text != "the request timed out" {
		t.Errorf("slow server: %q", text)
	}
	if text := fetch(quiet(http.NotFound, (*httptest.Server).StartTLS), 10*time.Second); text != "TLS verification failed" {
		t.Errorf("untrusted certificate: %q", text)
	}
	if text := fetch("http://127.0.0.1:1", 10*time.Second); text != "the API server could not be reached" {
		t.Errorf("closed port: %q", text)
	}
	if Describe(nil) != "" {
		t.Error("no error has a description")
	}
}
