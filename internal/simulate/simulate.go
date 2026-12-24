package simulate

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/compare"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/patch"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	MaxSeparate     = 25
	maxSeparateWork = 10_000
)

func Separate(changes, objects int) bool {
	return changes <= MaxSeparate && (changes <= 2 || changes*objects <= maxSeparateWork)
}

type Options struct {
	Assess  assess.Options
	Changes *contract.ChangeSet
}

type Result struct {
	Report *contract.SimulationReport
	Before *contract.Report
	After  *contract.Report
}

func Load(ctx context.Context, path string) (*contract.ChangeSet, error) {
	body, err := input.ReadDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	return Decode(body)
}

func Decode(body map[string]any) (*contract.ChangeSet, error) {
	var c contract.ChangeSet
	if err := profile.DecodeInto(body, contract.KindChangeSet, &c); err != nil {
		return nil, err
	}
	return &c, Check(&c)
}

func Check(c *contract.ChangeSet) error {
	seen := map[string]bool{}
	for i := range c.Changes {
		x := &c.Changes[i]
		if seen[x.ID] {
			return fmt.Errorf("the change ID %q is used twice", evidence.SafeText(x.ID))
		}
		seen[x.ID] = true
		actions := 0
		for _, set := range []bool{len(x.Patch) > 0, x.Merge != nil, x.Delete, x.Create != nil, x.Target != nil} {
			if set {
				actions++
			}
		}
		needsResource := len(x.Patch) > 0 || x.Merge != nil || x.Delete
		if actions != 1 || needsResource != (x.Resource != nil) {
			return fmt.Errorf("change %q must have a resource with one of patch, merge or delete, or else one of create or target", evidence.SafeText(x.ID))
		}
		if t := x.Target; t != nil {
			n := 0
			for _, set := range []bool{t.Add != nil, t.Set != nil, t.Remove != ""} {
				if set {
					n++
				}
			}
			if n != 1 {
				return fmt.Errorf("change %q must use exactly one of add, set or remove for the target", evidence.SafeText(x.ID))
			}
		}
	}
	return nil
}

func whole(v any) any {
	switch t := v.(type) {
	case float64:
		if t == math.Trunc(t) && math.Abs(t) < 1<<53 {
			return int64(t)
		}
	case map[string]any:
		for k, item := range t {
			t[k] = whole(item)
		}
	case []any:
		for i, item := range t {
			t[i] = whole(item)
		}
	}
	return v
}

func normal(v map[string]any) map[string]any {
	out, _ := whole(input.CopyBody(v)).(map[string]any)
	return out
}

type catalogue struct {
	bundle *input.Bundle
	named  map[string][]*input.Object
	gone   map[*input.Object]bool
}

func catalog(b *input.Bundle) *catalogue {
	c := &catalogue{bundle: b, named: make(map[string][]*input.Object, len(b.Objects)), gone: map[*input.Object]bool{}}
	for _, o := range b.Objects {
		c.add(o)
	}
	return c
}

func (c *catalogue) add(o *input.Object) {
	k := o.Key.Kind + "/" + o.Key.Name
	c.named[k] = append(c.named[k], o)
}

func (c *catalogue) finish() {
	if len(c.gone) == 0 {
		return
	}
	kept := make([]*input.Object, 0, len(c.bundle.Objects))
	for _, o := range c.bundle.Objects {
		if !c.gone[o] {
			kept = append(kept, o)
		}
	}
	c.bundle.Objects = kept
}

func (c *catalogue) find(s contract.ChangeSelector, namespace string) (*input.Object, error) {
	want := contract.ResourceKey{Group: input.CanonicalGroup(s.Group, s.Kind), Kind: s.Kind, Namespace: s.Namespace, Name: s.Name}
	var hit *input.Object
	for _, o := range c.named[want.Kind+"/"+want.Name] {
		k := o.Canonical()
		if c.gone[o] || s.Group != "" && k.Group != want.Group {
			continue
		}
		if k.Namespace != want.Namespace && (want.Namespace != "" || k.Namespace != "" && k.Namespace != namespace) && (k.Namespace != "" || want.Namespace != namespace) {
			continue
		}
		if hit != nil {
			return nil, fmt.Errorf("more than one object matches %s; state its group and namespace", evidence.SafeText(want.String()))
		}
		hit = o
	}
	if hit == nil {
		return nil, fmt.Errorf("no supplied object matches %s", evidence.SafeText(want.String()))
	}
	return hit, nil
}

