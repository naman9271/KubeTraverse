package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/discovery"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/safety"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/internal/validate"
	"github.com/naman9271/kubetraverse/internal/version"
)

const (
	ExitOK          = 0
	ExitPolicy      = 1
	ExitInvalid     = 2
	ExitOperational = 3
	ExitInternal    = 4
)

type App struct {
	Stdin   io.Reader
	Stdout  io.Writer
	Stderr  io.Writer
	Now     func() time.Time
	Backoff safety.Backoff

	offline bool
	verbose bool
}

type exitError struct {
	code int
	err  error
}

func (e *exitError) Error() string {
	if e.err == nil {
		return ""
	}
	return e.err.Error()
}

func (e *exitError) Unwrap() error { return e.err }

func invalid(format string, args ...any) error {
	return &exitError{code: ExitInvalid, err: fmt.Errorf(format, args...)}
}

func invalidInput(err error) error {
	if err == nil {
		return nil
	}
	if interrupted(err) {
		return operational(err)
	}
	return &exitError{code: ExitInvalid, err: err}
}

func operational(err error) error {
	if err == nil {
		return nil
	}
	return &exitError{code: ExitOperational, err: err}
}

func (a *App) conforms(kind, name string, v any) error {
	if err := schema.Validate(kind, v); err != nil {
		a.debug("%s", describe(err))
		return &exitError{code: ExitInternal, err: fmt.Errorf("internal failure: the %s does not match its own schema", name)}
	}
	return nil
}

func policyFailed(reasons []string) error {
	return &exitError{code: ExitPolicy, err: errors.New("policy failed: " + strings.Join(reasons, "; "))}
}

func interrupted(err error) bool {
	return errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}

func exitCode(err error) int {
	var exit *exitError
	var config *cluster.ConfigError
	var input *assess.InputError
	var required *discovery.RequiredError
	var prerequisite *validate.PrerequisiteError
	switch {
	case err == nil:
		return ExitOK
	case assess.IsInternal(err):
		return ExitInternal
	case errors.As(err, &exit):
		return exit.code
	case interrupted(err), errors.As(err, &required), errors.As(err, &prerequisite):
		return ExitOperational
	case errors.As(err, &config), errors.As(err, &input):
		return ExitInvalid
	}
	return ExitInternal
}

func describe(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "the operation reached its deadline; raise --timeout if this is expected"
	case errors.Is(err, context.Canceled):
		return "the operation was cancelled"
	}
	lines := strings.Split(err.Error(), "\n")
	for i := range lines {
		lines[i] = evidence.SafeText(lines[i])
	}
	return strings.Join(lines, "\n       ")
}

func (a *App) Run(ctx context.Context, args []string) (code int) {
	defer func() {
		if recover() != nil {
			a.note("error: internal failure; please report the command and version that you used, without your manifests")
			code = ExitInternal
		}
	}()
	if a.Now == nil {
		a.Now = time.Now
	}
	root := a.root()
	root.SetArgs(args)
	root.SetIn(a.Stdin)
	root.SetOut(a.Stdout)
	root.SetErr(a.Stderr)
	err := root.ExecuteContext(ctx)
	if err == nil {
		return ExitOK
	}
	code = exitCode(err)
	prefix := "error: "
	if code == ExitPolicy {
		prefix = ""
	}
	a.note("%s%s", prefix, describe(err))
	return code
}

func (a *App) note(format string, args ...any) {
	_, _ = fmt.Fprintf(a.Stderr, format+"\n", args...)
}

func (a *App) debug(format string, args ...any) {
	if a.verbose {
		a.note(format, args...)
	}
}

