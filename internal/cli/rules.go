package cli

import (
	"bytes"
	"context"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/packs"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/version"
)

type ruleView struct {
	ID          string   `json:"id"`
	Version     string   `json:"version"`
	Title       string   `json:"title"`
	Category    string   `json:"category"`
	Priority    string   `json:"priority"`
	NeedsSource bool     `json:"needsSourceProfile"`
	NeedsDryRun bool     `json:"needsDryRunReport"`
	Problem     string   `json:"problem"`
	AppliesTo   string   `json:"appliesTo"`
	Fields      []string `json:"fields"`
	Evidence    string   `json:"evidence"`
	Semantics   string   `json:"semantics"`
	Limitations []string `json:"limitations"`
	Remediation string   `json:"remediation"`
	References  []string `json:"references"`
}

func view(r rules.Rule) ruleView {
	return ruleView{
		r.ID, r.Version, r.Title, r.Category, r.Priority, r.NeedsSource, r.NeedsDryRun,
		r.Doc.Problem, r.Doc.AppliesTo, r.Doc.Fields, r.Doc.Evidence, r.Doc.Semantics, r.Doc.Limitations, r.Doc.Remediation, r.Doc.References,
	}
}

func (a *App) rulesCommand() *cobra.Command {
	return group("rules", "List and explain the portability rules", a.rulesList(), a.rulesExplain(), a.rulesValidate())
}

func withPacks(ctx context.Context, path string) (*packs.Set, error) {
	if path == "" {
		return &packs.Set{}, nil
	}
	set, err := packs.Load(ctx, path)
	if err != nil {
		return nil, invalidInput(fmt.Errorf("--rules: %w", err))
	}
	return set, nil
}

func (a *App) rulesValidate() *cobra.Command {
	return &cobra.Command{
		Use:     "validate PATH",
		Short:   "Check rule pack files",
		Long:    "Validate checks the schema, the IDs, the operators and the field paths of the rule packs in a file or directory. A rule pack holds data only; it cannot run a program or send a request.",
		Example: `  kubetraverse rules validate ./custom-rules/`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			set, err := packs.Load(cmd.Context(), args[0])
			if err != nil {
				return invalidInput(err)
			}
			var b bytes.Buffer
			for _, p := range set.Packs {
				_, _ = fmt.Fprintf(&b, "%s %s is valid (%s)\n", p.Name, p.Version, p.Digest)
			}
			for _, r := range set.Rules {
				_, _ = fmt.Fprintf(&b, "  %-13s %-4s %s\n", r.ID, "v"+r.Version, evidence.SafeText(r.Title))
			}
			return operational(output.Write("", a.Stdout, b.Bytes()))
		},
	}
}

func (a *App) rulesList() *cobra.Command {
	var format, custom string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List every rule",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := oneOf("output", format, "text", "json"); err != nil {
				return err
			}
			set, err := withPacks(cmd.Context(), custom)
			if err != nil {
				return err
			}
			var b bytes.Buffer
			views := []ruleView{}
			for _, r := range set.All() {
				views = append(views, view(r))
				_, _ = fmt.Fprintf(&b, "%-13s %-4s %-11s %s\n", r.ID, "v"+r.Version, r.Category, r.Title)
			}
			content := b.Bytes()
			if format == "json" {
				encoded, err := output.JSON(struct {
					RulesetVersion string     `json:"rulesetVersion"`
					Rules          []ruleView `json:"rules"`
				}{version.Ruleset, views})
				if err != nil {
					return err
				}
				content = encoded
			}
			return operational(output.Write("", a.Stdout, content))
		},
	}
	cmd.Flags().StringVar(&format, "output", "text", "output format: text or json")
	cmd.Flags().StringVar(&custom, "rules", "", "rule pack file or directory to include")
	return cmd
}

func (a *App) rulesExplain() *cobra.Command {
	var format, custom string
	cmd := &cobra.Command{
		Use:     "explain RULE",
		Short:   "Show what a rule checks, its evidence and its limits",
		Example: `  kubetraverse rules explain KT-STOR-001`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := oneOf("output", format, "text", "json", "markdown"); err != nil {
				return err
			}
			set, err := withPacks(cmd.Context(), custom)
			if err != nil {
				return err
			}
			r, ok := find(set.All(), args[0])
			if !ok {
				return invalid("unknown rule %q; run \"kubetraverse rules list\"", evidence.SafeText(args[0]))
			}
			content := report.RuleText(r)
			switch format {
			case "markdown":
				content = report.RuleMarkdown(r)
			case "json":
				encoded, err := output.JSON(view(r))
				if err != nil {
					return err
				}
				content = encoded
			}
			return operational(output.Write("", a.Stdout, content))
		},
	}
	cmd.Flags().StringVar(&format, "output", "text", "output format: text, json or markdown")
	cmd.Flags().StringVar(&custom, "rules", "", "rule pack file or directory to include")
	return cmd
}

func find(all []rules.Rule, id string) (rules.Rule, bool) {
	for _, r := range all {
		if r.ID == id {
			return r, true
		}
	}
	return rules.Rule{}, false
}
