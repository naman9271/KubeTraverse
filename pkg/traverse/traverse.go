package traverse

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/report"
	"github.com/naman9271/kubetraverse/internal/rules/catalog"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	FailOnBlocker = assess.FailOnBlocker
	FailOnWarning = assess.FailOnWarning
	FailOnNever   = assess.FailOnNever
	UnknownReport = assess.UnknownReport
	UnknownFail   = assess.UnknownFail
	ModeStandard  = assess.ModeStandard
	ModeStrict    = assess.ModeStrict
)

type Options struct {
	Targets        [][]byte
	Source         []byte
	Evidence       []*contract.ExternalEvidence
	Namespace      string
	Mode           string
	FailOn         string
	UnknownPolicy  string
	MaxEvidenceAge time.Duration
	Now            time.Time
	IncludeGraph   bool
}

func load(ctx context.Context, name string, raw []byte) (*profile.Loaded, error) {
	body, err := input.ParseDocument(ctx, name, raw, "auto", input.DefaultLimits())
	if err != nil {
		return nil, err
	}
	l, err := profile.FromDocument(body)
	if err != nil {
		return nil, err
	}
	if l.Profile.Integrity != nil && !l.Verified {
		return nil, profile.ErrIntegrity
	}
	return l, nil
}

func Profile(ctx context.Context, raw []byte) (*contract.Profile, error) {
	l, err := load(ctx, "profile", raw)
	if err != nil {
		return nil, err
	}
	return l.Profile, nil
}

func Assess(ctx context.Context, manifests io.Reader, opts Options) (*contract.Report, error) {
	if manifests == nil {
		return nil, errors.New("no manifests were given")
	}
	run := assess.Options{External: opts.Evidence, Namespace: opts.Namespace, Mode: opts.Mode, FailOn: opts.FailOn, UnknownPolicy: opts.UnknownPolicy, MaxAge: opts.MaxEvidenceAge, Now: opts.Now, IncludeGraph: opts.IncludeGraph}
	if run.Now.IsZero() {
		run.Now = time.Now()
	}
	for _, raw := range opts.Targets {
		l, err := load(ctx, "target profile", raw)
		if err != nil {
			return nil, err
		}
		run.Targets = append(run.Targets, l)
	}
	var err error
	if opts.Source != nil {
		if run.Source, err = load(ctx, "source profile", opts.Source); err != nil {
			return nil, err
		}
	}
	if run.Bundle, err = input.Load(ctx, input.Options{Path: "-", Stdin: manifests, Limits: input.DefaultLimits()}); err != nil {
		return nil, err
	}
	return assess.Run(ctx, run)
}

func Diff(before, after *contract.Report) (*contract.ComparisonReport, error) {
	if before == nil || after == nil {
		return nil, errors.New("two reports are required")
	}
	return compare.Reports(before, after)
}

func Text(r *contract.Report) []byte { return report.Text(r, report.TextOptions{}) }

func Markdown(r *contract.Report) []byte { return report.Markdown(r) }

func SARIF(r *contract.Report) ([]byte, error) { return output.JSON(report.SARIF(r, catalog.All())) }
