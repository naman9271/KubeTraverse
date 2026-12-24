package registry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	MaxImages    = 500
	maxBody      = 4 << 20
	maxPlatforms = 64
	parallel     = 4
	dockerHub    = "docker.io"
	hubAPI       = "registry-1.docker.io"
	hubToken     = "auth.docker.io"
	perRequest   = 15 * time.Second
)

var (
	repositoryPattern = regexp.MustCompile(`^[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*(/[a-z0-9]+((\.|_|__|-+)[a-z0-9]+)*)*$`)
	tagPattern        = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`)
	platformPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	digestPattern     = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
	hostPattern       = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]{0,251}[a-z0-9])?(:[0-9]{1,5})?$`)
)

var ErrAddress = errors.New("the address is private, local or reserved")

type Reference struct {
	Registry   string
	Repository string
	Reference  string
}

func Parse(image string) (Reference, error) {
	bad := errors.New("the image reference is not valid")
	var r Reference
	rest := image
	first, after, found := strings.Cut(image, "/")
	if found && (strings.ContainsAny(first, ".:") || first == "localhost") {
		r.Registry, rest = strings.ToLower(first), after
	} else {
		r.Registry = dockerHub
	}
	if r.Registry == "index.docker.io" {
		r.Registry = dockerHub
	}
	name, digest, pinned := strings.Cut(rest, "@")
	if i := strings.LastIndexByte(name, ':'); i >= 0 {
		name, r.Reference = name[:i], name[i+1:]
		if !tagPattern.MatchString(r.Reference) {
			return Reference{}, bad
		}
	}
	if pinned {
		if !digestPattern.MatchString(digest) {
			return Reference{}, bad
		}
		r.Reference = digest
	}
	if r.Reference == "" {
		r.Reference = "latest"
	}
	if r.Registry == dockerHub && !strings.Contains(name, "/") {
		name = "library/" + name
	}
	r.Repository = name
	if len(name) > 255 || !repositoryPattern.MatchString(name) || !hostPattern.MatchString(r.Registry) {
		return Reference{}, bad
	}
	return r, nil
}

func ValidHost(host string) bool { return hostPattern.MatchString(host) }

var reserved = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"), netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"), netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.18.0.0/15"), netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"), netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("64:ff9b::/96"), netip.MustParsePrefix("64:ff9b:1::/48"), netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
}

func Public(a netip.Addr) bool {
	a = a.Unmap()
	if !a.IsValid() || !a.IsGlobalUnicast() || a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() {
		return false
	}
	for _, p := range reserved {
		if p.Contains(a) {
			return false
		}
	}
	return true
}

type Client struct {
	http    *http.Client
	allowed map[string]bool
}

func New(allowed []string) *Client {
	resolver := net.DefaultResolver
	dialer := &net.Dialer{Timeout: 10 * time.Second}
	transport := &http.Transport{
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(address)
			if err != nil {
				return nil, err
			}
			found, err := resolver.LookupNetIP(ctx, "ip", host)
			if err != nil || len(found) == 0 {
				return nil, errors.New("the registry name cannot be resolved")
			}
			for _, a := range found {
				if !Public(a) {
					return nil, ErrAddress
				}
			}
			var last error
			for _, a := range found {
				conn, err := dialer.DialContext(ctx, network, net.JoinHostPort(a.Unmap().String(), port))
				if err == nil {
					return conn, nil
				}
				last = err
			}
			return nil, last
		},
		TLSHandshakeTimeout: 10 * time.Second, ResponseHeaderTimeout: perRequest, MaxResponseHeaderBytes: 64 << 10, MaxConnsPerHost: parallel, DisableCompression: true,
	}
	return With(transport, allowed)
}