func apply(ctx context.Context, c *catalogue, p *contract.Profile, x contract.Change, namespace string) (string, string, error) {
	switch {
	case x.Target != nil:
		text, err := changeTarget(p, x)
		return text, "", err
	case x.Create != nil:
		raw, err := json.Marshal(x.Create)
		if err != nil {
			return "", "", errors.New("the new object cannot be encoded")
		}
		added, err := input.Load(ctx, input.Options{Files: []input.File{{Path: "changes/" + x.ID + ".json", Content: raw}}, Limits: input.DefaultLimits()})
		if err != nil {
			return "", "", err
		}
		c.bundle.Objects = append(c.bundle.Objects, added.Objects...)
		for _, o := range added.Objects {
			c.add(o)
		}
		k := added.Objects[0].Key
		return "add " + k.String(), k.Identity(), nil
	}
	o, err := c.find(*x.Resource, namespace)
	if err != nil {
		return "", "", err
	}
	name := o.Key.String()
	if x.Delete {
		c.gone[o] = true
		return "remove " + name, o.Identity(), nil
	}
	var body map[string]any
	if x.Merge != nil {
		body, err = patch.Merge(o.Body, normal(x.Merge))
	} else {
		ops := make([]patch.Operation, 0, len(x.Patch))
		for _, op := range x.Patch {
			ops = append(ops, patch.Operation{Op: op.Op, Path: op.Path, From: op.From, Value: whole(op.Value)})
		}
		body, err = patch.Apply(o.Body, ops)
	}
	if err != nil {
		return "", "", err
	}
	if err := o.Replace(body); err != nil {
		return "", "", err
	}
	return "change " + name, o.Identity(), nil
}

func variant(ctx context.Context, opts Options, only string) (assess.Options, []contract.ChangeEffect, []string, error) {
	run := opts.Assess
	run.Bundle = opts.Assess.Bundle.Clone()
	loaded := opts.Assess.Targets[0]
	raw, err := json.Marshal(loaded.Profile)
	if err != nil {
		return run, nil, nil, errors.New("the target profile cannot be copied")
	}
	var p contract.Profile
	if err := json.Unmarshal(raw, &p); err != nil {
		return run, nil, nil, errors.New("the target profile cannot be copied")
	}
	effects := make([]contract.ChangeEffect, 0, len(opts.Changes.Changes))
	var changed []string
	touched := false
	objects := catalog(run.Bundle)
	for _, x := range opts.Changes.Changes {
		if only != "" && x.ID != only {
			continue
		}
		if err := ctx.Err(); err != nil {
			return run, nil, nil, err
		}
		text, id, err := apply(ctx, objects, &p, x, opts.Assess.Namespace)
		if err != nil {
			return run, nil, nil, fmt.Errorf("change %q: %w", evidence.SafeText(x.ID), err)
		}
		touched = touched || x.Target != nil
		changed = append(changed, id)
		effects = append(effects, contract.ChangeEffect{ID: x.ID, Reason: evidence.SafeText(x.Reason), Description: evidence.SafeText(text), Assumptions: evidence.SafeAll(x.Assumptions), Affected: []string{}, Resolved: []string{}, Introduced: []string{}})
	}
	objects.finish()
	if len(run.Bundle.Objects) == 0 {
		return run, nil, nil, errors.New("the changes remove every object")
	}
	target := loaded
	if touched {
		if err := profile.Check(&p); err != nil {
			return run, nil, nil, fmt.Errorf("the changed target is not valid: %w", err)
		}
		if err := evidence.SealProfile(&p); err != nil {
			return run, nil, nil, err
		}
		target = &profile.Loaded{Profile: &p, Digest: p.Integrity.Digest, Verified: loaded.Verified}
	}
	run.Targets = []*profile.Loaded{target}
	return run, effects, changed, nil
}

const maxAffected = 50

