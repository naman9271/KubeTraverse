package cli

import (
	"context"
	"time"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/config"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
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
	failOn       string
	unknown      string
	maxAge       time.Duration
	timeout      time.Duration
	graph        bool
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
	s.StringVar(&f.source, "source", "", "source profile, to compare source and target capabilities")
	s.StringVar(&f.declarations, "declarations", "", "declarations to apply to a single target for this run")
	s.StringVar(&f.validation, "validation", "", "dry-run validation report for one of the targets")
	s.StringVar(&f.baseline, "baseline", "", "earlier JSON report; only findings that are not in it affect the exit code")
	s.StringVar(&f.config, "config", "", "configuration file")
	s.StringVar(&f.namespace, "namespace", "", "namespace for objects that do not state one")
	s.StringVar(&f.format, "output", "text", "output format: text, json, sarif or markdown")
	s.StringVar(&f.out, "out", "", "report file to write (default: standard output)")
	s.StringVar(&f.failOn, "fail-on", assess.FailOnBlocker, "lowest severity of confirmed findings that fails the run: blocker, warning or never")
	s.StringVar(&f.unknown, "unknown-policy", assess.UnknownReport, "report unknown results, or fail on those of warning severity or higher: report or fail")
	s.DurationVar(&f.maxAge, "max-evidence-age", 0, "treat observed evidence older than this as unknown, for example 168h")
	s.DurationVar(&f.timeout, "timeout", 5*time.Minute, "deadline for the whole assessment, 0 for none")
	s.BoolVar(&f.graph, "include-graph", false, "add the dependency graph to JSON output")
	return cmd
}

func (f *assessFlags) apply(cmd *cobra.Command, c *config.Config) error {
	if c == nil {
		return nil
	}
	set := cmd.Flags().Changed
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

func (f *assessFlags) check(cmd *cobra.Command) error {
	if err := required(cmd.Flags(), "input", "target"); err != nil {
		return err
	}
	if err := oneOf("output", f.format, "text", "json", "sarif", "markdown"); err != nil {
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

func (a *App) assess(cmd *cobra.Command, f assessFlags) error {
	if cmd.Flags().Changed("offline") && !a.offline {
		return invalid("assessment is always offline; --offline=false is not supported")
	}
	ctx, cancel, err := deadline(cmd.Context(), f.timeout)
	if err != nil {
		return err
	}
	defer cancel()
	var settings *config.Config
	if f.config != "" {
		if settings, err = config.Load(ctx, f.config); err != nil {
			return invalidInput(err)
		}
	}
	if err := f.apply(cmd, settings); err != nil {
		return err
	}
	if err := f.check(cmd); err != nil {
		return err
	}
	opts := assess.Options{Namespace: f.namespace, FailOn: f.failOn, UnknownPolicy: f.unknown, MaxAge: f.maxAge, Now: a.Now(), IncludeGraph: f.graph}
	if settings != nil {
		opts.Mappings, opts.Exclusions, opts.Suppressions = settings.StorageClassMappings, settings.Exclusions, settings.Suppressions
	}
	if err := f.load(ctx, &opts); err != nil {
		return err
	}
	if opts.Bundle, err = input.Load(ctx, input.Options{Path: f.input, Stdin: a.Stdin, Limits: settings.InputLimits()}); err != nil {
		return invalidInput(err)
	}
	a.debug("input: objects %d, files %d", len(opts.Bundle.Objects), len(opts.Bundle.Files))
	result, err := assess.Run(ctx, opts)
	if err != nil {
		if assess.IsInternal(err) {
			return err
		}
		return invalidInput(err)
	}
	if f.format == "json" {
		if err := a.conforms(contract.KindReport, "assessment report", result); err != nil {
			return err
		}
	}
	content, err := render(result, f.format, a.verbose)
	if err != nil {
		return err
	}
	if err := output.Write(f.out, a.Stdout, content); err != nil {
		return operational(err)
	}
	if !result.Policy.Passed {
		return policyFailed(result.Policy.Reasons)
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
	if f.baseline != "" {
		if opts.Baseline, err = compare.LoadReport(ctx, f.baseline); err != nil {
			return invalidInput(err)
		}
	}
	return nil
}

func render(r *contract.Report, format string, verbose bool) ([]byte, error) {
	switch format {
	case "json":
		return output.JSON(r)
	case "sarif":
		return output.JSON(report.SARIF(r, catalog.All()))
	case "markdown":
		return report.Markdown(r), nil
	}
	return report.Text(r, report.TextOptions{Verbose: verbose}), nil
}
