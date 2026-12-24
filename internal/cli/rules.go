package cli

import (
	"bytes"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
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
	return group("rules", "List and explain the portability rules", a.rulesList(), a.rulesExplain())
}

func (a *App) rulesList() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List every rule",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := oneOf("output", format, "text", "json"); err != nil {
				return err
			}
			var b bytes.Buffer
			views := []ruleView{}
			for _, r := range catalog.All() {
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
	return cmd
}

func (a *App) rulesExplain() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:     "explain RULE",
		Short:   "Show what a rule checks, its evidence and its limits",
		Example: `  kubetraverse rules explain KT-STOR-001`,
		Args:    cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			if err := oneOf("output", format, "text", "json", "markdown"); err != nil {
				return err
			}
			r, ok := catalog.Find(args[0])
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
	return cmd
}
