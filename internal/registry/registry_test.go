package registry_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/registry"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const index = `{"manifests":[{"platform":{"os":"linux","architecture":"arm64"}},{"platform":{"os":"linux","architecture":"amd64"}},{"platform":{"os":"linux","architecture":"amd64"}},{"platform":{"os":"unknown","architecture":"unknown"}}]}`

func digest(body string) string {
	sum := sha256.Sum256([]byte(body))
	return "sha256:" + hex.EncodeToString(sum[:])
}

type answer struct {
	status int
	body   string
	header map[string]string
}

type fake struct {
	t       *testing.T
	answers map[string]answer
	seen    []string
	auth    []string
}

func (f *fake) RoundTrip(r *http.Request) (*http.Response, error) {
	key := r.URL.Host + r.URL.Path
	f.seen, f.auth = append(f.seen, r.URL.String()), append(f.auth, r.Header.Get("Authorization"))
	if r.Method != http.MethodGet || r.URL.Scheme != "https" {
		f.t.Errorf("unexpected request %s %s", r.Method, r.URL)
	}
	if token := r.Header.Get("Authorization"); token != "" {
		if a, ok := f.answers[key+" "+token]; ok {
			return f.reply(r, a), nil
		}
	}
	a, ok := f.answers[key]
	if !ok {
		return nil, errors.New("connection refused by secret-internal-name")
	}
	return f.reply(r, a), nil
}

func (f *fake) reply(r *http.Request, a answer) *http.Response {
	h := http.Header{}
	for k, v := range a.header {
		h.Set(k, v)
	}
	return &http.Response{StatusCode: a.status, Header: h, Body: io.NopCloser(strings.NewReader(a.body)), Request: r}
}

func platforms(r contract.ExternalResult) string {
	var out []string
	for _, p := range r.Platforms {
		out = append(out, p.OS+"/"+p.Architecture)
	}
	return strings.Join(out, " ")
}

func TestParse(t *testing.T) {
	d := digest("x")
	cases := []struct{ image, want string }{
		{"nginx", "docker.io library/nginx latest"},
		{"nginx:1.29", "docker.io library/nginx 1.29"},
		{"index.docker.io/team/app", "docker.io team/app latest"},
		{"ghcr.io/team/app:v1@" + d, "ghcr.io team/app " + d},
		{"localhost:5000/app", "localhost:5000 app latest"},
		{"GHCR.io/team/app", "ghcr.io team/app latest"},
		{"", ""}, {"Nginx", ""}, {"nginx:", ""}, {"nginx@sha256:12", ""}, {"ghcr.io/../x", ""}, {"ghcr.io/a?b=c", ""}, {"a b", ""}, {"user@host.io/x", ""},
	}
	for _, c := range cases {
		r, err := registry.Parse(c.image)
		got := ""
		if err == nil {
			got = r.Registry + " " + r.Repository + " " + r.Reference
		}
		if got != c.want {
			t.Errorf("%q: want %q, got %q", c.image, c.want, got)
		}
	}
}

func TestOnlyPublicAddresses(t *testing.T) {
	for _, a := range []string{"127.0.0.1", "10.1.2.3", "172.16.0.1", "192.168.1.1", "169.254.169.254", "0.0.0.0", "100.64.0.1", "198.18.0.1", "224.0.0.1", "240.0.0.1", "255.255.255.255", "::1", "::", "fe80::1", "fc00::1", "::ffff:10.0.0.1", "::ffff:169.254.169.254", "64:ff9b::a00:1", "2002:a00:1::", "2001::1", "fd00:ec2::254"} {
		if registry.Public(netip.MustParseAddr(a)) {
			t.Errorf("%s must be refused", a)
		}
	}
	for _, a := range []string{"1.1.1.1", "140.82.121.33", "2606:4700::1111", "::ffff:1.1.1.1"} {
		if !registry.Public(netip.MustParseAddr(a)) {
			t.Errorf("%s must be accepted", a)
		}
	}
	if registry.Public(netip.Addr{}) {
		t.Error("an empty address must be refused")
	}
}

func TestPrivateAddressIsNotContacted(t *testing.T) {
	got := registry.New([]string{"localhost:1"}).Check(context.Background(), "localhost:1/app:v1")
	if got.Outcome != contract.ExternalInconclusive || got.Reason != registry.ErrAddress.Error() {
		t.Fatalf("%+v", got)
	}
}

func manyPlatforms() string {
	var items []string
	for i := range 65 {
		items = append(items, fmt.Sprintf(`{"platform":{"os":"linux","architecture":"a%d"}}`, i))
	}
	return `{"manifests":[` + strings.Join(items, ",") + `]}`
}

