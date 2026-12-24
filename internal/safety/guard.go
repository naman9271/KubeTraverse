package safety

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
)

const MaxResponseBytes = 64 << 20

var ErrBlocked = errors.New("request blocked by the KubeTraverse transport guard")

var ErrTooLarge = errors.New("response exceeds the size limit")

type Policy interface {
	Allow(method, path string, query url.Values) error
}

type Stats struct {
	Requests int
	Retries  int
	Blocked  int
}

type Guard struct {
	next   http.RoundTripper
	scheme string
	host   string
	prefix string
	policy Policy
	retry  Backoff

	mu       sync.Mutex
	stats    Stats
	statuses map[string]int
}

func NewGuard(next http.RoundTripper, server *url.URL, policy Policy, retry Backoff) *Guard {
	return &Guard{
		next:     next,
		scheme:   server.Scheme,
		host:     server.Host,
		prefix:   strings.TrimSuffix(server.Path, "/"),
		policy:   policy,
		retry:    retry,
		statuses: map[string]int{},
	}
}

func (g *Guard) Stats() Stats {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.stats
}

func (g *Guard) Status(path string) (int, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	code, ok := g.statuses[path]
	return code, ok
}

func (g *Guard) check(req *http.Request) (string, error) {
	if req.URL.Scheme != g.scheme || req.URL.Host != g.host {
		return "", fmt.Errorf("%w: unexpected destination", ErrBlocked)
	}
	path := req.URL.Path
	if req.URL.RawPath != "" && req.URL.RawPath != path {
		return "", fmt.Errorf("%w: encoded path", ErrBlocked)
	}
	if g.prefix != "" {
		trimmed, ok := strings.CutPrefix(path, g.prefix)
		if !ok {
			return "", fmt.Errorf("%w: path outside the API server prefix", ErrBlocked)
		}
		path = trimmed
	}
	if strings.Contains(path, "..") || strings.Contains(path, "//") {
		return "", fmt.Errorf("%w: unclean path", ErrBlocked)
	}
	query, err := url.ParseQuery(req.URL.RawQuery)
	if err != nil {
		return "", fmt.Errorf("%w: malformed query", ErrBlocked)
	}
	path = strings.TrimSuffix(path, "/")
	if err := g.policy.Allow(req.Method, path, query); err != nil {
		return "", err
	}
	return path, nil
}

func (g *Guard) RoundTrip(req *http.Request) (*http.Response, error) {
	path, err := g.check(req)
	if err != nil {
		g.mu.Lock()
		g.stats.Blocked++
		g.mu.Unlock()
		if req.Body != nil {
			_ = req.Body.Close()
		}
		return nil, err
	}
	send := func() (*http.Response, error) {
		g.mu.Lock()
		g.stats.Requests++
		g.mu.Unlock()
		return g.next.RoundTrip(req)
	}
	var resp *http.Response
	if req.Method == http.MethodGet {
		resp, err = g.retry.do(req.Context(), send, func() {
			g.mu.Lock()
			g.stats.Retries++
			g.mu.Unlock()
		})
	} else {
		resp, err = send()
	}
	if err != nil {
		return nil, err
	}
	resp.Header.Del("Retry-After")
	resp.Body = &limitedBody{body: resp.Body, left: MaxResponseBytes}
	g.mu.Lock()
	g.statuses[path] = resp.StatusCode
	g.mu.Unlock()
	return resp, nil
}

type limitedBody struct {
	body io.ReadCloser
	left int64
}

func (l *limitedBody) Read(p []byte) (int, error) {
	if l.left <= 0 {
		return 0, ErrTooLarge
	}
	if int64(len(p)) > l.left {
		p = p[:l.left]
	}
	n, err := l.body.Read(p)
	l.left -= int64(n)
	return n, err
}

func (l *limitedBody) Close() error { return l.body.Close() }

var discoveryPath = regexp.MustCompile(`^(/version|/api|/apis|/api/v1|/apis/[a-z0-9.-]+(/[a-z0-9]+)?)$`)

