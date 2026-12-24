package run

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

const ClusterPrefix = "ktsandbox-"

var nodeImagePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9./_-]{0,200}(:[A-Za-z0-9._-]{1,128})?(@sha256:[0-9a-f]{64})?$`)

func ValidNodeImage(image string) bool { return nodeImagePattern.MatchString(image) }

var active atomic.Int32

func Active() bool { return active.Load() > 0 }

type Cluster struct {
	Name       string
	Kubeconfig string
	Context    string

	dir    string
	kind   *Program
	docker *Program

	created bool
	removed bool
}

func Prepare(ctx context.Context) (*Cluster, error) {
	env := []string{"DOCKER_HOST", "DOCKER_CONTEXT", "DOCKER_CONFIG", "DOCKER_TLS_VERIFY", "DOCKER_CERT_PATH", "XDG_RUNTIME_DIR", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY", "http_proxy", "https_proxy", "no_proxy"}
	kind, err := Find("kind", env...)
	if err != nil {
		return nil, err
	}
	docker, err := Find("docker", env...)
	if err != nil {
		return nil, err
	}
	if err := local(ctx, docker); err != nil {
		return nil, err
	}
	raw := make([]byte, 6)
	if _, err := rand.Read(raw); err != nil {
		return nil, errors.New("no random cluster name could be made")
	}
	c := &Cluster{Name: ClusterPrefix + hex.EncodeToString(raw), kind: kind.With("KIND_EXPERIMENTAL_PROVIDER=docker"), docker: docker}
	c.Context = "kind-" + c.Name
	if c.dir, err = os.MkdirTemp("", "kubetraverse-sandbox-"); err != nil {
		return nil, errors.New("no temporary directory could be made")
	}
	c.Kubeconfig = filepath.Join(c.dir, "kubeconfig")
	active.Add(1)
	return c, nil
}

func (c *Cluster) Create(ctx context.Context, nodeImage string) error {
	c.created = true
	args := []string{"create", "cluster", "--name", c.Name, "--kubeconfig", c.Kubeconfig, "--wait", "180s", "--quiet"}
	if nodeImage != "" {
		args = append(args, "--image", nodeImage)
	}
	_, err := c.kind.Output(ctx, nil, 1<<20, args...)
	return err
}

func local(ctx context.Context, docker *Program) error {
	host := os.Getenv("DOCKER_HOST")
	if host == "" {
		out, err := docker.Output(ctx, nil, 1<<16, "context", "inspect", "--format", "{{.Endpoints.docker.Host}}")
		if err != nil {
			return err
		}
		host = strings.TrimSpace(string(out))
	}
	if !strings.HasPrefix(host, "unix://") {
		return errors.New("the sandbox needs a local Docker engine, and the current one is not reached through a local socket")
	}
	return nil
}

func (c *Cluster) Kubectl(ctx context.Context, stdin []byte, limit int, args ...string) ([]byte, error) {
	full := []string{"exec", "-i", c.Name + "-control-plane", "kubectl", "--kubeconfig", "/etc/kubernetes/admin.conf", "--request-timeout", "30s"}
	return c.docker.Output(ctx, bytes.NewReader(stdin), limit, append(full, args...)...)
}

const removalAttempts = 3

func (c *Cluster) Remove(ctx context.Context) error {
	if c.removed {
		return nil
	}
	defer func() {
		if !c.removed {
			c.removed = true
			active.Add(-1)
		}
	}()
	defer func() { _ = os.RemoveAll(c.dir) }()
	if !c.created {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 2*time.Minute)
	defer cancel()
	var err error
	for range removalAttempts {
		if err = c.remove(ctx); err == nil || ctx.Err() != nil {
			break
		}
	}
	return err
}

func (c *Cluster) remove(ctx context.Context) error {
	_, first := c.kind.Output(ctx, nil, 1<<20, "delete", "cluster", "--name", c.Name, "--kubeconfig", c.Kubeconfig)
	out, err := c.kind.Output(ctx, nil, 1<<20, "get", "clusters", "--quiet")
	if err != nil {
		if first != nil {
			err = first
		}
		return fmt.Errorf("%w; check it with: kind delete cluster --name %s", err, c.Name)
	}
	for _, name := range strings.Fields(string(out)) {
		if name == c.Name {
			return errors.New("the sandbox cluster " + c.Name + " still exists; remove it with: kind delete cluster --name " + c.Name)
		}
	}
	return nil
}
