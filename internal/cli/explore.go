package cli

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/discovery"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/impact"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/lockin"
	"github.com/naman9271/kubetraverse/internal/matrix"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/packs"
	"github.com/naman9271/kubetraverse/internal/plan"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/remediate"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/simulate"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type sink struct {
	format string
	out    string
	kinds  []string
}

func (s *sink) flags(cmd *cobra.Command, kinds ...string) {
	s.kinds = kinds
	cmd.Flags().StringVar(&s.format, "output", kinds[0], "output format: "+strings.Join(kinds, ", "))
	cmd.Flags().StringVar(&s.out, "out", "", "file to write (default: standard output)")
}

func (s *sink) check() error {
	if err := oneOf("output", s.format, s.kinds...); err != nil {
		return err
	}
	return invalidInput(output.Check(s.out))
}

func (a *App) emit(s *sink, kind, name string, v any, text []byte) error {
	if s.format == "json" {
		if err := a.conforms(kind, name, v); err != nil {
			return err
		}
		encoded, err := output.JSON(v)
		if err != nil {
			return err
		}
		text = encoded
	}
	return operational(output.Write(s.out, a.Stdout, text))
}

func (a *App) simulateCommand() *cobra.Command {
	var f assessFlags
	var target, patch string
	var s sink
	cmd := &cobra.Command{
		Use:   "simulate --input PATH --target FILE --patch FILE",
		Short: "Calculate what a change to the manifests or the target would do, offline",
		Long: `Simulate applies a change set to copies of the manifests and the profile, and assesses
both versions. Nothing is sent to a cluster and no file is changed. A simulated target
capability is an assumption and is never reported as observed.`,
		Example: `  kubetraverse simulate --input rendered.yaml --target target.json --patch changes.yaml`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := required(cmd.Flags(), "input", "target", "patch"); err != nil {
				return err
			}
			if err := s.check(); err != nil {
				return err
			}
			ctx, cancel, err := deadline(cmd.Context(), f.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			f.targets = []string{target}
			p, err := a.prepare(ctx, cmd, &f)
			if err != nil {
				return err
			}
			changes, err := simulate.Load(ctx, patch)
			if err != nil {
				return invalidInput(err)
			}
			result, err := simulate.Run(ctx, simulate.Options{Assess: p.Options, Changes: changes})
			if err != nil {
				if assess.IsInternal(err) {
					return err
				}
				return invalidInput(err)
			}
			if err := a.emit(&s, contract.KindSimulation, "simulation report", result.Report, report.SimulationText(result.Report)); err != nil {
				return err
			}
			return outcome(result.Report.Policy)
		},
	}
	cmd.Flags().StringVar(&f.input, "input", "", "manifest file or directory, or - for standard input (required)")
	cmd.Flags().StringVar(&target, "target", "", "target profile (required)")
	cmd.Flags().StringVar(&patch, "patch", "", "change set file (required)")
	s.flags(cmd, "text", "json")
	f.common(cmd)
	return cmd
}

type graphFlags struct {
	input     string
	target    string
	namespace string
	timeout   time.Duration
}

func (g *graphFlags) flags(cmd *cobra.Command) {
	cmd.Flags().StringVar(&g.input, "input", "", "manifest file or directory, or - for standard input (required)")
	cmd.Flags().StringVar(&g.target, "target", "", "target profile, to follow classes to the driver or controller behind them")
	cmd.Flags().StringVar(&g.namespace, "namespace", "", "namespace for objects that do not state one")
	cmd.Flags().DurationVar(&g.timeout, "timeout", 5*time.Minute, "deadline for the whole operation, 0 for none")
}

func (a *App) view(ctx context.Context, g *graphFlags) (*impact.Graph, error) {
	if g.namespace != "" {
		if _, err := checkNamespaces([]string{g.namespace}); err != nil {
			return nil, err
		}
	}
	b, err := a.bundle(ctx, g.input, nil)
	if err != nil {
		return nil, err
	}
	var target *facts.Target
	var resolver input.ScopeResolver
	if g.target != "" {
		l, err := profile.Load(ctx, g.target)
		if err != nil {
			return nil, invalidInput(err)
		}
		target = facts.New(l.Profile, a.Now(), 0)
		resolver = target.Resolver()
	}
	if err := b.Normalize(g.namespace, resolver); err != nil {
		return nil, invalidInput(err)
	}
	digest, err := b.Digest()
	if err != nil {
		return nil, err
	}
	return impact.Build(graph.Build(b), target, digest), nil
}