var inventoryPath = regexp.MustCompile(`^(` + strings.Join([]string{
	`/apis/storage\.k8s\.io/v1/(storageclasses|csidrivers)`,
	`/apis/snapshot\.storage\.k8s\.io/v1(beta1)?/volumesnapshotclasses`,
	`/apis/networking\.k8s\.io/v1/ingressclasses`,
	`/apis/gateway\.networking\.k8s\.io/v1(beta1)?/gatewayclasses`,
	`/apis/node\.k8s\.io/v1/runtimeclasses`,
	`/apis/scheduling\.k8s\.io/v1/priorityclasses`,
	`/apis/admissionregistration\.k8s\.io/v1/(validatingwebhookconfigurations|mutatingwebhookconfigurations|validatingadmissionpolicies|validatingadmissionpolicybindings)`,
}, "|") + `)$`)

const nodesPath = "/api/v1/nodes"

var controllerPath = regexp.MustCompile(`^(/apis/apps/v1/(deployments|daemonsets|statefulsets)|/api/v1/namespaces/[a-z0-9-]{1,63}/endpoints/[a-z0-9.-]{1,253})$`)

type ReadOnly struct {
	Namespaces []string
	Nodes      bool
	Quotas     bool

	Controllers bool
}

func (p ReadOnly) Allow(method, path string, query url.Values) error {
	if method != http.MethodGet {
		return fmt.Errorf("%w: only GET is permitted during collection", ErrBlocked)
	}
	for key := range query {
		if key != "limit" && key != "continue" && key != "timeout" {
			return fmt.Errorf("%w: query parameter is not permitted", ErrBlocked)
		}
	}
	if discoveryPath.MatchString(path) || inventoryPath.MatchString(path) || p.Nodes && path == nodesPath || p.Controllers && controllerPath.MatchString(path) {
		return nil
	}
	for _, ns := range p.Namespaces {
		if path == "/api/v1/namespaces/"+ns || p.Quotas && path == "/api/v1/namespaces/"+ns+"/resourcequotas" {
			return nil
		}
	}
	return fmt.Errorf("%w: resource is not part of the collection plan", ErrBlocked)
}

var DryRunResources = map[string]string{
	"Deployment":  "/apis/apps/v1/namespaces/%s/deployments",
	"StatefulSet": "/apis/apps/v1/namespaces/%s/statefulsets",
	"DaemonSet":   "/apis/apps/v1/namespaces/%s/daemonsets",
	"Job":         "/apis/batch/v1/namespaces/%s/jobs",
	"CronJob":     "/apis/batch/v1/namespaces/%s/cronjobs",
	"Service":     "/api/v1/namespaces/%s/services",
	"ConfigMap":   "/api/v1/namespaces/%s/configmaps",
}

type DryRun struct {
	Namespaces []string
	Kinds      []string
}

func (p DryRun) Allow(method, path string, query url.Values) error {
	switch method {
	case http.MethodGet:
		for key := range query {
			if key != "timeout" {
				return fmt.Errorf("%w: query parameter is not permitted", ErrBlocked)
			}
		}
		if path == "/version" {
			return nil
		}
		for _, ns := range p.Namespaces {
			if path == "/api/v1/namespaces/"+ns {
				return nil
			}
		}
		return fmt.Errorf("%w: read is not part of the validation plan", ErrBlocked)
	case http.MethodPost:
		if values := query["dryRun"]; len(values) != 1 || values[0] != "All" {
			return fmt.Errorf("%w: write request without dryRun=All", ErrBlocked)
		}
		for key := range query {
			if key != "dryRun" && key != "fieldValidation" && key != "fieldManager" && key != "timeout" {
				return fmt.Errorf("%w: query parameter is not permitted", ErrBlocked)
			}
		}
		for _, kind := range p.Kinds {
			template, ok := DryRunResources[kind]
			if !ok {
				continue
			}
			for _, ns := range p.Namespaces {
				if path == fmt.Sprintf(template, ns) {
					return nil
				}
			}
		}
		return fmt.Errorf("%w: resource is not approved for dry run", ErrBlocked)
	}
	return fmt.Errorf("%w: method is not permitted", ErrBlocked)
}
