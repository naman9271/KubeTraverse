package cli

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/discovery"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/registry"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/run"
	"github.com/naman9271/kubetraverse/internal/sandbox"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func (a *App) imagesCommand() *cobra.Command {
	var path, out, id string
	var allowed []string
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:   "images --input PATH --allow-registry HOST --out FILE",
		Short: "Ask named registries for the images, and record the answer as evidence",
		Long: `Images sends anonymous HTTPS requests to the registries that you name, and to no other
host. It asks for manifests only, never downloads a layer and never uses stored credentials.
Private and local addresses are refused. Give the file to assess with --evidence.
The result describes this machine; the nodes of the target can have other network rules.`,
		Example: `  kubetraverse images --input rendered.yaml --allow-registry docker.io --out images.json`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.live("images"); err != nil {
				return err
			}
			if err := required(cmd.Flags(), "input", "allow-registry"); err != nil {
				return err
			}
			for i, h := range allowed {
				allowed[i] = strings.ToLower(h)
				if !registry.ValidHost(allowed[i]) {
					return invalid("--allow-registry must be a host name, for example ghcr.io")
				}
			}
			if !profile.ValidID(id) {
				return invalid("--id must be a short lowercase name")
			}
			if err := output.Check(out); err != nil {
				return invalidInput(err)
			}
			ctx, cancel, err := deadline(cmd.Context(), timeout)
			if err != nil {
				return err
			}
			defer cancel()
			b, err := a.bundle(ctx, path, nil)
			if err != nil {
				return err
			}
			list := imagesOf(b)
			if len(list) == 0 {
				return invalid("the input has no container images")
			}
			results, err := registry.New(allowed).All(ctx, list)
			if err != nil {
				return invalidInput(err)
			}
			x := &contract.ExternalEvidence{
				SchemaVersion: contract.SchemaVersion, Kind: contract.KindExternal, ID: id, Producer: contract.ExternalProducer{Name: version.Name + " images", Version: version.Version},
				RecordedAt: a.Now().UTC().Format(assess.TimeLayout), Scope: contract.ExternalScope{Description: "anonymous registry requests from the machine that ran the check"}, Results: results,
				Limitations: []string{"The requests came from this machine and not from a node of the target.", "No layer was downloaded, and no signature was checked."},
			}
			s := sink{format: "json", out: out}
			if err := a.emit(&s, contract.KindExternal, "external evidence", x, nil); err != nil {
				return err
			}
			count := map[contract.ExternalOutcome]int{}
			for _, r := range results {
				count[r.Outcome]++
			}
			a.note("Images found: %d, not found: %d, not decided: %d.", count[contract.ExternalPassed], count[contract.ExternalFailed], count[contract.ExternalInconclusive])
			return nil
		},
	}
	cmd.Flags().StringVar(&path, "input", "", "manifest file or directory, or - for standard input (required)")
	cmd.Flags().StringArrayVar(&allowed, "allow-registry", nil, "registry host that may be contacted, and login or storage hosts it needs (required, repeatable)")
	cmd.Flags().StringVar(&id, "id", "images", "ID of the evidence")
	cmd.Flags().StringVar(&out, "out", "", "evidence file to write (default: standard output)")
	cmd.Flags().DurationVar(&timeout, "timeout", 5*time.Minute, "deadline for all requests, 0 for none")
	return cmd
}

func imagesOf(b *input.Bundle) []string {
	seen := map[string]bool{}
	var out []string
	for _, w := range graph.Build(b).Workloads {
		for _, c := range w.Containers {
			if image := input.String(c.Body, "image"); image != "" && !seen[image] {
				seen[image] = true
				out = append(out, image)
			}
		}
	}
	sort.Strings(out)
	return out
}

func (a *App) sandboxCommand() *cobra.Command {
	return group("sandbox", "Try manifests on a disposable local cluster", a.sandboxTest())
}

type sandboxFlags struct {
	fixtures  string
	images    []string
	node      string
	namespace string
	evidence  string
	id        string
	wait      time.Duration
	timeout   time.Duration
	confirmed bool
}

