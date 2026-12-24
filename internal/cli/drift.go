package cli

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/discovery"
	"github.com/naman9271/kubetraverse/internal/drift"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/lockin"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/run"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const workingTree = "working tree"

func checkFailOn(value string) error {
	return oneOf("fail-on", value, assess.FailOnBlocker, assess.FailOnWarning, assess.FailOnNever)
}

func (a *App) driftCommand() *cobra.Command {
	var f assessFlags
	var base, head, baseInput, headInput, target, baseTarget, headTarget, failOn string
	var absolute bool
	var s sink
	cmd := &cobra.Command{
		Use:   "drift --base REVISION [--head REVISION] --input PATH --target FILE",
		Short: "Find portability problems that a change introduces",
		Long: `Drift assesses two states with the same rules and reports what changed: new and resolved
findings, new provider dependencies, lost capabilities, and results that can no longer be
confirmed. The two states can be Git revisions, two manifest paths or two target profiles.
Git is only asked for stored files. Nothing is checked out, and no remote is contacted.`,
		Example: `  kubetraverse drift --base main --head HEAD --input deploy --target target.json
  kubetraverse drift --base-input old.yaml --head-input new.yaml --target target.json
  kubetraverse drift --input deploy --base-target last-month.json --head-target today.json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := s.check(); err != nil {
				return err
			}
			if err := checkFailOn(failOn); err != nil {
				return err
			}
			files := baseInput != "" || headInput != ""
			switch {
			case files && (baseInput == "" || headInput == "" || f.input != "" || base != "" || head != ""):
				return invalid("--base-input and --head-input belong together and replace --input, --base and --head")
			case !files && f.input == "":
				return invalid("--input is required, or --base-input together with --head-input")
			case head != "" && base == "":
				return invalid("--head needs --base")
			}
			if target != "" && (baseTarget != "" || headTarget != "") || target == "" && (baseTarget == "" || headTarget == "") {
				return invalid("give --target, or --base-target together with --head-target")
			}
			if target != "" {
				baseTarget, headTarget = target, target
			}
			if !files && base == "" && baseTarget == headTarget {
				return invalid("nothing to compare: give --base, or two inputs, or two targets")
			}
			if f.input == "-" || baseInput == "-" || headInput == "-" {
				return invalid("drift reads files, not standard input")
			}
			ctx, cancel, err := deadline(cmd.Context(), f.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			path := f.input
			f.input = ""
			f.targets = []string{baseTarget}
			before, err := a.prepare(ctx, cmd, &f)
			if err != nil {
				return err
			}
			f.targets = []string{headTarget}
			after, err := a.prepare(ctx, cmd, &f)
			if err != nil {
				return err
			}
			left, right := drift.Side{Label: baseInput}, drift.Side{Label: headInput}
			if files {
				if before.Bundle, err = a.bundle(ctx, baseInput, before.settings); err != nil {
					return err
				}
				if after.Bundle, err = a.bundle(ctx, headInput, after.settings); err != nil {
					return err
				}
			} else {
				if left, before.Bundle, err = a.revision(ctx, base, path, before); err != nil {
					return err
				}
				if right, after.Bundle, err = a.revision(ctx, head, path, after); err != nil {
					return err
				}
			}
			d, current, err := a.drift(ctx, before, after, left, right, failOn)
			if err != nil {
				return err
			}
			content := report.DriftText(d)
			switch s.format {
			case "markdown":
				content = report.DriftMarkdown(d)
			case "html":
				x, err := extras(ctx, current, after, nil, nil)
				if err != nil {
					return err
				}
				x.Drift = d
				if content, err = report.HTML(current, x); err != nil {
					return err
				}
			}
			if err := a.emit(&s, contract.KindDrift, "drift report", d, content); err != nil {
				return err
			}
			if !d.Passed {
				return policyFailed(d.Reasons)
			}
			if absolute {
				return outcome(current.Policy)
			}
			return nil
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&f.input, "input", "", "manifest file or directory, relative to the current directory when a revision is read")
	fl.StringVar(&base, "base", "", "earlier Git revision")
	fl.StringVar(&head, "head", "", "later Git revision (default: the files in the working tree)")
	fl.StringVar(&baseInput, "base-input", "", "earlier manifests, instead of a Git revision")
	fl.StringVar(&headInput, "head-input", "", "later manifests, instead of a Git revision")
	fl.StringVar(&target, "target", "", "target profile for both states")
	fl.StringVar(&baseTarget, "base-target", "", "earlier target profile")
	fl.StringVar(&headTarget, "head-target", "", "later target profile")
	fl.BoolVar(&absolute, "also-policy", false, "also fail when the later state fails the assessment policy (see --mode, --fail-on-any and --unknown-policy)")
	s.flags(cmd, "text", "json", "markdown", "html")
	f.common(cmd)
	if flag := fl.Lookup("fail-on"); flag != nil {
		flag.Usage = "lowest severity of new confirmed findings that fails the run: blocker, warning or never"
	}
	cmd.PreRunE = func(*cobra.Command, []string) error {
		failOn = f.failOn
		return nil
	}
	return cmd
}

func (a *App) revision(ctx context.Context, revision, path string, p *prepared) (drift.Side, *input.Bundle, error) {
	if revision == "" {
		b, err := a.bundle(ctx, path, p.settings)
		return drift.Side{Label: workingTree}, b, err
	}
	repository, err := run.OpenRepository()
	if err != nil {
		return drift.Side{}, nil, operational(err)
	}
	commit, err := repository.Resolve(ctx, revision)
	if err != nil {
		return drift.Side{}, nil, invalidInput(err)
	}
	files, skipped, err := repository.Files(ctx, commit, path, p.settings.InputLimits())
	if err != nil {
		var exit *run.ExitError
		if errors.As(err, &exit) {
			return drift.Side{}, nil, operational(err)
		}
		return drift.Side{}, nil, invalidInput(err)
	}
	side := drift.Side{Label: revision, Revision: commit}
	if len(files) == 0 {
		a.note("warning: the revision %s has no manifests at this path", evidence.SafeText(revision))
		return side, &input.Bundle{Skipped: skipped}, nil
	}
	b, err := input.Load(ctx, input.Options{Files: files, Limits: p.settings.InputLimits()})
	if err != nil {
		return side, nil, invalidInput(fmt.Errorf("revision %s: %w", evidence.SafeText(revision), err))
	}
	b.Skipped = append(b.Skipped, skipped...)
	return side, b, nil
}

func (a *App) drift(ctx context.Context, before, after *prepared, left, right drift.Side, failOn string) (*contract.DriftReport, *contract.Report, error) {
	for _, x := range []struct {
		p    *prepared
		side *drift.Side
	}{{before, &left}, {after, &right}} {
		r, err := a.run(ctx, x.p.Options)
		if err != nil {
			return nil, nil, err
		}
		x.side.Report, x.side.Profile, x.side.Providers = r, x.p.Targets[0], lockin.Of(graph.Build(x.p.Bundle))
	}
	d, err := drift.Build(left, right, failOn, a.Now())
	return d, right.Report, err
}

const minInterval = time.Minute

type monitorFlags struct {
	assessFlags
	target     string
	context    string
	conn       connection
	namespaces []string
	nodes      bool
	operators  bool
	state      string
	interval   time.Duration
	runs       int
}

func (a *App) monitorCommand() *cobra.Command {
	var f monitorFlags
	var s sink
	cmd := &cobra.Command{
		Use:   "monitor --input PATH (--target FILE | --context NAME) --state FILE",
		Short: "Assess again when the manifests, the target or the rules changed",
		Long: `Monitor compares the manifests, the target capabilities, the rules and the settings with
the state that the last run stored. When nothing changed it says so and stops. Otherwise it
assesses again, reports the difference and stores the new state. Run it from CI or from a
scheduler; with --interval it repeats on this machine. It sends nothing anywhere.`,
		Example: `  kubetraverse monitor --input deploy --context staging --state .portability/state.json`,
		Args:    cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := required(cmd.Flags(), "input", "state"); err != nil {
				return err
			}
			if (f.target == "") == (f.context == "") {
				return invalid("give exactly one of --target and --context")
			}
			if f.context != "" {
				if err := a.live("monitor with --context"); err != nil {
					return err
				}
			}
			if f.input == "-" {
				return invalid("monitor reads files, not standard input")
			}
			if err := s.check(); err != nil {
				return err
			}
			if err := output.Check(f.state); err != nil {
				return invalidInput(err)
			}
			if f.interval != 0 && f.interval < minInterval {
				return invalid("--interval must be at least %s", minInterval)
			}
			if f.runs < 0 {
				return invalid("--runs must not be negative")
			}
			if f.interval == 0 {
				return a.watch(cmd, f, &s)
			}
			return a.repeat(cmd, f, &s)
		},
	}
	fl := cmd.Flags()
	fl.StringVar(&f.input, "input", "", "manifest file or directory (required)")
	fl.StringVar(&f.target, "target", "", "target profile file")
	fl.StringVar(&f.context, "context", "", "kubeconfig context to read with GET requests, instead of a profile file")
	fl.StringVar(&f.conn.kubeconfig, "kubeconfig", "", "path to a trusted kubeconfig file (default: KUBECONFIG or ~/.kube/config)")
	fl.DurationVar(&f.conn.requestTimeout, "request-timeout", 15*time.Second, "deadline for a single API request")
	fl.BoolVar(&f.conn.insecure, "allow-insecure-tls", false, "permit contexts that skip TLS verification or use plain http")
	fl.StringArrayVar(&f.namespaces, "collect-namespace", nil, "namespace whose Pod Security labels are read from the live target (repeatable)")
	fl.BoolVar(&f.nodes, "include-nodes", false, "read node platforms from the live target")
	fl.BoolVar(&f.operators, "include-controllers", false, "read the state of well-known controllers from the live target")
	fl.StringVar(&f.state, "state", "", "file with the state of the last run (required; it is written)")
	fl.DurationVar(&f.interval, "interval", 0, "repeat after this time, at least 1m (default: run once)")
	fl.IntVar(&f.runs, "runs", 0, "with --interval, stop after this number of runs (default: until interrupted)")
	s.flags(cmd, "text", "json", "markdown")
	f.common(cmd)
	return cmd
}

func (a *App) repeat(cmd *cobra.Command, f monitorFlags, s *sink) error {
	var last error
	for n := 1; ; n++ {
		last = a.watch(cmd, f, s)
		if last != nil && exitCode(last) != ExitPolicy && exitCode(last) != ExitOperational {
			return last
		}
		if last != nil {
			a.note("%s", describe(last))
		}
		if f.runs > 0 && n >= f.runs {
			return last
		}
		timer := time.NewTimer(f.interval)
		select {
		case <-cmd.Context().Done():
			timer.Stop()
			return nil
		case <-timer.C:
		}
	}
}

func (a *App) watch(cmd *cobra.Command, f monitorFlags, s *sink) error {
	ctx, cancel, err := deadline(cmd.Context(), f.timeout)
	if err != nil {
		return err
	}
	defer cancel()
	if f.target != "" {
		f.targets = []string{f.target}
	}
	declarations := f.declarations
	if f.context != "" {
		f.declarations = ""
	}
	p, err := a.prepare(ctx, cmd, &f.assessFlags)
	if err != nil {
		return err
	}
	if f.context != "" {
		if err := a.observe(ctx, &f, p, declarations); err != nil {
			return err
		}
	}
	var before *contract.MonitorState
	if _, err := os.Lstat(f.state); err == nil {
		if before, err = drift.LoadState(ctx, f.state); err != nil {
			return invalidInput(fmt.Errorf("--state: %w", err))
		}
	}
	after, err := a.current(ctx, p)
	if err != nil {
		return err
	}
	changes := drift.Changes(before, after)
	if len(changes) == 0 {
		a.note("Nothing changed since %s.", before.RecordedAt)
		return outcome(after.Report.Policy)
	}
	a.note("Changed since the last run: %s.", strings.Join(changes, ", "))
	if err := a.conforms(contract.KindMonitor, "monitor state", after); err != nil {
		return err
	}
	encoded, err := output.JSON(after)
	if err != nil {
		return err
	}
	if before == nil {
		content := report.Text(&after.Report, report.TextOptions{Verbose: a.verbose})
		if s.format == "markdown" {
			content = report.Markdown(&after.Report)
		}
		if err := a.emit(s, contract.KindReport, "assessment report", &after.Report, content); err != nil {
			return err
		}
	} else {
		left := drift.Side{Label: "run at " + before.RecordedAt, Report: &before.Report, Profile: &profile.Loaded{Profile: &before.Profile, Digest: before.Report.Targets[0].ProfileDigest}}
		right := drift.Side{Label: "run at " + after.RecordedAt, Report: &after.Report, Profile: p.Targets[0], Providers: lockin.Of(graph.Build(p.Bundle))}
		left.Providers = right.Providers
		d, err := drift.Build(left, right, f.failOn, a.Now())
		if err != nil {
			return err
		}
		d.Limitations = append(d.Limitations, "Monitoring does not store the manifests, so it does not compare provider dependencies. Use kubetraverse drift for that.")
		content := report.DriftText(d)
		if s.format == "markdown" {
			content = report.DriftMarkdown(d)
		}
		if err := a.emit(s, contract.KindDrift, "drift report", d, content); err != nil {
			return err
		}
	}
	if err := output.Write(f.state, a.Stdout, encoded); err != nil {
		return operational(err)
	}
	return outcome(after.Report.Policy)
}

func (a *App) observe(ctx context.Context, f *monitorFlags, p *prepared, declarations string) error {
	f.conn.context = f.context
	options, err := f.conn.options(a)
	if err != nil {
		return err
	}
	scope, err := checkNamespaces(f.namespaces)
	if err != nil {
		return err
	}
	plan := discovery.Options{ProfileID: alias(f.context, map[string]bool{}), Namespaces: scope, IncludeNodes: f.nodes, IncludeControllers: f.operators, Now: a.Now}
	client, err := cluster.Connect(options, plan.Policy())
	if err != nil {
		return err
	}
	got, err := discovery.Collect(ctx, client, plan)
	if err != nil {
		return err
	}
	loaded := &profile.Loaded{Profile: got.Profile, Digest: got.Profile.Integrity.Digest, Verified: true}
	if declarations != "" {
		list, err := profile.LoadDeclarations(ctx, declarations)
		if err != nil {
			return invalidInput(err)
		}
		merged, err := profile.Merge(loaded.Profile, list)
		if err != nil {
			return invalidInput(err)
		}
		loaded = &profile.Loaded{Profile: merged, Digest: merged.Integrity.Digest, Verified: true}
	}
	p.Targets = []*profile.Loaded{loaded}
	return nil
}

func (a *App) current(ctx context.Context, p *prepared) (*contract.MonitorState, error) {
	r, err := a.run(ctx, p.Options)
	if err != nil {
		return nil, err
	}
	capabilities, err := drift.CapabilityDigest(p.Targets[0].Profile)
	if err != nil {
		return nil, err
	}
	rules, err := drift.RulesDigest(p.Rules, p.Packs)
	if err != nil {
		return nil, err
	}
	age := ""
	if p.MaxAge > 0 {
		age = fmt.Sprintf("%s stale=%t", p.MaxAge, r.Targets[0].Stale)
	}
	settings, err := evidence.Digest(struct {
		Mode, FailOn, Unknown, Namespace, Age string
		Settings                              any
		External                              []*contract.ExternalEvidence
	}{p.Mode, p.FailOn, p.UnknownPolicy, p.Namespace, age, p.settings, p.External})
	if err != nil {
		return nil, err
	}
	return &contract.MonitorState{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindMonitor, Tool: version.Tool(), RecordedAt: a.Now().UTC().Format(assess.TimeLayout),
		InputDigest: r.Input.Digest, CapabilityDigest: capabilities, RulesDigest: rules, SettingsDigest: settings, Report: *r, Profile: *p.Targets[0].Profile,
	}, nil
}
