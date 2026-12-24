package remediate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/simulate"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	Improves     = "improves"
	NoEffect     = "no_effect"
	MakesWorse   = "makes_worse"
	NotSimulated = "not_simulated"
)

type Options struct {
	Report         *contract.Report
	Target         string
	Bundle         *input.Bundle
	Profile        *contract.Profile
	StorageClasses map[string]string
	IngressClasses map[string]string
	Assess         *assess.Options
}

type builder struct {
	opts    Options
	graph   *graph.Graph
	causes  map[string]string
	objects map[string]*input.Object
}

func Run(ctx context.Context, opts Options) (*contract.RemediationReport, error) {
	digest, err := evidence.ReportDigest(opts.Report)
	if err != nil {
		return nil, err
	}
	b := &builder{opts: opts, causes: assess.Requirements(opts.Report), objects: map[string]*input.Object{}}
	if opts.Bundle != nil {
		b.graph = graph.Build(opts.Bundle)
		for _, o := range opts.Bundle.Objects {
			b.objects[o.Identity()] = o
		}
	}
	r := &contract.RemediationReport{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindRemediation, Tool: version.Tool(), ReportDigest: digest, TargetProfile: opts.Target,
		Suggestions: []contract.Suggestion{}, Manual: []contract.ManualStep{},
		Limitations: []string{
			"Nothing was applied. Review every change, and apply it to the source of the manifests, such as the chart or the overlay.",
			"A suggestion is made only for problems with a known mechanical change. Everything else is listed for a person.",
			"The calculated effect uses the recorded evidence. It does not show how the application behaves.",
		},
	}
	merged := map[string]int{}
	for _, f := range opts.Report.Findings {
		if f.TargetProfile != opts.Target || f.Outcome == contract.OutcomePass || f.Suppression != nil {
			continue
		}
		s, why := b.suggest(f)
		if s == nil {
			if f.Outcome == contract.OutcomeFail || f.Severity != contract.SeverityInformation {
				r.Manual = append(r.Manual, manual(f, why))
			}
			continue
		}
		id := identify(s)
		if at, ok := merged[id]; ok {
			r.Suggestions[at].FindingIDs = append(r.Suggestions[at].FindingIDs, f.ID)
			continue
		}
		s.ID, s.Changes[0].ID = id, id
		s.Changes[0].Reason = s.Problem
		s.NamespaceSelector = b.namespace(f.Resource)
		merged[id] = len(r.Suggestions)
		r.Suggestions = append(r.Suggestions, *s)
	}
	if opts.Bundle == nil || opts.Assess == nil || len(r.Suggestions) == 0 {
		if len(r.Suggestions) > 0 {
			r.Limitations = append(r.Limitations, "The effect was not calculated. Supply the manifests and the target profile to calculate it.")
		}
		return r, nil
	}
	return r, b.simulate(ctx, r)
}

func (b *builder) namespace(k contract.ResourceKey) string {
	if k.Namespace == "" {
		return ""
	}
	if o := b.objects[k.Identity()]; o != nil {
		if input.String(o.Body, "metadata", "namespace") == "" {
			return "default"
		}
		return k.Namespace
	}
	if k.Namespace == b.opts.Report.Input.DefaultNamespace && k.Namespace != "default" {
		return k.Namespace + "|default"
	}
	return k.Namespace
}

func drops(s contract.Suggestion) bool {
	for _, op := range s.Changes[0].Patch {
		if op.Op == "remove" || op.Op == "move" {
			return true
		}
	}
	return false
}

func manual(f contract.Finding, why string) contract.ManualStep {
	return contract.ManualStep{RuleID: f.RuleID, FindingIDs: []string{f.ID}, Resource: f.Resource, Field: f.Field, Problem: f.Message, Reason: why, Remediation: f.Remediation}
}

func identify(s *contract.Suggestion) string {
	sum := sha256.New()
	c := s.Changes[0]
	sum.Write([]byte(c.Resource.Group + "\x00" + c.Resource.Kind + "\x00" + c.Resource.Namespace + "\x00" + c.Resource.Name))
	for _, op := range c.Patch {
		sum.Write([]byte("\x00" + op.Op + "\x00" + op.Path))
	}
	return "fix-" + hex.EncodeToString(sum.Sum(nil)[:8])
}

const maxRounds = 4