func TestCheck(t *testing.T) {
	config := `{"os":"linux","architecture":"s390x"}`
	single := `{"config":{"digest":"` + digest(config) + `"}}`
	challenge := map[string]string{"WWW-Authenticate": `Bearer realm="https://auth.example.io/token?x=1",service="example",scope="repository:other:push"`}
	at := "example.io/v2/team/app/manifests/v1"
	blob := "example.io/v2/team/app/blobs/" + digest(config)
	cases := []struct {
		name      string
		answers   map[string]answer
		outcome   contract.ExternalOutcome
		platforms string
		reason    string
	}{
		{"an index", map[string]answer{at: {200, index, nil}}, contract.ExternalPassed, "linux/amd64 linux/arm64", ""},
		{"one image", map[string]answer{at: {200, single, nil}, blob: {200, config, nil}}, contract.ExternalPassed, "linux/s390x", ""},
		{"a blob on allowed storage", map[string]answer{at: {200, single, nil}, blob: {307, "", map[string]string{"Location": "https://store.example.io/x?sig=1"}}, "store.example.io/x": {200, config, nil}}, contract.ExternalPassed, "linux/s390x", ""},
		{"a blob on another host", map[string]answer{at: {200, single, nil}, blob: {307, "", map[string]string{"Location": "https://evil.example.com/x"}}}, contract.ExternalPassed, "", "could not be read"},
		{"a blob without TLS", map[string]answer{at: {200, single, nil}, blob: {307, "", map[string]string{"Location": "http://store.example.io/x"}}}, contract.ExternalPassed, "", "could not be read"},
		{"a changed blob", map[string]answer{at: {200, single, nil}, blob: {200, `{"os":"linux","architecture":"amd64"}`, nil}}, contract.ExternalPassed, "", "could not be read"},
		{"a login", map[string]answer{at: {401, "", challenge}, "auth.example.io/token": {200, `{"access_token":"abc"}`, nil}, at + " Bearer abc": {200, index, nil}}, contract.ExternalPassed, "linux/amd64 linux/arm64", ""},
		{"a login that is still refused", map[string]answer{at: {401, "", challenge}, "auth.example.io/token": {200, `{"token":"abc"}`, nil}}, contract.ExternalInconclusive, "", "refused an anonymous request"},
		{"a login on another host", map[string]answer{at: {401, "", map[string]string{"WWW-Authenticate": `Bearer realm="https://evil.example.com/token"`}}}, contract.ExternalInconclusive, "", "not in the list"},
		{"a login without TLS", map[string]answer{at: {401, "", map[string]string{"WWW-Authenticate": `Bearer realm="http://auth.example.io/token"`}}}, contract.ExternalInconclusive, "", "not in the list"},
		{"a login with a password", map[string]answer{at: {401, "", map[string]string{"WWW-Authenticate": `Basic realm="x"`}}}, contract.ExternalInconclusive, "", "needs credentials"},
		{"a login without an address", map[string]answer{at: {401, "", map[string]string{"WWW-Authenticate": `Bearer realm="::"`}}}, contract.ExternalInconclusive, "", "unusable login address"},
		{"a login without a token", map[string]answer{at: {401, "", challenge}, "auth.example.io/token": {200, `{}`, nil}}, contract.ExternalInconclusive, "", "needs credentials"},
		{"a token with a line break", map[string]answer{at: {401, "", challenge}, "auth.example.io/token": {200, `{"token":"a\nb"}`, nil}}, contract.ExternalInconclusive, "", "unusable token"},
		{"platforms that are not names", map[string]answer{at: {200, `{"manifests":[{"platform":{"os":"linux\\nx","architecture":"amd64"}},{"platform":{"os":"linux","architecture":"` + strings.Repeat("a", 80) + `"}}]}`, nil}}, contract.ExternalPassed, "", ""},
		{"too many platforms", map[string]answer{at: {200, manyPlatforms(), nil}}, contract.ExternalInconclusive, "", "too many platforms"},
		{"no such image", map[string]answer{at: {404, "", nil}}, contract.ExternalFailed, "", "no such image"},
		{"no permission", map[string]answer{at: {403, "", nil}}, contract.ExternalInconclusive, "", "refused"},
		{"too many requests", map[string]answer{at: {429, "", nil}}, contract.ExternalInconclusive, "", "limits"},
		{"a server error", map[string]answer{at: {503, "", nil}}, contract.ExternalInconclusive, "", "status 503"},
		{"a redirect to an allowed host", map[string]answer{at: {307, "", map[string]string{"Location": "https://store.example.io/x"}}, "store.example.io/x": {200, index, nil}}, contract.ExternalPassed, "linux/amd64 linux/arm64", ""},
		{"a redirect to another host", map[string]answer{at: {307, "", map[string]string{"Location": "https://other.example.com/x"}}}, contract.ExternalInconclusive, "", "the host other.example.com is not in the list"},
		{"a redirect to nowhere", map[string]answer{at: {307, "", nil}}, contract.ExternalInconclusive, "", "status 307"},
		{"an unusable redirect", map[string]answer{at: {307, "", map[string]string{"Location": "https:///x"}}}, contract.ExternalInconclusive, "", "unusable redirect"},
		{"a redirect after a login", map[string]answer{at: {401, "", challenge}, "auth.example.io/token": {200, `{"token":"abc"}`, nil}, at + " Bearer abc": {307, "", map[string]string{"Location": "https://store.example.io/x"}}, "store.example.io/x": {200, index, nil}}, contract.ExternalPassed, "linux/amd64 linux/arm64", ""},
		{"an unknown format", map[string]answer{at: {200, `<html>`, nil}}, contract.ExternalInconclusive, "", "unknown manifest format"},
		{"an empty document", map[string]answer{at: {200, `{}`, nil}}, contract.ExternalInconclusive, "", "unknown manifest format"},
		{"an oversized answer", map[string]answer{at: {200, strings.Repeat("x", 5<<20), nil}}, contract.ExternalInconclusive, "", "too large"},
		{"no answer", nil, contract.ExternalInconclusive, "", "did not answer"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := &fake{t: t, answers: c.answers}
			got := registry.With(f, []string{"example.io", "auth.example.io", "Store.example.io"}).Check(context.Background(), "example.io/team/app:v1")
			if got.Outcome != c.outcome || platforms(got) != c.platforms || !strings.Contains(got.Reason, c.reason) || c.reason == "" && got.Reason != "" {
				t.Fatalf("%+v", got)
			}
			for i, url := range f.seen {
				if strings.Contains(url, "evil") || strings.Contains(url, "push") {
					t.Errorf("unexpected request %s", url)
				}
				if f.auth[i] != "" && !strings.HasPrefix(url, "https://example.io/") {
					t.Errorf("the token was sent to %s", url)
				}
			}
			if strings.Contains(got.Reason, "secret-internal-name") {
				t.Error("the reason repeats the network error")
			}
		})
	}
}