func affected(ctx context.Context, before, after *input.Bundle, effects []contract.ChangeEffect, changed []string) error {
	wanted := map[string][]int{}
	for i, id := range changed {
		if id != "" {
			wanted[id] = append(wanted[id], i)
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	steps := map[string]map[string]bool{}
	for _, b := range []*input.Bundle{before, after} {
		g := graph.Build(b)
		for _, o := range g.Objects {
			id := o.Identity()
			if wanted[id] == nil {
				continue
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if steps[id] == nil {
				steps[id] = map[string]bool{}
			}
			for _, p := range g.Paths(o) {
				for _, step := range p {
					if len(steps[id]) < maxAffected {
						steps[id][evidence.SafeText(step)] = true
					}
				}
			}
		}
	}
	for id, list := range wanted {
		names := make([]string, 0, len(steps[id]))
		for step := range steps[id] {
			names = append(names, step)
		}
		sort.Strings(names)
		for _, i := range list {
			effects[i].Affected = names
		}
	}
	return nil
}

func Run(ctx context.Context, opts Options) (*Result, error) {
	if len(opts.Assess.Targets) != 1 {
		return nil, &assess.InputError{Reason: "a simulation needs exactly one target profile"}
	}
	if opts.Changes == nil || len(opts.Changes.Changes) == 0 {
		return nil, &assess.InputError{Reason: "a simulation needs at least one change"}
	}
	if err := Check(opts.Changes); err != nil {
		return nil, &assess.InputError{Reason: err.Error()}
	}
	base := opts.Assess
	base.Bundle = opts.Assess.Bundle.Clone()
	before, err := assess.Run(ctx, base)
	if err != nil {
		return nil, err
	}
	run, effects, changed, err := variant(ctx, opts, "")
	if err != nil {
		return nil, wrap(ctx, err)
	}
	if err := affected(ctx, opts.Assess.Bundle, run.Bundle, effects, changed); err != nil {
		return nil, err
	}
	after, err := assess.Run(ctx, run)
	if err != nil {
		return nil, err
	}
	all, err := compare.Reports(before, after)
	if err != nil {
		return nil, err
	}
	r := &contract.SimulationReport{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindSimulation, Tool: version.Tool(), Simulated: true, Description: evidence.SafeText(opts.Changes.Description),
		TargetProfile: before.Targets[0].ProfileID, ProfileDigest: before.Targets[0].ProfileDigest, InputDigest: before.Input.Digest,
		Before: before.Targets[0].Counts, After: after.Targets[0].Counts, Policy: after.Policy, Changes: effects,
		Resolved: []contract.SimulatedFinding{}, Remaining: []contract.SimulatedFinding{}, Introduced: []contract.SimulatedFinding{}, Unsettled: []contract.SimulatedFinding{},
		Assumptions: evidence.SafeAll(opts.Changes.Assumptions),
		Limitations: []string{
			"This is a calculation on copies of the manifests and the profile. No cluster was contacted or changed.",
			"A simulated target capability is an assumption, not an observation. Collect a new snapshot after the real change.",
			"A finding that disappears because its object or field was removed counts as unsettled, not as resolved.",
		},
	}
	if r.Assumptions == nil {
		r.Assumptions = []string{}
	}
	if r.ChangesDigest, err = evidence.Digest(opts.Changes); err != nil {
		return nil, err
	}
	sortChanges(r, before, after, all)
	switch n := len(opts.Changes.Changes); {
	case n == 1:
		r.Changes[0].Resolved, r.Changes[0].Introduced = ids(r.Resolved), ids(r.Introduced)
	case Separate(n, len(opts.Assess.Bundle.Objects)):
		if err := attribute(ctx, opts, before, r); err != nil {
			return nil, err
		}
	default:
		r.Limitations = append(r.Limitations, fmt.Sprintf("The effect of single changes was not calculated. That is done for up to %d changes, and for fewer when there are many objects.", MaxSeparate))
	}
	return &Result{Report: r, Before: before, After: after}, nil
}

func wrap(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return &assess.InputError{Reason: err.Error()}
}

func attribute(ctx context.Context, opts Options, before *contract.Report, r *contract.SimulationReport) error {
	for i := range r.Changes {
		run, _, _, err := variant(ctx, opts, r.Changes[i].ID)
		if err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			r.Limitations = append(r.Limitations, fmt.Sprintf("Change %q depends on an earlier change, so its own effect was not calculated.", r.Changes[i].ID))
			continue
		}
		after, err := assess.Run(ctx, run)
		if err != nil {
			return err
		}
		diff, err := compare.Reports(before, after)
		if err != nil {
			return err
		}
		var one contract.SimulationReport
		sortChanges(&one, before, after, diff)
		r.Changes[i].Resolved, r.Changes[i].Introduced = ids(one.Resolved), ids(one.Introduced)
	}
	return nil
}

func ids(in []contract.SimulatedFinding) []string {
	out := make([]string, 0, len(in))
	for _, f := range in {
		out = append(out, f.ID)
	}
	return out
}

func sortChanges(r *contract.SimulationReport, before, after *contract.Report, all *contract.ComparisonReport) {
	index := map[string]contract.Finding{}
	for _, f := range before.Findings {
		index["b"+f.ID] = f
	}
	for _, f := range after.Findings {
		index["a"+f.ID] = f
	}
	for _, c := range all.FindingChanges {
		f, ok := index["a"+c.AfterID]
		if !ok || c.Transition == compare.Resolved {
			f = index["b"+c.BeforeID]
		}
		if f.Suppression != nil {
			continue
		}
		s := contract.SimulatedFinding{ID: f.ID, RuleID: f.RuleID, Resource: f.Resource, Field: f.Field, Outcome: f.Outcome, Severity: f.Severity, Message: f.Message, Transition: c.Transition}
		switch c.Transition {
		case compare.Resolved:
			r.Resolved = append(r.Resolved, s)
		case compare.New:
			r.Introduced = append(r.Introduced, s)
		case compare.Unchanged:
			r.Remaining = append(r.Remaining, s)
		default:
			r.Unsettled = append(r.Unsettled, s)
		}
	}
}
