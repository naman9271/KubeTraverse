package cluster

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"flag"
	"io"
	"net"
	"net/http"
	"net/url"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/discovery"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/klog/v2"

	"github.com/naman9271/kubetraverse/internal/safety"
	"github.com/naman9271/kubetraverse/internal/version"
)

type Options struct {
	Kubeconfig       string
	Context          string
	RequestTimeout   time.Duration
	AllowInsecureTLS bool
	Warn             func(string)
	Backoff          safety.Backoff
}

type Client struct {
	Discovery *discovery.DiscoveryClient
	Guard     *safety.Guard
}

type ConfigError struct{ Reason string }

func (e *ConfigError) Error() string { return e.Reason }

var silence = sync.OnceFunc(func() {
	flags := flag.NewFlagSet("klog", flag.ContinueOnError)
	klog.InitFlags(flags)
	_ = flags.Set("logtostderr", "false")
	_ = flags.Set("alsologtostderr", "false")
	_ = flags.Set("stderrthreshold", "FATAL")
	klog.SetOutput(io.Discard)
})

func Load(opts Options) (*rest.Config, error) {
	if opts.Context == "" {
		return nil, &ConfigError{"--context is required; the current context is never used implicitly"}
	}
	rules := clientcmd.NewDefaultClientConfigLoadingRules()
	if opts.Kubeconfig != "" {
		rules = &clientcmd.ClientConfigLoadingRules{ExplicitPath: opts.Kubeconfig}
	}
	rules.WarnIfAllMissing = false
	raw, err := rules.Load()
	if err != nil {
		return nil, &ConfigError{"the kubeconfig could not be loaded; check that the file exists, is readable and is valid"}
	}
	if _, ok := raw.Contexts[opts.Context]; !ok {
		return nil, &ConfigError{"the requested context does not exist in the kubeconfig"}
	}
	cfg, err := clientcmd.NewNonInteractiveClientConfig(*raw, opts.Context, &clientcmd.ConfigOverrides{}, rules).ClientConfig()
	if err != nil {
		return nil, &ConfigError{"the requested context is incomplete or invalid"}
	}
	return cfg, nil
}

func Connect(opts Options, policy safety.Policy) (*Client, error) {
	silence()
	cfg, err := Load(opts)
	if err != nil {
		return nil, err
	}
	return FromConfig(cfg, opts, policy)
}

func loopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func FromConfig(cfg *rest.Config, opts Options, policy safety.Policy) (*Client, error) {
	cfg = rest.CopyConfig(cfg)
	server, _, err := rest.DefaultServerUrlFor(cfg)
	if err != nil {
		return nil, &ConfigError{"the API server address in the kubeconfig is invalid"}
	}
	if !opts.AllowInsecureTLS {
		if cfg.Insecure {
			return nil, &ConfigError{"the context disables TLS verification; fix the certificate configuration or pass --allow-insecure-tls"}
		}
		if server.Scheme != "https" && !loopback(server.Hostname()) {
			return nil, &ConfigError{"the context uses an unencrypted connection; use https or pass --allow-insecure-tls"}
		}
	}
	if opts.Warn != nil && (cfg.ExecProvider != nil || cfg.AuthProvider != nil) {
		opts.Warn("this context runs a credential plugin; use kubeconfig files from trusted sources only")
	}
	if cfg.ExecProvider != nil {
		cfg.ExecProvider.StdinUnavailable = true
	}
	backoff := opts.Backoff
	if backoff == (safety.Backoff{}) {
		backoff = safety.DefaultBackoff()
	}
	var guard *safety.Guard
	base := &url.URL{Scheme: server.Scheme, Host: server.Host, Path: server.Path}
	cfg.Wrap(func(next http.RoundTripper) http.RoundTripper {
		guard = safety.NewGuard(next, base, policy, backoff)
		return guard
	})
	cfg.UserAgent = version.Name + "/" + version.Version
	cfg.Timeout = opts.RequestTimeout
	cfg.QPS = 20
	cfg.Burst = 40
	cfg.WarningHandler = rest.NoWarnings{}
	httpClient, err := rest.HTTPClientFor(cfg)
	if err != nil {
		return nil, &ConfigError{"the client could not be configured from this context; check certificates and credentials"}
	}
	httpClient.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	client, err := discovery.NewDiscoveryClientForConfigAndClient(cfg, httpClient)
	if err != nil {
		return nil, &ConfigError{"the API client could not be created"}
	}
	return &Client{Discovery: client, Guard: guard}, nil
}

func Describe(err error) string {
	var unknownAuthority x509.UnknownAuthorityError
	var hostname x509.HostnameError
	var invalid x509.CertificateInvalidError
	var verification *tls.CertificateVerificationError
	var netErr net.Error
	var opErr *net.OpError
	switch {
	case err == nil:
		return ""
	case errors.Is(err, safety.ErrBlocked):
		return "the request was blocked by the transport guard"
	case errors.Is(err, safety.ErrTooLarge):
		return "the response exceeded the size limit"
	case errors.Is(err, context.Canceled):
		return "the operation was cancelled"
	case errors.Is(err, context.DeadlineExceeded), apierrors.IsTimeout(err), apierrors.IsServerTimeout(err):
		return "the request timed out"
	case apierrors.IsUnauthorized(err):
		return "the credentials were rejected"
	case apierrors.IsForbidden(err):
		return "the credentials do not permit this request"
	case apierrors.IsNotFound(err):
		return "the API is not served"
	case apierrors.IsTooManyRequests(err):
		return "the API server is rate limiting requests"
	case apierrors.IsServiceUnavailable(err):
		return "the API server reported that the service is unavailable"
	case errors.As(err, &unknownAuthority), errors.As(err, &hostname), errors.As(err, &invalid), errors.As(err, &verification):
		return "TLS verification failed"
	case errors.As(err, &netErr) && netErr.Timeout():
		return "the request timed out"
	case errors.As(err, &opErr):
		return "the API server could not be reached"
	}
	var status apierrors.APIStatus
	if errors.As(err, &status) {
		return "the API server returned an error"
	}
	return "the request failed"
}
