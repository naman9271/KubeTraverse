package cli

import (
	"context"
	"io"
	"time"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/config"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/impact"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/matrix"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/packs"
	"github.com/naman9271/kubetraverse/internal/plan"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/remediate"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type assessFlags struct {
	input        string
	targets      []string
	source       string
	declarations string
	validation   string
	baseline     string
	config       string
	namespace    string
	format       string
	out          string
	mode         string
	evidence     []string
	failOn       string
	unknown      string
	maxAge       time.Duration
	timeout      time.Duration
	graph        bool
	rules        string
}

func (a *App) assessCommand() *cobra.Command {
	var f assessFlags
	cmd := &cobra.Command{
		Use:   "assess --input PATH --target FILE",
		Short: "Check rendered manifests against one or more profiles, offline",
		Long: `Assess reads rendered manifests and capability profiles from disk and never opens a
network connection. Render Helm charts and Kustomize overlays first.`,
		Example: `  kubetraverse assess --input rendered.yaml --target target.json
  helm template demo ./chart | kubetraverse assess --input - --target target.json --output json --out report.json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return a.assess(cmd, f)
		},
	}
	s := cmd.Flags()
	s.StringVar(&f.input, "input", "", "manifest file or directory, or - for standard input (required)")
	s.StringArrayVar(&f.targets, "target", nil, "target profile (required, repeatable)")
	s.StringVar(&f.baseline, "baseline", "", "earlier JSON report; only findings that are not in it affect the exit code")
	s.StringVar(&f.format, "output", "text", "output format: text, json, sarif, markdown or html")
	s.StringVar(&f.out, "out", "", "report file to write (default: standard output)")
	s.BoolVar(&f.graph, "include-graph", false, "add the dependency graph to JSON output")
	f.common(cmd)
	return cmd
}

func (f *assessFlags) common(cmd *cobra.Command) {
	s := cmd.Flags()
	s.StringVar(&f.source, "source", "", "source profile, to compare source and target capabilities")
	s.StringVar(&f.declarations, "declarations", "", "declarations to apply to a single target for this run")
	s.StringVar(&f.validation, "validation", "", "dry-run validation report for one of the targets")
	s.StringVar(&f.config, "config", "", "configuration file")
	s.StringVar(&f.namespace, "namespace", "", "namespace for objects that do not state one")
	s.StringVar(&f.rules, "rules", "", "file or directory with rule packs to add to the built-in rules")
	s.StringArrayVar(&f.evidence, "evidence", nil, "external test evidence, such as a sandbox run or an image check (repeatable)")
	s.StringVar(&f.mode, "mode", assess.ModeStandard, "standard fails on confirmed blockers; strict also fails on confirmed warnings and on every unknown result")
	s.StringVar(&f.failOn, "fail-on", assess.FailOnBlocker, "lowest severity of confirmed findings that fails the run: blocker, warning or never")
	s.StringVar(&f.unknown, "unknown-policy", assess.UnknownReport, "report unknown results, or fail on those of warning severity or higher: report or fail")
	s.DurationVar(&f.maxAge, "max-evidence-age", 0, "treat observed evidence older than this as unknown, for example 168h")
	s.DurationVar(&f.timeout, "timeout", 5*time.Minute, "deadline for the whole assessment, 0 for none")
}

func (f *assessFlags) apply(cmd *cobra.Command, c *config.Config) error {
	if c == nil {
		c = &config.Config{}
	}
	defer func() {
		if f.mode != assess.ModeStrict {
			return
		}
		if c.FailOn == "" && !cmd.Flags().Changed("fail-on") {
			f.failOn = assess.FailOnWarning
		}
		if c.UnknownPolicy == "" && !cmd.Flags().Changed("unknown-policy") {
			f.unknown = assess.UnknownFail
		}
	}()
	set := cmd.Flags().Changed
	if c.Mode != "" && !set("mode") {
		f.mode = c.Mode
	}
	if c.FailOn != "" && !set("fail-on") {
		f.failOn = c.FailOn
	}
	if c.UnknownPolicy != "" && !set("unknown-policy") {
		f.unknown = c.UnknownPolicy
	}
	if c.Namespace != "" && !set("namespace") {
		f.namespace = c.Namespace
	}
	if c.MaxEvidenceAge != "" && !set("max-evidence-age") {
		age, err := time.ParseDuration(c.MaxEvidenceAge)
		if err != nil {
			return invalid("maxEvidenceAge in the configuration is not a valid duration")
		}
		f.maxAge = age
	}
	return nil
}

func (f *assessFlags) check() error {
	if err := oneOf("mode", f.mode, assess.ModeStandard, assess.ModeStrict); err != nil {
		return err
	}
	if err := oneOf("fail-on", f.failOn, assess.FailOnBlocker, assess.FailOnWarning, assess.FailOnNever); err != nil {
		return err
	}
	if err := oneOf("unknown-policy", f.unknown, assess.UnknownReport, assess.UnknownFail); err != nil {
		return err
	}
	if f.maxAge < 0 {
		return invalid("--max-evidence-age must not be negative")
	}
	if f.namespace != "" {
		if _, err := checkNamespaces([]string{f.namespace}); err != nil {
			return err
		}
	}
	if f.declarations != "" && len(f.targets) != 1 {
		return invalid("--declarations can be used with exactly one --target; use profile merge for several targets")
	}
	return invalidInput(output.Check(f.out))
}

type prepared struct {
	assess.Options
	pack     *packs.Set
	settings *config.Config
}

func (a *App) prepare(ctx context.Context, cmd *cobra.Command, f *assessFlags) (*prepared, error) {
	if cmd.Flags().Changed("offline") && !a.offline {
		return nil, invalid("assessment is always offline; --offline=false is not supported")
	}
	p := &prepared{}
	var err error
	if f.config != "" {
		if p.settings, err = config.Load(ctx, f.config); err != nil {
			return nil, invalidInput(err)
		}
	}
	if err := f.apply(cmd, p.settings); err != nil {
		return nil, err
	}
	if err := f.check(); err != nil {
		return nil, err
	}
	if f.rules != "" {
		if p.pack, err = packs.Load(ctx, f.rules); err != nil {
			return nil, invalidInput(err)
		}
	}
	p.Options = assess.Options{
		Namespace: f.namespace, Mode: f.mode, FailOn: f.failOn, UnknownPolicy: f.unknown, MaxAge: f.maxAge, Now: a.Now(), IncludeGraph: f.graph,
		Rules: p.pack.All(), Packs: p.pack.Origin(),
	}
	if p.settings != nil {
		p.Mappings, p.Exclusions, p.Suppressions = p.settings.StorageClassMappings, p.settings.Exclusions, p.settings.Suppressions
	}
	if err := f.load(ctx, &p.Options); err != nil {
		return nil, err
	}
	if f.input != "" {
		if p.Bundle, err = a.bundle(ctx, f.input, p.settings); err != nil {
			return nil, err
		}
	}
	return p, nil
}

func (a *App) bundle(ctx context.Context, path string, settings *config.Config) (*input.Bundle, error) {
	b, err := input.Load(ctx, input.Options{Path: path, Stdin: a.Stdin, Limits: settings.InputLimits()})
	if err != nil {
		return nil, invalidInput(err)
	}
	a.debug("input: objects %d, files %d", len(b.Objects), len(b.Files))
	return b, nil
}

func (a *App) run(ctx context.Context, opts assess.Options) (*contract.Report, error) {
	r, err := assess.Run(ctx, opts)
	if err != nil {
		if assess.IsInternal(err) {
			return nil, err
		}
		return nil, invalidInput(err)
	}
	return r, nil
}

func (a *App) assess(cmd *cobra.Command, f assessFlags) error {
	ctx, cancel, err := deadline(cmd.Context(), f.timeout)
	if err != nil {
		return err
	}
	defer cancel()
	if err := required(cmd.Flags(), "input", "target"); err != nil {
		return err
	}
	if err := oneOf("output", f.format, "text", "json", "sarif", "markdown", "html"); err != nil {
		return err
	}
	p, err := a.prepare(ctx, cmd, &f)
	if err != nil {
		return err
	}
	result, err := a.run(ctx, p.Options)
	if err != nil {
		return err
	}
	if f.format == "json" {
		if err := a.conforms(contract.KindReport, "assessment report", result); err != nil {
			return err
		}
	}
	if f.format == "json" {
		if err := output.Stream(f.out, a.Stdout, func(w io.Writer) error { return output.Report(w, result) }); err != nil {
			return operational(err)
		}
		return outcome(result.Policy)
	}
	content, err := render(ctx, result, f.format, a.verbose, p)
	if err != nil {
		return err
	}
	if err := output.Write(f.out, a.Stdout, content); err != nil {
		return operational(err)
	}
	return outcome(result.Policy)
}

func outcome(p contract.PolicyResult) error {
	if !p.Passed {
		return policyFailed(p.Reasons)
	}
	return nil
}

func (f *assessFlags) load(ctx context.Context, opts *assess.Options) error {
	for _, path := range f.targets {
		l, err := profile.Load(ctx, path)
		if err != nil {
			return invalidInput(err)
		}
		if f.declarations != "" {
			list, err := profile.LoadDeclarations(ctx, f.declarations)
			if err != nil {
				return invalidInput(err)
			}
			merged, err := profile.Merge(l.Profile, list)
			if err != nil {
				return invalidInput(err)
			}
			l = &profile.Loaded{Profile: merged, Digest: merged.Integrity.Digest, Verified: l.Verified}
		}
		opts.Targets = append(opts.Targets, l)
	}
	var err error
	if f.source != "" {
		if opts.Source, err = profile.Load(ctx, f.source); err != nil {
			return invalidInput(err)
		}
	}
	if f.validation != "" {
		if opts.Validation, err = compare.LoadValidation(ctx, f.validation); err != nil {
			return invalidInput(err)
		}
	}
	for _, path := range f.evidence {
		x, err := compare.LoadExternal(ctx, path)
		if err != nil {
			return invalidInput(err)
		}
		opts.External = append(opts.External, x)
	}
	if f.baseline != "" {
		if opts.Baseline, err = compare.LoadReport(ctx, f.baseline); err != nil {
			return invalidInput(err)
		}
	}
	return nil
}

func render(ctx context.Context, r *contract.Report, format string, verbose bool, p *prepared) ([]byte, error) {
	switch format {
	case "sarif":
		return output.JSON(report.SARIF(r, p.Rules))
	case "markdown":
		return report.Markdown(r), nil
	case "html":
		x, err := extras(ctx, r, p, nil, nil)
		if err != nil {
			return nil, err
		}
		return report.HTML(r, x)
	}
	return report.Text(r, report.TextOptions{Verbose: verbose}), nil
}

func extras(ctx context.Context, r *contract.Report, p *prepared, names map[string]string, missing []matrix.Missing) (report.Extras, error) {
	x := report.Extras{Names: names, Matrix: matrix.Build(r, names, missing)}
	g := graph.Build(p.Bundle)
	var target *facts.Target
	if len(p.Targets) == 1 {
		target = facts.New(p.Targets[0].Profile, p.Now, p.MaxAge)
		x.Plan = plan.Build(r, g, "", p.Now)
		var err error
		one := p.Targets[0].Profile
		if x.Remediation, err = remediate.Run(ctx, remediate.Options{Report: r, Target: one.ProfileID, Bundle: p.Bundle, Profile: one, Assess: &p.Options}); err != nil {
			return x, err
		}
	}
	view := impact.Build(g, target, r.Input.Digest)
	x.Impact, x.Graph = view.Ranking(), view.Export()
	return x, nil
}
