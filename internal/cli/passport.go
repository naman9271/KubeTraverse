package cli

import (
	"context"
	"io"
	"os"
	"time"

	"github.com/spf13/cobra"

	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/passport"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func (a *App) passportCommand() *cobra.Command {
	return group("passport", "Create, check and compare evidence bundles for one assessment", a.passportCreate(), a.passportVerify(), a.passportInspect(), a.passportDiff())
}

func (a *App) passportCreate() *cobra.Command {
	var f assessFlags
	var subject, out string
	cmd := &cobra.Command{
		Use:   "create --input PATH --target FILE --subject NAME --out FILE",
		Short: "Assess and bundle the result with everything needed to repeat it",
		Long: `Create assesses the manifests and writes one file with the findings, the evidence records,
the rule versions, the policy and the digests of the inputs. The manifests and the profile
are not included. Sign the file with a standard tool when others must know who made it, for
example: cosign sign-blob --key cosign.key --output-signature passport.sig passport.json`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := required(cmd.Flags(), "input", "target", "subject"); err != nil {
				return err
			}
			if subject == "" || len(subject) > 200 {
				return invalid("--subject must have 1 to 200 characters")
			}
			if err := output.Check(out); err != nil {
				return invalidInput(err)
			}
			ctx, cancel, err := deadline(cmd.Context(), f.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			p, err := a.prepare(ctx, cmd, &f)
			if err != nil {
				return err
			}
			r, err := a.run(ctx, p.Options)
			if err != nil {
				return err
			}
			made, err := passport.Create(r, subject, a.Now())
			if err != nil {
				return err
			}
			s := sink{format: "json", out: out}
			if err := a.emit(&s, contract.KindPassport, "passport", made, nil); err != nil {
				return err
			}
			return outcome(r.Policy)
		},
	}
	cmd.Flags().StringVar(&f.input, "input", "", "manifest file or directory, or - for standard input (required)")
	cmd.Flags().StringArrayVar(&f.targets, "target", nil, "target profile (required, repeatable)")
	cmd.Flags().StringVar(&subject, "subject", "", "name of the application, for people (required)")
	cmd.Flags().StringVar(&out, "out", "", "passport file to write (default: standard output)")
	f.common(cmd)
	return cmd
}

const maxSmallFile = 64 << 10

func small(path, flag string, limit int64) ([]byte, error) {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, invalid("the %s must be a readable file", flag)
	}
	file, err := os.Open(path)
	if err != nil {
		return nil, invalid("the %s must be a readable file", flag)
	}
	defer func() { _ = file.Close() }()
	raw, err := io.ReadAll(io.LimitReader(file, limit+1))
	if err != nil || int64(len(raw)) > limit || len(raw) == 0 {
		return nil, invalid("the %s is empty, too large or cannot be read", flag)
	}
	return raw, nil
}

