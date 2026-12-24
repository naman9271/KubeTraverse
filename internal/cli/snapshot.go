package cli

import (
	"context"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/discovery"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type connection struct {
	kubeconfig     string
	context        string
	requestTimeout time.Duration
	insecure       bool
}

func (c *connection) flags(cmd *cobra.Command) {
	f := cmd.Flags()
	f.StringVar(&c.context, "context", "", "kubeconfig context to use (required; the current context is never assumed)")
	f.StringVar(&c.kubeconfig, "kubeconfig", "", "path to a trusted kubeconfig file (default: KUBECONFIG or ~/.kube/config)")
	f.DurationVar(&c.requestTimeout, "request-timeout", 15*time.Second, "deadline for a single API request")
	f.BoolVar(&c.insecure, "allow-insecure-tls", false, "permit contexts that skip TLS verification or use plain http")
}

func (c *connection) options(a *App) (cluster.Options, error) {
	if c.context == "" {
		return cluster.Options{}, invalid("--context is required; the current context is never used implicitly")
	}
	if c.requestTimeout <= 0 {
		return cluster.Options{}, invalid("--request-timeout must be positive")
	}
	return cluster.Options{
		Kubeconfig:       c.kubeconfig,
		Context:          c.context,
		RequestTimeout:   c.requestTimeout,
		AllowInsecureTLS: c.insecure,
		Backoff:          a.Backoff,
		Warn:             func(s string) { a.note("warning: %s", s) },
	}, nil
}

func defaultProfileID(out string) string {
	base := filepath.Base(out)
	id := strings.ToLower(strings.TrimSuffix(base, filepath.Ext(base)))
	if out == "" || !profile.ValidID(id) {
		return "target"
	}
	return id
}

func parseSections(list []string) ([]contract.Section, error) {
	var out []contract.Section
	for _, name := range list {
		found := false
		for _, s := range contract.Sections() {
			if string(s) == name {
				out, found = append(out, s), true
			}
		}
		if !found {
			known := make([]string, 0, len(contract.Sections()))
			for _, s := range contract.Sections() {
				known = append(known, string(s))
			}
			return nil, invalid("--require must name a profile section: %s", strings.Join(known, ", "))
		}
	}
	return out, nil
}

func (a *App) snapshotCommand() *cobra.Command {
	var (
		conn       connection
		namespaces []string
		require    []string
		out        string
		id         string
		timeout    time.Duration
		nodes      bool
		quotas     bool
		operators  bool
	)
	cmd := &cobra.Command{
		Use:   "snapshot --context NAME",
		Short: "Record the capabilities of a cluster with read-only requests",
		Long: `Snapshot sends GET requests to one API server and writes a sanitised capability profile.
It never reads Secrets, ConfigMaps, Pods or logs, and it never writes to the cluster.
Deployments, DaemonSets and StatefulSets are listed only with --include-controllers.
A section that cannot be read is recorded as such and is never treated as absent.`,
		Example: `  kubetraverse snapshot --context kind-target --namespace demo --out target.json`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.live("snapshot"); err != nil {
				return err
			}
			options, err := conn.options(a)
			if err != nil {
				return err
			}
			scope, err := checkNamespaces(namespaces)
			if err != nil {
				return err
			}
			sections, err := parseSections(require)
			if err != nil {
				return err
			}
			if quotas && len(scope) == 0 {
				return invalid("--include-quotas needs at least one --namespace")
			}
			if id == "" {
				id = defaultProfileID(out)
			}
			if !profile.ValidID(id) {
				return invalid("--profile-id must be a short lowercase alias, for example k3s-staging")
			}
			if err := output.Check(out); err != nil {
				return invalidInput(err)
			}
			ctx, cancel, err := deadline(cmd.Context(), timeout)
			if err != nil {
				return err
			}
			defer cancel()
			plan := discovery.Options{ProfileID: id, Namespaces: scope, IncludeNodes: nodes, IncludeQuotas: quotas, IncludeControllers: operators, Require: sections, Now: a.Now}
			return a.snapshot(ctx, options, plan, out)
		},
	}
	conn.flags(cmd)
	f := cmd.Flags()
	f.StringArrayVar(&namespaces, "namespace", nil, "namespace whose Pod Security labels are recorded (repeatable)")
	f.StringVar(&out, "out", "", "profile file to write (default: standard output)")
	f.StringVar(&id, "profile-id", "", "alias stored in the profile (default: the output file name, else target)")
	f.DurationVar(&timeout, "timeout", time.Minute, "deadline for the whole collection, 0 for none")
	f.BoolVar(&nodes, "include-nodes", false, "add aggregated node platforms, zones, taints, sizes, device resources and topology keys")
	f.BoolVar(&quotas, "include-quotas", false, "add ResourceQuota hard limits of the selected namespaces")
	f.BoolVar(&operators, "include-controllers", false, "add the replica state of well-known controllers and of admission webhook backends")
	f.StringArrayVar(&require, "require", nil, "profile section that must be collected completely (repeatable)")
	return cmd
}

func (a *App) snapshot(ctx context.Context, options cluster.Options, plan discovery.Options, out string) error {
	client, err := cluster.Connect(options, plan.Policy())
	if err != nil {
		return err
	}
	result, failure := discovery.Collect(ctx, client, plan)
	if result == nil {
		return failure
	}
	content, err := output.JSON(result.Profile)
	if err != nil {
		return err
	}
	if err := schema.Validate(contract.KindProfile, result.Profile); err != nil {
		a.debug("%s", describe(err))
		return &exitError{code: ExitInternal, err: errProfileShape}
	}
	if err := output.Write(out, a.Stdout, content); err != nil {
		return operational(err)
	}
	for _, s := range contract.Sections() {
		a.debug("%-22s %s", s, result.Profile.Coverage[s])
	}
	a.debug("requests %d, retries %d, blocked %d", result.Stats.Requests, result.Stats.Retries, result.Stats.Blocked)
	for _, f := range result.Failures {
		a.note("warning: %s is %s: %s", f.Section, f.Coverage, f.Reason)
	}
	if failure != nil {
		a.note("The profile is incomplete. Missing sections are recorded as such.")
		return failure
	}
	if out != "" {
		a.note("Profile %q written. Review it before you share it.", result.Profile.ProfileID)
	}
	return nil
}
