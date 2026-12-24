package cli

import (
	"fmt"
	"runtime"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func (a *App) versionCommand() *cobra.Command {
	var format string
	cmd := &cobra.Command{
		Use:   "version",
		Short: "Print version information",
		Args:  cobra.NoArgs,
		RunE: func(*cobra.Command, []string) error {
			if err := oneOf("output", format, "text", "json"); err != nil {
				return err
			}
			info := struct {
				Name           string `json:"name"`
				Version        string `json:"version"`
				Commit         string `json:"commit"`
				Date           string `json:"date"`
				RulesetVersion string `json:"rulesetVersion"`
				SchemaVersion  string `json:"schemaVersion"`
				Go             string `json:"go"`
				Platform       string `json:"platform"`
			}{version.Name, version.Version, version.Commit, version.Date, version.Ruleset, contract.SchemaVersion, runtime.Version(), runtime.GOOS + "/" + runtime.GOARCH}
			content := []byte(fmt.Sprintf("%s %s\ncommit   %s\nbuilt    %s\nruleset  %s\nschema   %s\nruntime  %s %s\n",
				info.Name, info.Version, info.Commit, info.Date, info.RulesetVersion, info.SchemaVersion, info.Go, info.Platform))
			if format == "json" {
				encoded, err := output.JSON(info)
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