func (a *App) sandboxTest() *cobra.Command {
	var f sandboxFlags
	var s sink
	cmd := &cobra.Command{
		Use:   "test PATH --create-cluster --allow-image IMAGE",
		Short: "Start the workloads on a new kind cluster and compare with the prediction",
		Long: `Test makes a new kind cluster with a random name, sends the chosen manifests to it, waits
for them, and always removes the cluster. It needs kind and Docker. It never uses your
kubeconfig, and it cannot reach another cluster.

Containers run on this machine, so every image must be named with --allow-image, except the
Kubernetes test images. Privileged Pods, host access, Secrets and custom kinds are not sent.
Use --fixtures for StorageClasses, CRDs and other objects that make the cluster resemble
the target. The sandbox does not imitate a cloud provider.`,
		Example: `  kubetraverse sandbox test ./manifests --create-cluster --allow-image nginx:1.29`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := a.live("sandbox test"); err != nil {
				return err
			}
			if !f.confirmed {
				return invalid("sandbox test starts containers on this machine; pass --create-cluster to confirm")
			}
			if err := s.check(); err != nil {
				return err
			}
			if err := output.Check(f.evidence); err != nil {
				return invalidInput(err)
			}
			if f.node != "" && !run.ValidNodeImage(f.node) {
				return invalid("--node-image must be an image reference, for example kindest/node:v1.37.0")
			}
			if !profile.ValidID(f.id) {
				return invalid("--evidence-id must be a short lowercase name")
			}
			if f.wait <= 0 || f.wait > 30*time.Minute {
				return invalid("--wait must be between 1s and 30m")
			}
			if _, err := checkNamespaces([]string{f.namespace}); err != nil {
				return err
			}
			ctx, cancel, err := deadline(cmd.Context(), f.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			return a.sandbox(ctx, args[0], f, &s)
		},
	}
	fl := cmd.Flags()
	fl.BoolVar(&f.confirmed, "create-cluster", false, "confirm that a local cluster may be created and removed (required)")
	fl.StringArrayVar(&f.images, "allow-image", nil, "exact image reference that may run (repeatable)")
	fl.StringVar(&f.fixtures, "fixtures", "", "objects without containers to install first, such as StorageClasses and CRDs")
	fl.StringVar(&f.node, "node-image", "", "kind node image, to choose the Kubernetes version")
	fl.StringVar(&f.namespace, "namespace", "sandbox", "namespace for objects that do not state one")
	fl.StringVar(&f.evidence, "evidence-out", "", "external evidence file to write, for assess --evidence")
	fl.StringVar(&f.id, "evidence-id", "sandbox", "ID of the evidence")
	fl.DurationVar(&f.wait, "wait", 90*time.Second, "how long to wait for the workloads")
	fl.DurationVar(&f.timeout, "timeout", 15*time.Minute, "deadline for the whole test, without the removal of the cluster")
	s.flags(cmd, "text", "json")
	return cmd
}

func Busy() bool { return run.Active() }