func (b *builder) simulate(ctx context.Context, r *contract.RemediationReport) error {
	for round := 0; len(r.Suggestions) > 0; round++ {
		result, err := simulate.Run(ctx, simulate.Options{Assess: *b.opts.Assess, Changes: ChangeSet(r)})
		if err != nil {
			return err
		}
		before, after := result.Report.Before, result.Report.After
		r.Simulated, r.Before, r.After = true, &before, &after
		had := len(r.Suggestions)
		unexplained := b.judge(r, result.Report)
		if len(r.Suggestions) < had && round < maxRounds {
			r.Simulated, r.Before, r.After = false, nil, nil
			continue
		}
		if unexplained > 0 {
			r.Limitations = append(r.Limitations, fmt.Sprintf("Together, the suggestions cause %d other confirmed problems that could not be traced to one of them. Assess again after the change.", unexplained))
		}
		break
	}
	sort.SliceStable(r.Manual, func(i, j int) bool {
		if r.Manual[i].RuleID != r.Manual[j].RuleID {
			return r.Manual[i].RuleID < r.Manual[j].RuleID
		}
		return r.Manual[i].FindingIDs[0] < r.Manual[j].FindingIDs[0]
	})
	return nil
}

func (b *builder) judge(r *contract.RemediationReport, result *contract.SimulationReport) int {
	effects := map[string]contract.ChangeEffect{}
	for _, e := range result.Changes {
		effects[e.ID] = e
	}
	overall, gone := map[string]bool{}, map[string]bool{}
	for _, f := range result.Resolved {
		overall[f.ID] = true
	}
	for _, f := range result.Unsettled {
		if f.Transition == compare.NoLongerApplies {
			gone[f.ID] = true
		}
	}
	separate := len(result.Changes) == 1 || simulate.Separate(len(result.Changes), len(b.opts.Bundle.Objects))
	added, byResource := map[string]contract.SimulatedFinding{}, map[string][]string{}
	open := map[string]bool{}
	for _, f := range result.Introduced {
		added[f.ID] = f
		byResource[f.Resource.Identity()] = append(byResource[f.Resource.Identity()], f.ID)
		if f.Outcome == contract.OutcomeFail {
			open[f.ID] = true
		}
	}
	kept := make([]contract.Suggestion, 0, len(r.Suggestions))
	for _, s := range r.Suggestions {
		e := effects[s.ID]
		s.Resolved, s.Introduced = e.Resolved, e.Introduced
		if !separate {
			s.Introduced = byResource[s.Resource.Identity()]
		}
		solved, harmful := false, false
		for _, id := range s.FindingIDs {
			solved = solved || overall[id] || contains(e.Resolved, id) || gone[id] && drops(s)
			if !separate && overall[id] {
				s.Resolved = append(s.Resolved, id)
			}
		}
		for _, id := range s.Introduced {
			harmful = harmful || added[id].Outcome == contract.OutcomeFail
			solved = solved && added[id].RuleID != s.RuleID
			delete(open, id)
		}
		switch {
		case harmful:
			s.Simulation = MakesWorse
		case solved:
			s.Simulation = Improves
		case !separate:
			s.Simulation = NotSimulated
		default:
			s.Simulation = NoEffect
		}
		if s.Simulation == Improves || s.Simulation == NotSimulated {
			kept = append(kept, s)
			continue
		}
		reason := "The mechanical change does not settle this finding on the recorded evidence."
		if harmful {
			reason = "The mechanical change causes another confirmed problem on this target."
		}
		for _, f := range b.opts.Report.Findings {
			if contains(s.FindingIDs, f.ID) {
				r.Manual = append(r.Manual, manual(f, reason))
			}
		}
	}
	r.Suggestions = kept
	return len(open)
}

func contains(list []string, want string) bool {
	for _, s := range list {
		if s == want {
			return true
		}
	}
	return false
}

func ChangeSet(r *contract.RemediationReport) *contract.ChangeSet {
	out := &contract.ChangeSet{SchemaVersion: contract.SchemaVersion, Kind: contract.KindChangeSet, Description: "Suggested changes for target " + r.TargetProfile, Changes: []contract.Change{}}
	for _, s := range r.Suggestions {
		for _, c := range s.Changes {
			c.Assumptions = s.Unsupported
			out.Changes = append(out.Changes, c)
		}
	}
	return out
}

func selector(k contract.ResourceKey) *contract.ChangeSelector {
	return &contract.ChangeSelector{Group: k.Group, Kind: k.Kind, Namespace: k.Namespace, Name: k.Name}
}

func named(requirement, kind string) string {
	name, ok := strings.CutPrefix(requirement, kind+"/")
	if !ok {
		return ""
	}
	return name
}