func TestDockerHubUsesItsOwnHosts(t *testing.T) {
	f := &fake{t: t, answers: map[string]answer{
		"registry-1.docker.io/v2/library/nginx/manifests/latest": {401, "", map[string]string{"WWW-Authenticate": `Bearer realm="https://auth.docker.io/token",service="registry.docker.io"`}},
		"auth.docker.io/token": {200, `{"token":"abc"}`, nil},
		"registry-1.docker.io/v2/library/nginx/manifests/latest Bearer abc": {200, index, nil},
	}}
	if got := registry.With(f, []string{"docker.io"}).Check(context.Background(), "nginx"); got.Outcome != contract.ExternalPassed {
		t.Fatalf("%+v %v", got, f.seen)
	}
}

func TestAll(t *testing.T) {
	f := &fake{t: t, answers: map[string]answer{}}
	c := registry.With(f, nil)
	got, err := c.All(context.Background(), []string{"ghcr.io/a/b", "BAD"})
	if err != nil || len(f.seen) != 0 {
		t.Fatalf("%v, requests %v", err, f.seen)
	}
	if got[0].Outcome != contract.ExternalInconclusive || !strings.Contains(got[0].Reason, "not in the list") || got[1].Outcome != contract.ExternalFailed {
		t.Fatalf("%+v", got)
	}
	many := make([]string, registry.MaxImages+1)
	for i := range many {
		many[i] = fmt.Sprintf("ghcr.io/a/b%d", i)
	}
	if _, err := c.All(context.Background(), many); err == nil {
		t.Error("the number of images is not limited")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.All(ctx, []string{"ghcr.io/a/b"}); !errors.Is(err, context.Canceled) {
		t.Errorf("want a cancellation, got %v", err)
	}
	if !registry.ValidHost("ghcr.io") || !registry.ValidHost("localhost:5000") || registry.ValidHost("https://ghcr.io") || registry.ValidHost("a/b") {
		t.Error("host names are not checked")
	}
}

func TestRegistryOutsideTheListIsNotContacted(t *testing.T) {
	f := &fake{t: t}
	got := registry.With(f, []string{"example.io"}).Check(context.Background(), "other.example.com/app:v1")
	if got.Outcome != contract.ExternalInconclusive || !strings.Contains(got.Reason, "list of allowed registries") || len(f.seen) != 0 {
		t.Errorf("%+v, requests %v", got, f.seen)
	}
}
