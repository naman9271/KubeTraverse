package cli

import (
	"fmt"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type pair struct {
	before, after, format, out string
	aliases                    bool
}

func (p *pair) flags(cmd *cobra.Command, noun string) {
	cmd.Flags().StringVar(&p.before, "before", "", "earlier "+noun+" (required)")
	cmd.Flags().StringVar(&p.after, "after", "", "later "+noun+" (required)")
	cmd.Flags().StringVar(&p.format, "output", "text", "output format: text, json or markdown")
	cmd.Flags().StringVar(&p.out, "out", "", "file to write (default: standard output)")
}

func (p *pair) check(cmd *cobra.Command) error {
	if p.aliases {
		set := cmd.Flags().Changed
		if set("before") && set("baseline") || set("after") && set("current") {
			return invalid("--baseline is another name for --before, and --current for --after; use one of each")
		}
		if !set("before") && !set("baseline") || !set("after") && !set("current") {
			return invalid("--before and --after are required")
		}
	} else if err := required(cmd.Flags(), "before", "after"); err != nil {
		return err
	}
	if err := oneOf("output", p.format, "text", "json", "markdown"); err != nil {
		return err
	}
	return invalidInput(output.Check(p.out))
}

func (a *App) writeComparison(p *pair, r *contract.ComparisonReport) error {
	content := report.ComparisonText(r)
	switch p.format {
	case "markdown":
		content = report.ComparisonMarkdown(r)
	case "json":
		if err := a.conforms(contract.KindComparison, "comparison report", r); err != nil {
			return err
		}
		encoded, err := output.JSON(r)
		if err != nil {
			return err
		}
		content = encoded
	}
	return operational(output.Write(p.out, a.Stdout, content))
}

func (a *App) compareCommand() *cobra.Command {
	var p pair
	cmd := &cobra.Command{
		Use:   "compare --before FILE --after FILE",
		Short: "Compare two capability profiles",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := p.check(cmd); err != nil {
				return err
			}
			before, err := profile.Load(cmd.Context(), p.before)
			if err != nil {
				return invalidInput(fmt.Errorf("--before: %w", err))
			}
			after, err := profile.Load(cmd.Context(), p.after)
			if err != nil {
				return invalidInput(fmt.Errorf("--after: %w", err))
			}
			return a.writeComparison(&p, compare.Profiles(before, after))
		},
	}
	p.flags(cmd, "profile")
	return cmd
}

func (a *App) diffCommand() *cobra.Command {
	var p pair
	var failOn string
	cmd := &cobra.Command{
		Use:   "diff --baseline FILE --current FILE",
		Short: "Compare two JSON assessment reports",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := p.check(cmd); err != nil {
				return err
			}
			if err := oneOf("fail-on", failOn, assess.FailOnBlocker, assess.FailOnWarning, assess.FailOnNever); err != nil {
				return err
			}
			before, err := compare.LoadReport(cmd.Context(), p.before)
			if err != nil {
				return invalidInput(fmt.Errorf("--before: %w", err))
			}
			after, err := compare.LoadReport(cmd.Context(), p.after)
			if err != nil {
				return invalidInput(fmt.Errorf("--after: %w", err))
			}
			result, err := compare.Reports(before, after)
			if err != nil {
				return invalidInput(err)
			}
			if err := a.writeComparison(&p, result); err != nil {
				return err
			}
			if failOn == assess.FailOnNever {
				return nil
			}
			severity := contract.SeverityBlocker
			if failOn == assess.FailOnWarning {
				severity = contract.SeverityWarning
			}
			if n := compare.NewFailures(result, severity.Rank()); n > 0 {
				return policyFailed([]string{fmt.Sprintf("new confirmed findings at or above %s: %d", failOn, n)})
			}
			return nil
		},
	}
	p.flags(cmd, "report")
	p.aliases = true
	cmd.Flags().StringVar(&p.before, "baseline", "", "another name for --before")
	cmd.Flags().StringVar(&p.after, "current", "", "another name for --after")
	cmd.Flags().StringVar(&failOn, "fail-on", assess.FailOnNever, "lowest severity of new confirmed findings that fails the run: blocker, warning or never")
	return cmd
}