func (a *App) sandbox(ctx context.Context, path string, f sandboxFlags, s *sink) (err error) {
	load := func(path string) (*input.Bundle, error) {
		return input.Load(ctx, input.Options{Path: path, Stdin: a.Stdin, Limits: input.DefaultLimits(), RetainRaw: true})
	}
	b, err := load(path)
	if err != nil {
		return invalidInput(err)
	}
	if err := b.Normalize(f.namespace); err != nil {
		return invalidInput(err)
	}
	var fixtures *input.Bundle
	if f.fixtures != "" {
		if fixtures, err = load(f.fixtures); err != nil {
			return invalidInput(err)
		}
		if err := fixtures.Normalize(f.namespace); err != nil {
			return invalidInput(err)
		}
	}
	send, skipped, err := sandbox.Plan(b, f.images)
	if err != nil {
		for o, why := range skipped {
			a.debug("%s: %s", evidence.SafeText(o.Key.String()), why)
		}
		return invalidInput(fmt.Errorf("%w: %s", err, firstReason(skipped)))
	}
	c, err := run.Prepare(ctx)
	if err != nil {
		return operational(err)
	}
	defer func() { _ = c.Remove(ctx) }()
	started := a.Now()
	a.note("Creating the disposable cluster %s.", c.Name)
	var result *contract.SandboxReport
	failure := func() error {
		if err := c.Create(ctx, f.node); err != nil {
			return operational(err)
		}
		if err := sandbox.Fixtures(ctx, c, fixtures); err != nil {
			return operational(err)
		}
		if err := sandbox.EnsureNamespaces(ctx, c, send); err != nil {
			return operational(err)
		}
		predicted, version, digest, err := a.predict(ctx, c, b, f)
		if err != nil {
			return err
		}
		begin := time.Now()
		seen, err := sandbox.Try(ctx, c, send, sandbox.Options{Wait: f.wait})
		if err != nil {
			return operational(err)
		}
		result = sandbox.Report(b, predicted, seen, skipped)
		result.StartedAt = started.UTC().Format(assess.TimeLayout)
		result.WaitedSeconds = int64(time.Since(begin).Seconds())
		result.Cluster = contract.SandboxCluster{Provider: "kind", Name: c.Name, NodeImage: f.node, KubernetesVersion: version, ProfileDigest: digest}
		return nil
	}()
	removal := c.Remove(ctx)
	if removal == nil {
		a.note("Removed the disposable cluster %s.", c.Name)
	}
	if failure != nil {
		if removal != nil {
			a.note("warning: %s", describe(removal))
		}
		return failure
	}
	result.Removed = removal == nil
	if err := a.emit(s, contract.KindSandbox, "sandbox report", result, report.SandboxText(result)); err != nil {
		return err
	}
	if f.evidence != "" {
		x, err := sandbox.Evidence(result, b, f.id)
		if err != nil {
			return operational(err)
		}
		e := sink{format: "json", out: f.evidence}
		if err := a.emit(&e, contract.KindExternal, "external evidence", x, nil); err != nil {
			return err
		}
	}
	if removal != nil {
		return operational(removal)
	}
	if result.Failed > 0 {
		return policyFailed([]string{fmt.Sprintf("%s did not become ready in the sandbox", objects(result.Failed))})
	}
	return nil
}

func firstReason(skipped map[*input.Object]string) string {
	reasons := make([]string, 0, len(skipped))
	for o, why := range skipped {
		reasons = append(reasons, evidence.SafeText(o.Key.String())+": "+why)
	}
	sort.Strings(reasons)
	if len(reasons) == 0 {
		return ""
	}
	return reasons[0]
}

func (a *App) predict(ctx context.Context, c *run.Cluster, b *input.Bundle, f sandboxFlags) (*contract.Report, string, string, error) {
	var scope []string
	seen := map[string]bool{}
	for _, o := range b.Objects {
		if ns := o.Key.Namespace; ns != "" && !seen[ns] {
			seen[ns] = true
			scope = append(scope, ns)
		}
	}
	plan := discovery.Options{ProfileID: "sandbox", Namespaces: scope, IncludeNodes: true, IncludeControllers: true, Now: a.Now}
	client, err := cluster.Connect(cluster.Options{Kubeconfig: c.Kubeconfig, Context: c.Context, RequestTimeout: 15 * time.Second, Backoff: a.Backoff}, plan.Policy())
	if err != nil {
		return nil, "", "", operational(err)
	}
	got, err := discovery.Collect(ctx, client, plan)
	if err != nil {
		return nil, "", "", err
	}
	if got == nil {
		return nil, "", "", operational(errors.New("the sandbox cluster could not be read"))
	}
	r, err := a.run(ctx, assess.Options{Bundle: b, Targets: []*profile.Loaded{{Profile: got.Profile, Digest: got.Profile.Integrity.Digest, Verified: true}}, Namespace: f.namespace, Now: a.Now()})
	if err != nil {
		return nil, "", "", err
	}
	return r, got.Profile.Capabilities.ServerVersion.Value.GitVersion, got.Profile.Integrity.Digest, nil
}