func (a *App) root() *cobra.Command {
	root := &cobra.Command{
		Use:   version.Name,
		Short: "Check whether Kubernetes workloads fit a target cluster, with evidence",
		Long: `KubeTraverse records what a target cluster offers in a small, sanitised profile and
checks rendered manifests against it offline. Every result is a pass, a failure or an
explicit unknown, and points to the evidence behind it.`,
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.PersistentFlags().BoolVar(&a.offline, "offline", false, "refuse every command that needs a network connection (assessment is always offline)")
	root.PersistentFlags().BoolVar(&a.verbose, "verbose", false, "print additional sanitised diagnostics on standard error")
	root.AddCommand(a.versionCommand(), a.snapshotCommand(), a.profileCommand(), a.assessCommand(), a.compareCommand(), a.diffCommand(), a.rulesCommand(), a.validateCommand(),
		a.scanCommand(), a.matrixCommand(), a.simulateCommand(), a.remediateCommand(), a.planCommand(), a.impactCommand(), a.graphCommand(), a.driftCommand(), a.monitorCommand(), a.passportCommand(), a.badgeCommand(), a.imagesCommand(), a.sandboxCommand())
	usageErrors(root)
	root.PersistentPreRunE = func(cmd *cobra.Command, args []string) error { return separate(cmd.Flags(), args) }
	return root
}

func usageErrors(cmd *cobra.Command) {
	cmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error { return invalid("%s", err.Error()) })
	if check := cmd.Args; check != nil {
		cmd.Args = func(c *cobra.Command, args []string) error {
			if err := check(c, args); err != nil {
				return invalid("%s; run %q for usage", err.Error(), c.CommandPath()+" --help")
			}
			return nil
		}
	}
	for _, sub := range cmd.Commands() {
		usageErrors(sub)
	}
}

func group(use, short string, children ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use:   use,
		Short: short,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return invalid("%s needs a subcommand; run %q for usage", cmd.CommandPath(), cmd.CommandPath()+" --help")
		},
	}
	cmd.AddCommand(children...)
	return cmd
}

func separate(flags *pflag.FlagSet, args []string) error {
	outputs := map[string]string{}
	inputs := append([]string{}, args...)
	flags.Visit(func(f *pflag.Flag) {
		if list, ok := f.Value.(pflag.SliceValue); ok {
			inputs = append(inputs, list.GetSlice()...)
		} else if f.Name == "out" || f.Name == "evidence-out" || f.Name == "state" {
			outputs[f.Name] = f.Value.String()
		} else if f.Value.Type() == "string" {
			inputs = append(inputs, f.Value.String())
		}
	})
	names := make([]string, 0, len(outputs))
	for name := range outputs {
		names = append(names, name)
	}
	sort.Strings(names)
	for i, name := range names {
		path := outputs[name]
		for _, other := range names[:i] {
			if path != "" && filepath.Clean(path) == filepath.Clean(outputs[other]) {
				return invalid("--%s and --%s name the same file", other, name)
			}
		}
		at, err := os.Stat(path)
		if err != nil {
			continue
		}
		for _, in := range inputs {
			if from, err := os.Stat(in); err == nil && (os.SameFile(at, from) || from.IsDir() && manifestWithin(in, path)) {
				return invalid("--%s names a file that this command reads; choose another file", name)
			}
		}
	}
	return nil
}

func manifestWithin(dir, path string) bool {
	if ext := strings.ToLower(filepath.Ext(path)); ext != ".yaml" && ext != ".yml" {
		return false
	}
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	target, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	if root, err = filepath.Abs(root); err != nil {
		return false
	}
	if target, err = filepath.Abs(target); err != nil {
		return false
	}
	rel, err := filepath.Rel(root, target)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func required(flags *pflag.FlagSet, names ...string) error {
	for _, name := range names {
		if !flags.Changed(name) {
			return invalid("--%s is required", name)
		}
	}
	return nil
}

func oneOf(flag, value string, allowed ...string) error {
	for _, a := range allowed {
		if value == a {
			return nil
		}
	}
	return invalid("--%s must be one of: %s", flag, strings.Join(allowed, ", "))
}

var namespacePattern = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]{0,61}[a-z0-9])?$`)

func checkNamespaces(list []string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, ns := range list {
		if !namespacePattern.MatchString(ns) {
			return nil, invalid("--namespace must be a valid namespace name")
		}
		if !seen[ns] {
			seen[ns] = true
			out = append(out, ns)
		}
	}
	return out, nil
}

func deadline(ctx context.Context, timeout time.Duration) (context.Context, context.CancelFunc, error) {
	if timeout < 0 {
		return nil, nil, invalid("--timeout must not be negative")
	}
	if timeout == 0 {
		ctx, cancel := context.WithCancel(ctx)
		return ctx, cancel, nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	return ctx, cancel, nil
}

func (a *App) live(command string) error {
	if a.offline {
		return invalid("%s needs a connection to an API server and cannot run with --offline", command)
	}
	return nil
}
