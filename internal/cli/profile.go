package cli

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var errProfileShape = errors.New("internal failure: the collected profile does not match its own schema")

func (a *App) profileCommand() *cobra.Command {
	return group("profile", "Check, extend and seal capability profiles", a.profileValidate(), a.profileMerge(), a.profileSeal())
}

func (a *App) writeProfile(path string, p *contract.Profile) error {
	content, err := output.JSON(p)
	if err != nil {
		return err
	}
	return operational(output.Write(path, a.Stdout, content))
}

func (a *App) profileValidate() *cobra.Command {
	return &cobra.Command{
		Use:   "validate FILE",
		Short: "Check the schema, references and digest of a profile",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			l, err := profile.Load(cmd.Context(), args[0])
			if err != nil {
				return invalidInput(err)
			}
			var b bytes.Buffer
			integrity := "digest verified"
			if !l.Verified {
				integrity = "no digest recorded; run profile seal after reviewing it"
			}
			_, _ = fmt.Fprintf(&b, "Profile %s is valid.\norigin     %s\ncollected  %s\nintegrity  %s\n\nCoverage\n", l.Profile.ProfileID, l.Profile.Origin, l.Profile.CollectedAt, integrity)
			for _, s := range contract.Sections() {
				c, ok := l.Profile.Coverage[s]
				if !ok {
					c = contract.CoverageNotCollected
				}
				_, _ = fmt.Fprintf(&b, "  %-22s %s\n", s, c)
			}
			if n := len(l.Profile.Declarations); n > 0 {
				_, _ = fmt.Fprintf(&b, "\nDeclarations: %d\n", n)
			}
			return operational(output.Write("", a.Stdout, b.Bytes()))
		},
	}
}

func (a *App) profileMerge() *cobra.Command {
	var base, declarations, out string
	cmd := &cobra.Command{
		Use:   "merge --profile FILE --declarations FILE",
		Short: "Add signed-off declarations to a profile without replacing observations",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := required(cmd.Flags(), "profile", "declarations"); err != nil {
				return err
			}
			if err := output.Check(out); err != nil {
				return invalidInput(err)
			}
			l, err := profile.Load(cmd.Context(), base)
			if err != nil {
				return invalidInput(err)
			}
			list, err := profile.LoadDeclarations(cmd.Context(), declarations)
			if err != nil {
				return invalidInput(err)
			}
			merged, err := profile.Merge(l.Profile, list)
			if err != nil {
				return invalidInput(err)
			}
			return a.writeProfile(out, merged)
		},
	}
	cmd.Flags().StringVar(&base, "profile", "", "profile to extend (required)")
	cmd.Flags().StringVar(&declarations, "declarations", "", "declarations file (required)")
	cmd.Flags().StringVar(&out, "out", "", "profile file to write (default: standard output)")
	return cmd
}

func (a *App) profileSeal() *cobra.Command {
	var out string
	cmd := &cobra.Command{
		Use:   "seal FILE",
		Short: "Record a new digest after a reviewed manual change",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := output.Check(out); err != nil {
				return invalidInput(err)
			}
			l, err := profile.LoadUnverified(cmd.Context(), args[0])
			if err != nil {
				return invalidInput(err)
			}
			sealed, err := profile.Seal(l.Profile)
			if err != nil {
				return invalidInput(err)
			}
			return a.writeProfile(out, sealed)
		},
	}
	cmd.Flags().StringVar(&out, "out", "", "profile file to write (default: standard output)")
	return cmd
}