func (a *App) passportVerify() *cobra.Command {
	var f assessFlags
	var signature, key string
	var age time.Duration
	var s sink
	cmd := &cobra.Command{
		Use:   "verify FILE",
		Short: "Check a passport, its signature, its age and optionally its result",
		Long: `Verify checks the schema, the digests and the consistency of a passport. With --signature
and --public-key it checks an ECDSA P-256 signature as made by cosign or openssl. With
--input and --target it repeats the assessment at the recorded time and compares the result.`,
		Example: `  kubetraverse passport verify passport.json --signature passport.sig --public-key cosign.pub
  kubetraverse passport verify passport.json --input rendered.yaml --target target.json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := s.check(); err != nil {
				return err
			}
			if (signature == "") != (key == "") {
				return invalid("--signature and --public-key belong together")
			}
			if (f.input == "") != (len(f.targets) == 0) {
				return invalid("--input and --target belong together")
			}
			if age < 0 {
				return invalid("--max-age must not be negative")
			}
			ctx, cancel, err := deadline(cmd.Context(), f.timeout)
			if err != nil {
				return err
			}
			defer cancel()
			opts := passport.Options{Now: a.Now(), MaxAge: age}
			if opts.Content, err = small(args[0], "passport", 64<<20); err != nil {
				return err
			}
			p, err := passport.Parse(ctx, args[0], opts.Content)
			if err != nil {
				return invalidInput(err)
			}
			if signature != "" {
				if opts.Signature, err = small(signature, "signature", maxSmallFile); err != nil {
					return err
				}
				if opts.PublicKey, err = small(key, "public key", maxSmallFile); err != nil {
					return err
				}
			}
			if f.input != "" {
				opts.Repeat = func() (*contract.Report, error) { return a.again(ctx, cmd, f, p) }
			}
			v, err := passport.Verify(p, opts)
			if err != nil {
				return err
			}
			if err := a.emit(&s, contract.KindVerification, "passport verification", v, report.VerificationText(v)); err != nil {
				return err
			}
			if !v.Valid {
				return policyFailed([]string{"the passport is not valid"})
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&signature, "signature", "", "detached signature file, base64 or DER")
	cmd.Flags().StringVar(&key, "public-key", "", "PEM file with the ECDSA P-256 public key of the signer")
	cmd.Flags().DurationVar(&age, "max-age", 0, "fail when the target evidence is older than this, for example 720h")
	cmd.Flags().StringVar(&f.input, "input", "", "the assessed manifests, to repeat the assessment")
	cmd.Flags().StringArrayVar(&f.targets, "target", nil, "the target profiles, to repeat the assessment (repeatable)")
	s.flags(cmd, "text", "json")
	f.common(cmd)
	return cmd
}

func (a *App) again(ctx context.Context, cmd *cobra.Command, f assessFlags, p *contract.Passport) (*contract.Report, error) {
	set := cmd.Flags().Changed
	if !set("mode") && p.Policy.Mode != "" {
		f.mode = p.Policy.Mode
	}
	if !set("fail-on") {
		f.failOn = p.Policy.FailOn
	}
	if !set("unknown-policy") {
		f.unknown = p.Policy.UnknownPolicy
	}
	if !set("namespace") {
		f.namespace = p.Report.Input.DefaultNamespace
	}
	if !set("max-evidence-age") && p.Policy.MaxEvidenceAge != "" {
		age, err := time.ParseDuration(p.Policy.MaxEvidenceAge)
		if err != nil {
			return nil, invalid("the passport has an invalid maximum evidence age")
		}
		f.maxAge = age
	}
	made, err := time.Parse(time.RFC3339, p.Report.AssessedAt)
	if err != nil {
		return nil, invalid("the passport has an invalid assessment time")
	}
	prepared, err := a.prepare(ctx, cmd, &f)
	if err != nil {
		return nil, err
	}
	prepared.Now = made
	return a.run(ctx, prepared.Options)
}

func (a *App) passportInspect() *cobra.Command {
	var s sink
	cmd := &cobra.Command{
		Use:   "inspect FILE",
		Short: "Show what a passport records, without judging it",
		Args:  cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if err := s.check(); err != nil {
				return err
			}
			p, err := passport.Load(cmd.Context(), args[0])
			if err != nil {
				return invalidInput(err)
			}
			if s.format == "report" {
				content, err := output.JSON(&p.Report)
				if err != nil {
					return err
				}
				return operational(output.Write(s.out, a.Stdout, content))
			}
			return a.emit(&s, contract.KindPassport, "passport", p, report.PassportText(p))
		},
	}
	s.flags(cmd, "text", "json", "report")
	return cmd
}

func (a *App) passportDiff() *cobra.Command {
	var p pair
	cmd := &cobra.Command{
		Use:   "diff --before FILE --after FILE",
		Short: "Compare the assessments in two passports",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := p.check(cmd); err != nil {
				return err
			}
			before, err := passport.Load(cmd.Context(), p.before)
			if err != nil {
				return invalidInput(err)
			}
			after, err := passport.Load(cmd.Context(), p.after)
			if err != nil {
				return invalidInput(err)
			}
			result, err := compare.Reports(&before.Report, &after.Report)
			if err != nil {
				return invalidInput(err)
			}
			return a.writeComparison(&p, result)
		},
	}
	p.flags(cmd, "passport")
	return cmd
}
