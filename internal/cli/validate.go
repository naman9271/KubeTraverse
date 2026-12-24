package cli

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/validate"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func (a *App) validateCommand() *cobra.Command {
	var (
		conn       connection
		confirm    string
		enabled    bool
		namespaces []string
		path       string
		out        string
		format     string
		id         string
		timeout    time.Duration
	)
	cmd := &cobra.Command{
		Use:   "validate --server-dry-run --context NAME --confirm-context NAME --namespace NAME --input PATH",
		Short: "Send approved objects to a test cluster as server-side dry runs",
		Long: `Validate is optional and separate from assessment. It sends create requests with
dryRun=All, so the API server evaluates them without storing anything. It never sends a
real write, never retries a write and never falls back to a patch.

Accepted kinds: ` + strings.Join(validate.Kinds(), ", ") + `.
ConfigMap content is removed before sending. Use a disposable cluster and a credential
that can only create these kinds in the chosen namespace. Admission webhooks still run.`,
		Example: `  kubetraverse validate --server-dry-run --context kind-test --confirm-context kind-test \
    --namespace demo --input rendered.yaml --profile-id target --output json --out validation.json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := a.live("validate"); err != nil {
				return err
			}
			if !enabled {
				return invalid("validate sends requests that need write permission; pass --server-dry-run to confirm")
			}
			options, err := conn.options(a)
			if err != nil {
				return err
			}
			if confirm != conn.context {
				return invalid("--confirm-context must repeat the value of --context")
			}
			if err := required(cmd.Flags(), "namespace", "input"); err != nil {
				return err
			}
			scope, err := checkNamespaces(namespaces)
			if err != nil {
				return err
			}
			if err := oneOf("output", format, "text", "json"); err != nil {
				return err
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
			return a.validate(ctx, options, validate.Options{ProfileID: id, Namespaces: scope, Now: a.Now}, path, format, out)
		},
	}
	conn.flags(cmd)
	f := cmd.Flags()
	f.BoolVar(&enabled, "server-dry-run", false, "confirm that dry-run create requests may be sent (required)")
	f.StringVar(&confirm, "confirm-context", "", "repeat the context name (required)")
	f.StringArrayVar(&namespaces, "namespace", nil, "existing namespace that objects may be sent to (required, repeatable)")
	f.StringVar(&path, "input", "", "manifest file or directory, or - for standard input (required)")
	f.StringVar(&format, "output", "text", "output format: text or json")
	f.StringVar(&out, "out", "", "validation report to write (default: standard output)")
	f.StringVar(&id, "profile-id", "target", "ID of the capability profile that describes this cluster")
	f.DurationVar(&timeout, "timeout", 2*time.Minute, "deadline for the whole validation, 0 for none")
	return cmd
}

func (a *App) validate(ctx context.Context, options cluster.Options, plan validate.Options, path, format, out string) error {
	bundle, err := input.Load(ctx, input.Options{Path: path, Stdin: a.Stdin, Limits: input.DefaultLimits(), RetainRaw: true})
	if err != nil {
		return invalidInput(err)
	}
	plan.Bundle = bundle
	client, err := cluster.Connect(options, validate.Policy(plan.Namespaces))
	if err != nil {
		return err
	}
	result, failure := validate.Run(ctx, client, plan)
	if result == nil {
		var invalidObjects *input.Error
		if errors.As(failure, &invalidObjects) {
			return invalidInput(failure)
		}
		return failure
	}
	if err := a.conforms(contract.KindValidation, "validation report", result); err != nil {
		return err
	}
	content := report.ValidationText(result)
	if format == "json" {
		if content, err = output.JSON(result); err != nil {
			return err
		}
	}
	if err := output.Write(out, a.Stdout, content); err != nil {
		return operational(err)
	}
	if failure != nil {
		return failure
	}
	return verdict(result)
}

func objects(n int) string {
	if n == 1 {
		return "1 object"
	}
	return fmt.Sprintf("%d objects", n)
}

func verdict(r *contract.ValidationReport) error {
	counts := map[contract.DryRunOutcome]int{}
	for _, v := range r.Results {
		counts[v.Outcome]++
	}
	if n := counts[contract.DryRunDenied]; n > 0 {
		return policyFailed([]string{fmt.Sprintf("the API server denied %s", objects(n))})
	}
	if n := counts[contract.DryRunConflict] + counts[contract.DryRunUnauthorized] + counts[contract.DryRunUnsupported] + counts[contract.DryRunError]; n > 0 {
		return operational(fmt.Errorf("the dry run was inconclusive for %s", objects(n)))
	}
	if counts[contract.DryRunAccepted] == 0 {
		return operational(errors.New("no object was eligible for a dry run"))
	}
	return nil
}