func (a *App) graphCommand() *cobra.Command {
	var g graphFlags
	var format, out string
	cmd := &cobra.Command{
		Use:     "graph --input PATH",
		Short:   "Export the dependency graph of the manifests as JSON or Graphviz",
		Example: `  kubetraverse graph --input rendered.yaml --format dot | dot -Tsvg > graph.svg`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := required(cmd.Flags(), "input"); err != nil {
				return err
			}
			if err := oneOf("format", format, "json", "dot"); err != nil {
				return err
			}
			if err := output.Check(out); err != nil {
				return invalidInput(err)
			}
			ctx, cancel, err := deadline(cmd.Context(), g.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			v, err := a.view(ctx, &g)
			if err != nil {
				return err
			}
			exported := v.Export()
			s := sink{format: format, out: out}
			return a.emit(&s, contract.KindGraph, "dependency graph", exported, impact.DOT(exported))
		},
	}
	g.flags(cmd)
	cmd.Flags().StringVar(&format, "format", "json", "output format: json or dot")
	cmd.Flags().StringVar(&out, "out", "", "file to write (default: standard output)")
	return cmd
}

func (a *App) impactCommand() *cobra.Command {
	var g graphFlags
	var dependency string
	var s sink
	cmd := &cobra.Command{
		Use:   "impact --input PATH [--dependency KIND/NAME]",
		Short: "Show which workloads depend on a class, driver, controller or object",
		Example: `  kubetraverse impact --input rendered.yaml --dependency storageclass/gp2
  kubetraverse impact --input rendered.yaml --target target.json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := required(cmd.Flags(), "input"); err != nil {
				return err
			}
			if err := s.check(); err != nil {
				return err
			}
			ctx, cancel, err := deadline(cmd.Context(), g.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			v, err := a.view(ctx, &g)
			if err != nil {
				return err
			}
			r := v.Ranking()
			if dependency != "" {
				if r, err = v.Impact(dependency); err != nil {
					return invalidInput(err)
				}
			}
			return a.emit(&s, contract.KindImpact, "impact report", r, report.ImpactText(r))
		},
	}
	g.flags(cmd)
	cmd.Flags().StringVar(&dependency, "dependency", "", "dependency to examine, for example storageclass/gp2 (default: rank every external dependency)")
	s.flags(cmd, "text", "json")
	return cmd
}

func pairs(flag string, list []string) (map[string]string, error) {
	out := map[string]string{}
	for _, item := range list {
		from, to, ok := strings.Cut(item, "=")
		if !ok || from == "" || to == "" {
			return nil, invalid("--%s must have the form OLD=NEW", flag)
		}
		if _, dup := out[from]; dup {
			return nil, invalid("--%s names %q twice", flag, evidence.SafeText(from))
		}
		out[from] = to
	}
	return out, nil
}

func (a *App) remediateCommand() *cobra.Command {
	var f assessFlags
	var path, target, format, out string
	var classes, ingress []string
	cmd := &cobra.Command{
		Use:   "remediate --report FILE [--input PATH --target FILE]",
		Short: "Suggest mechanical changes for findings, without applying them",
		Long: `Remediate reads a JSON assessment report and suggests changes where a safe mechanical
change is known. Everything else is listed for a person. With the manifests and the target
profile it also calculates the effect of each change. It never changes a file or a cluster.`,
		Example: `  kubetraverse remediate --report report.json --input rendered.yaml --target target.json
  kubetraverse remediate --report report.json --map-storage-class gp2=standard --format kustomize`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := required(cmd.Flags(), "report"); err != nil {
				return err
			}
			if err := oneOf("format", format, "text", "json", "patch", "kustomize", "changes", "velero"); err != nil {
				return err
			}
			if err := output.Check(out); err != nil {
				return invalidInput(err)
			}
			ctx, cancel, err := deadline(cmd.Context(), f.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			r, err := compare.LoadReport(ctx, path)
			if err != nil {
				return invalidInput(err)
			}
			opts := remediate.Options{Report: r}
			if opts.StorageClasses, err = pairs("map-storage-class", classes); err != nil {
				return err
			}
			if opts.IngressClasses, err = pairs("map-ingress-class", ingress); err != nil {
				return err
			}
			if err := a.remediation(ctx, cmd, &f, target, &opts); err != nil {
				return err
			}
			result, err := remediate.Run(ctx, opts)
			if err != nil {
				if assess.IsInternal(err) {
					return err
				}
				return invalidInput(err)
			}
			if err := a.conforms(contract.KindRemediation, "remediation report", result); err != nil {
				return err
			}
			content, err := remediate.Render(result, format)
			if err != nil {
				return err
			}
			if content == nil {
				content = report.RemediationText(result)
			} else if format != "json" && len(result.Suggestions) == 0 {
				a.note("No mechanical change is suggested. --format text gives the reason for each finding.")
			}
			return operational(output.Write(out, a.Stdout, content))
		},
	}
	s := cmd.Flags()
	s.StringVar(&path, "report", "", "JSON assessment report (required)")
	s.StringVar(&f.input, "input", "", "the assessed manifests, to calculate the effect of the changes")
	s.StringVar(&target, "target", "", "the target profile of the report, to choose replacements and calculate the effect")
	s.StringArrayVar(&classes, "map-storage-class", nil, "replacement for a StorageClass, as OLD=NEW (repeatable)")
	s.StringArrayVar(&ingress, "map-ingress-class", nil, "replacement for an IngressClass, as OLD=NEW (repeatable)")
	s.StringVar(&format, "format", "text", "output format: text, json, patch, kustomize, changes or velero")
	s.StringVar(&out, "out", "", "file to write (default: standard output)")
	f.common(cmd)
	return cmd
}

func (a *App) remediation(ctx context.Context, cmd *cobra.Command, f *assessFlags, target string, opts *remediate.Options) error {
	r := opts.Report
	if target == "" {
		if len(r.Targets) != 1 {
			return invalid("the report has several targets; choose one with --target")
		}
		if f.input != "" {
			return invalid("--input needs --target, to calculate the effect of the changes")
		}
		opts.Target = r.Targets[0].ProfileID
		return nil
	}
	f.targets = []string{target}
	p, err := a.prepare(ctx, cmd, f)
	if err != nil {
		return err
	}
	loaded := p.Targets[0]
	opts.Target, opts.Profile = loaded.Profile.ProfileID, loaded.Profile
	matched := false
	for _, t := range r.Targets {
		if t.ProfileID == opts.Target {
			matched = true
			if t.ProfileDigest != loaded.Digest {
				return invalid("the profile differs from the one in the report; assess again first")
			}
		}
	}
	if !matched {
		return invalid("the report does not contain the target %q", opts.Target)
	}
	if p.Bundle == nil {
		return nil
	}
	if f.namespace == "" {
		p.Namespace = r.Input.DefaultNamespace
	}
	again, err := a.run(ctx, p.Options)
	if err != nil {
		return err
	}
	if again.Input.Digest != r.Input.Digest {
		return invalid("the manifests differ from the ones in the report; assess again first")
	}
	opts.Bundle, opts.Assess = p.Bundle, &p.Options
	return nil
}

func profiles(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, invalid("--targets must be a readable directory")
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".") || !input.ManifestName(e.Name()) || e.IsDir() || e.Type()&fs.ModeSymlink != 0 {
			continue
		}
		out = append(out, filepath.Join(dir, e.Name()))
	}
	sort.Strings(out)
	if len(out) == 0 {
		return nil, invalid("the directory given with --targets has no JSON or YAML file")
	}
	return out, nil
}

const maxTargets = 100

func (a *App) matrixCommand() *cobra.Command {
	var f assessFlags
	var dir string
	var contexts, namespaces []string
	var conn connection
	var nodes, operators bool
	var s sink
	cmd := &cobra.Command{
		Use:   "matrix PATH --targets DIR",
		Short: "Assess one application against several targets",
		Long: `Matrix assesses the manifests once against every profile in a directory, and against live
clusters named with --context. A target that cannot be read or reached is reported as
unavailable and does not affect the results of the others.`,
		Example: `  kubetraverse matrix ./manifests --targets ./profiles
  kubetraverse matrix rendered.yaml --context staging-a --context staging-b --output html --out matrix.html`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := s.check(); err != nil {
				return err
			}
			if len(contexts) > 0 {
				if err := a.live("matrix with --context"); err != nil {
					return err
				}
			}
			files := append([]string{}, f.targets...)
			if dir != "" {
				found, err := profiles(dir)
				if err != nil {
					return err
				}
				files = append(files, found...)
			}
			if len(files)+len(contexts) == 0 {
				return invalid("name at least one target with --targets, --target or --context")
			}
			if len(files)+len(contexts) > maxTargets {
				return invalid("matrix takes at most %d targets", maxTargets)
			}
			scope, err := checkNamespaces(namespaces)
			if err != nil {
				return err
			}
			ctx, cancel, err := deadline(cmd.Context(), f.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			f.input, f.targets = args[0], nil
			if f.declarations != "" {
				return invalid("--declarations cannot be used with matrix; use profile merge for each target")
			}
			p, err := a.prepare(ctx, cmd, &f)
			if err != nil {
				return err
			}
			names, missing := map[string]string{}, []matrix.Missing{}
			for _, file := range files {
				l, err := profile.Load(ctx, file)
				if ctx.Err() != nil {
					return ctx.Err()
				}
				if err != nil {
					missing = append(missing, matrix.Missing{Name: filepath.Base(file), Reason: describe(err)})
					continue
				}
				p.Targets = append(p.Targets, l)
			}
			live, gone, err := a.collect(ctx, &conn, contexts, discovery.Options{Namespaces: scope, IncludeNodes: nodes, IncludeControllers: operators, Now: a.Now}, names)
			if err != nil {
				return err
			}
			p.Targets, missing = append(p.Targets, live...), append(missing, gone...)
			return a.matrix(ctx, p, names, missing, &s)
		},
	}
	cmd.Flags().StringVar(&dir, "targets", "", "directory with target profiles")
	cmd.Flags().StringArrayVar(&f.targets, "target", nil, "target profile (repeatable)")
	cmd.Flags().StringArrayVar(&contexts, "context", nil, "kubeconfig context to read with GET requests (repeatable)")
	cmd.Flags().StringVar(&conn.kubeconfig, "kubeconfig", "", "path to a trusted kubeconfig file (default: KUBECONFIG or ~/.kube/config)")
	cmd.Flags().DurationVar(&conn.requestTimeout, "request-timeout", 15*time.Second, "deadline for a single API request")
	cmd.Flags().BoolVar(&conn.insecure, "allow-insecure-tls", false, "permit contexts that skip TLS verification or use plain http")
	cmd.Flags().StringArrayVar(&namespaces, "collect-namespace", nil, "namespace whose Pod Security labels are read from live targets (repeatable)")
	cmd.Flags().BoolVar(&nodes, "include-nodes", false, "read node platforms from live targets")
	cmd.Flags().BoolVar(&operators, "include-controllers", false, "read the state of well-known controllers from live targets")
	s.flags(cmd, "text", "json", "markdown", "html")
	f.common(cmd)
	return cmd
}

func alias(name string, taken map[string]bool) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-' || r == '.' {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	id := strings.Trim(b.String(), "-.")
	if len(id) > 50 {
		id = strings.Trim(id[:50], "-.")
	}
	if id == "" {
		id = "target"
	}
	base := id
	for i := 2; taken[id]; i++ {
		id = fmt.Sprintf("%s-%d", base, i)
	}
	taken[id] = true
	return id
}

func (a *App) collect(ctx context.Context, conn *connection, contexts []string, plan discovery.Options, names map[string]string) ([]*profile.Loaded, []matrix.Missing, error) {
	type result struct {
		loaded *profile.Loaded
		reason string
	}
	results := make([]result, len(contexts))
	ids := make([]string, len(contexts))
	taken := map[string]bool{}
	for i, name := range contexts {
		ids[i] = alias(name, taken)
	}
	slots := make(chan struct{}, 4)
	var wait sync.WaitGroup
	for i, name := range contexts {
		wait.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			one := *conn
			one.context = name
			options, err := one.options(a)
			if err != nil {
				results[i].reason = describe(err)
				return
			}
			options.Warn = nil
			mine := plan
			mine.ProfileID = ids[i]
			client, err := cluster.Connect(options, mine.Policy())
			if err != nil {
				results[i].reason = describe(err)
				return
			}
			got, err := discovery.Collect(ctx, client, mine)
			if err != nil || got == nil {
				results[i].reason = "the cluster could not be read"
				if err != nil {
					results[i].reason = describe(err)
				}
				return
			}
			results[i].loaded = &profile.Loaded{Profile: got.Profile, Digest: got.Profile.Integrity.Digest, Verified: true}
		})
	}
	wait.Wait()
	if ctx.Err() != nil {
		return nil, nil, ctx.Err()
	}
	var loaded []*profile.Loaded
	var missing []matrix.Missing
	for i, r := range results {
		if r.loaded == nil {
			missing = append(missing, matrix.Missing{Name: contexts[i], Reason: r.reason})
			continue
		}
		names[ids[i]] = contexts[i]
		loaded = append(loaded, r.loaded)
	}
	return loaded, missing, nil
}

func (a *App) matrix(ctx context.Context, p *prepared, names map[string]string, missing []matrix.Missing, s *sink) error {
	if len(p.Targets) == 0 {
		reasons := make([]string, 0, len(missing))
		for _, m := range missing {
			reasons = append(reasons, m.Name+": "+m.Reason)
		}
		return operational(errors.New("no target is available: " + strings.Join(reasons, "; ")))
	}
	r, err := a.run(ctx, p.Options)
	if err != nil {
		return err
	}
	m := matrix.Build(r, names, missing)
	content := report.MatrixText(m)
	switch s.format {
	case "markdown":
		content = report.MatrixMarkdown(m)
	case "html":
		x, err := extras(ctx, r, p, names, missing)
		if err != nil {
			return err
		}
		if content, err = report.HTML(r, x); err != nil {
			return err
		}
	}
	if err := a.emit(s, contract.KindMatrix, "matrix report", m, content); err != nil {
		return err
	}
	if err := outcome(r.Policy); err != nil {
		return err
	}
	if len(missing) > 0 {
		return operational(fmt.Errorf("%d targets were not assessed", len(missing)))
	}
	return nil
}

func locate(value, dir string) (string, error) {
	if _, err := os.Lstat(value); err == nil {
		return value, nil
	}
	if dir != "" && profile.ValidID(value) {
		for _, ext := range []string{".json", ".yaml", ".yml"} {
			path := filepath.Join(dir, value+ext)
			if _, err := os.Lstat(path); err == nil {
				return path, nil
			}
		}
	}
	return "", invalid("the profile %q was not found; give a file, or a name together with --profiles", evidence.SafeText(value))
}

func (a *App) planCommand() *cobra.Command {
	var f assessFlags
	var target, dir string
	var s sink
	cmd := &cobra.Command{
		Use:   "plan --input PATH --target NAME [--source NAME]",
		Short: "Order the preparation tasks for a move to another cluster",
		Long: `Plan turns an assessment into ordered tasks for people: what to find out, what to provide
on the target, what to change, which data to copy and how to check the result. It starts no
tool and changes no cluster.`,
		Example: `  kubetraverse plan --input rendered.yaml --profiles ./profiles --source eks --target selfhosted`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := required(cmd.Flags(), "input", "target"); err != nil {
				return err
			}
			if err := s.check(); err != nil {
				return err
			}
			ctx, cancel, err := deadline(cmd.Context(), f.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			path, err := locate(target, dir)
			if err != nil {
				return err
			}
			f.targets = []string{path}
			if f.source != "" {
				if f.source, err = locate(f.source, dir); err != nil {
					return err
				}
			}
			p, err := a.prepare(ctx, cmd, &f)
			if err != nil {
				return err
			}
			r, err := a.run(ctx, p.Options)
			if err != nil {
				return err
			}
			source := ""
			if p.Source != nil {
				source = p.Source.Profile.ProfileID
			}
			m := plan.Build(r, graph.Build(p.Bundle), source, a.Now())
			content := report.PlanText(m)
			if s.format == "markdown" {
				content = report.PlanMarkdown(m)
			}
			return a.emit(&s, contract.KindPlan, "migration plan", m, content)
		},
	}
	cmd.Flags().StringVar(&f.input, "input", "", "manifest file or directory, or - for standard input (required)")
	cmd.Flags().StringVar(&target, "target", "", "target profile, as a file or as a name in the directory of --profiles (required)")
	cmd.Flags().StringVar(&dir, "profiles", "", "directory with profiles, to use names for --source and --target")
	s.flags(cmd, "text", "json", "markdown")
	f.common(cmd)
	return cmd
}

func (a *App) badgeCommand() *cobra.Command {
	var path, target, out string
	cmd := &cobra.Command{
		Use:   "badge --report FILE --out FILE",
		Short: "Draw an SVG badge that names its target, date and limits",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := required(cmd.Flags(), "report"); err != nil {
				return err
			}
			if err := output.Check(out); err != nil {
				return invalidInput(err)
			}
			r, err := compare.LoadReport(cmd.Context(), path)
			if err != nil {
				return invalidInput(err)
			}
			content, err := report.Badge(r, target)
			if err != nil {
				return invalidInput(err)
			}
			return operational(output.Write(out, a.Stdout, content))
		},
	}
	cmd.Flags().StringVar(&path, "report", "", "JSON assessment report (required)")
	cmd.Flags().StringVar(&target, "target", "", "profile ID, when the report has several targets")
	cmd.Flags().StringVar(&out, "out", "", "SVG file to write (default: standard output)")
	return cmd
}

func (a *App) scanCommand() *cobra.Command {
	var f assessFlags
	var target string
	var s sink
	cmd := &cobra.Command{
		Use:   "scan PATH [--rules DIR] [--target FILE]",
		Short: "List provider dependencies, and check custom rules without a target",
		Long: `Scan needs no target. It lists where the manifests depend on one cloud provider and
evaluates the rules of a rule pack on the manifests. Rules that ask about the target stay
unknown. With --target it does the same as assess.`,
		Example: `  kubetraverse scan ./manifests --rules ./custom-rules`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := s.check(); err != nil {
				return err
			}
			ctx, cancel, err := deadline(cmd.Context(), f.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			f.input = args[0]
			if target != "" {
				f.targets = []string{target}
			}
			p, err := a.prepare(ctx, cmd, &f)
			if err != nil {
				return err
			}
			if target != "" {
				r, err := a.run(ctx, p.Options)
				if err != nil {
					return err
				}
				content := report.Text(r, report.TextOptions{Verbose: a.verbose})
				if err := a.emit(&s, contract.KindReport, "assessment report", r, content); err != nil {
					return err
				}
				return outcome(r.Policy)
			}
			return a.scan(ctx, p, &s)
		},
	}
	cmd.Flags().StringVar(&target, "target", "", "target profile, to run a complete assessment")
	s.flags(cmd, "text", "json")
	f.common(cmd)
	return cmd
}

func (a *App) scan(ctx context.Context, p *prepared, s *sink) error {
	coverage := map[contract.Section]contract.Coverage{}
	for _, section := range contract.Sections() {
		coverage[section] = contract.CoverageNotCollected
	}
	blank := &contract.Profile{SchemaVersion: contract.SchemaVersion, Kind: contract.KindProfile, ProfileID: "no-target", Origin: contract.OriginDeclared, CollectedAt: p.Now.UTC().Format(assess.TimeLayout), CollectorVersion: version.Version, Coverage: coverage}
	p.Targets = []*profile.Loaded{{Profile: blank}}
	p.Rules = nil
	if p.pack != nil {
		p.Rules = p.pack.Rules
	}
	if p.Rules == nil {
		p.Rules = packs.None()
	}
	r, err := a.run(ctx, p.Options)
	if err != nil {
		return err
	}
	out := &contract.ScanReport{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindScan, Tool: version.Tool(), InputDigest: r.Input.Digest, Objects: r.Input.Objects,
		ProviderDependencies: lockin.Of(graph.Build(p.Bundle)), RulePacks: p.Packs, Findings: r.Findings, Policy: r.Policy,
		Limitations: []string{
			"No target was assessed. This result says nothing about compatibility with a cluster.",
			"Provider dependencies are recognised by names that the providers publish. A setting with another name is not found.",
		},
	}
	if out.ProviderDependencies == nil {
		out.ProviderDependencies = []contract.ProviderDependency{}
	}
	if out.RulePacks == nil {
		out.RulePacks = []contract.PassportPack{}
	}
	if err := a.emit(s, contract.KindScan, "scan report", out, report.ScanText(out)); err != nil {
		return err
	}
	return outcome(out.Policy)
}