func With(transport http.RoundTripper, allowed []string) *Client {
	c := &Client{allowed: map[string]bool{}}
	for _, h := range allowed {
		c.allowed[strings.ToLower(h)] = true
	}
	if c.allowed[dockerHub] {
		c.allowed[hubAPI], c.allowed[hubToken] = true, true
	}
	c.http = &http.Client{Transport: transport, Timeout: perRequest, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return c
}

type response struct {
	status int
	header http.Header
	body   []byte
}

func (c *Client) get(ctx context.Context, target *url.URL, accept, token string) (*response, error) {
	if target.Scheme != "https" || target.User != nil || !c.allowed[strings.ToLower(target.Host)] {
		return nil, fmt.Errorf("the host %s is not in the list of allowed registries", evidence.SafeText(target.Host))
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, errors.New("the request cannot be built")
	}
	req.Header.Set("User-Agent", version.Name)
	if accept != "" {
		req.Header.Set("Accept", accept)
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := c.http.Do(req)
	if err != nil {
		switch {
		case ctx.Err() != nil:
			return nil, ctx.Err()
		case errors.Is(err, ErrAddress):
			return nil, ErrAddress
		}
		return nil, errors.New("the registry did not answer")
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxBody+1))
	if err != nil {
		return nil, errors.New("the answer of the registry was interrupted")
	}
	if len(raw) > maxBody {
		return nil, errors.New("the answer of the registry is too large")
	}
	return &response{status: res.StatusCode, header: res.Header, body: raw}, nil
}

const maxRedirects = 3

func (c *Client) follow(ctx context.Context, at *url.URL, accept, token string) (*response, error) {
	res, err := c.get(ctx, at, accept, token)
	for range maxRedirects {
		if err != nil || res.status < 300 || res.status > 399 || res.header.Get("Location") == "" {
			return res, err
		}
		next, bad := at.Parse(res.header.Get("Location"))
		if bad != nil || next.Host == "" {
			return nil, errors.New("the registry sent an unusable redirect")
		}
		if !strings.EqualFold(next.Host, at.Host) {
			token = ""
		}
		at = next
		if res, err = c.get(ctx, at, accept, token); err != nil {
			return nil, fmt.Errorf("the registry redirects the request, and %w", err)
		}
	}
	return res, err
}

const accept = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json, application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"

type manifest struct {
	Manifests []struct {
		Platform struct {
			OS           string `json:"os"`
			Architecture string `json:"architecture"`
		} `json:"platform"`
	} `json:"manifests"`
	Config struct {
		Digest string `json:"digest"`
	} `json:"config"`
}

var parameter = regexp.MustCompile(`([a-zA-Z]+)="([^"]*)"`)

func (c *Client) token(ctx context.Context, challenge, repository string) (string, error) {
	kind, rest, _ := strings.Cut(challenge, " ")
	if !strings.EqualFold(kind, "Bearer") {
		return "", errors.New("the registry needs credentials")
	}
	values := map[string]string{}
	for _, m := range parameter.FindAllStringSubmatch(rest, -1) {
		values[strings.ToLower(m[1])] = m[2]
	}
	realm, err := url.Parse(values["realm"])
	if err != nil || realm.Host == "" {
		return "", errors.New("the registry sent an unusable login address")
	}
	q := url.Values{}
	if values["service"] != "" {
		q.Set("service", values["service"])
	}
	q.Set("scope", "repository:"+repository+":pull")
	realm.RawQuery, realm.Fragment = q.Encode(), ""
	res, err := c.get(ctx, realm, "", "")
	if err != nil {
		return "", err
	}
	var t struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if res.status != http.StatusOK || json.Unmarshal(res.body, &t) != nil || t.Token+t.AccessToken == "" {
		return "", errors.New("the registry needs credentials")
	}
	if t.Token == "" {
		t.Token = t.AccessToken
	}
	if len(t.Token) > 16<<10 || strings.ContainsAny(t.Token, "\r\n") {
		return "", errors.New("the registry sent an unusable token")
	}
	return t.Token, nil
}

func (c *Client) Check(ctx context.Context, image string) contract.ExternalResult {
	out := contract.ExternalResult{Type: contract.ExternalImage, Image: image, Outcome: contract.ExternalInconclusive}
	r, err := Parse(image)
	if err != nil {
		out.Outcome, out.Reason = contract.ExternalFailed, err.Error()
		return out
	}
	host := r.Registry
	if !c.allowed[host] {
		out.Reason = "the registry is not in the list of allowed registries"
		return out
	}
	if host == dockerHub {
		host = hubAPI
	}
	at := &url.URL{Scheme: "https", Host: host, Path: "/v2/" + r.Repository + "/manifests/" + r.Reference}
	res, err := c.follow(ctx, at, accept, "")
	token := ""
	if err == nil && res.status == http.StatusUnauthorized {
		if token, err = c.token(ctx, res.header.Get("WWW-Authenticate"), r.Repository); err == nil {
			res, err = c.follow(ctx, at, accept, token)
		}
	}
	if err != nil {
		out.Reason = evidence.SafeText(err.Error())
		return out
	}
	switch {
	case res.status == http.StatusNotFound:
		out.Outcome, out.Reason = contract.ExternalFailed, "the registry has no such image"
		return out
	case res.status == http.StatusUnauthorized || res.status == http.StatusForbidden:
		out.Reason = "the registry refused an anonymous request"
		return out
	case res.status == http.StatusTooManyRequests:
		out.Reason = "the registry limits the number of requests"
		return out
	case res.status != http.StatusOK:
		out.Reason = fmt.Sprintf("the registry answered with status %d", res.status)
		return out
	}
	var m manifest
	if json.Unmarshal(res.body, &m) != nil || len(m.Manifests) == 0 && m.Config.Digest == "" {
		out.Reason = "the registry sent an unknown manifest format"
		return out
	}
	out.Outcome = contract.ExternalPassed
	seen := map[contract.Platform]bool{}
	for _, item := range m.Manifests {
		p := contract.Platform{OS: item.Platform.OS, Architecture: item.Platform.Architecture}
		if p.OS != "unknown" && platformPattern.MatchString(p.OS) && platformPattern.MatchString(p.Architecture) && !seen[p] {
			if len(seen) == maxPlatforms {
				return contract.ExternalResult{Type: out.Type, Image: image, Outcome: contract.ExternalInconclusive, Reason: "the registry named too many platforms"}
			}
			seen[p] = true
			out.Platforms = append(out.Platforms, p)
		}
	}
	if len(m.Manifests) == 0 {
		if p, ok := c.config(ctx, host, r.Repository, m.Config.Digest, token); ok {
			out.Platforms = []contract.Platform{p}
		} else {
			out.Reason = "the platform of the image could not be read"
		}
	}
	sort.Slice(out.Platforms, func(i, j int) bool {
		a, b := out.Platforms[i], out.Platforms[j]
		return a.OS+"/"+a.Architecture < b.OS+"/"+b.Architecture
	})
	return out
}

func (c *Client) config(ctx context.Context, host, repository, digest, token string) (contract.Platform, bool) {
	if !digestPattern.MatchString(digest) {
		return contract.Platform{}, false
	}
	at := &url.URL{Scheme: "https", Host: host, Path: "/v2/" + repository + "/blobs/" + digest}
	res, err := c.follow(ctx, at, "", token)
	if err != nil || res.status != http.StatusOK || evidence.DigestBytes(res.body) != digest {
		return contract.Platform{}, false
	}
	var p struct {
		OS           string `json:"os"`
		Architecture string `json:"architecture"`
	}
	if json.Unmarshal(res.body, &p) != nil || !platformPattern.MatchString(p.OS) || !platformPattern.MatchString(p.Architecture) {
		return contract.Platform{}, false
	}
	return contract.Platform{OS: p.OS, Architecture: p.Architecture}, true
}

func (c *Client) All(ctx context.Context, images []string) ([]contract.ExternalResult, error) {
	if len(images) > MaxImages {
		return nil, fmt.Errorf("the input has more than %d different images", MaxImages)
	}
	out := make([]contract.ExternalResult, len(images))
	slots := make(chan struct{}, parallel)
	var wait sync.WaitGroup
	for i, image := range images {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			if ctx.Err() == nil {
				out[i] = c.Check(ctx, image)
			}
		})
	}
	wait.Wait()
	return out, ctx.Err()
}
