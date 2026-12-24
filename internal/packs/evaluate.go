package packs

import (
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const maxName = 253

type truth int

const (
	no truth = iota
	yes
	unclear
)

type value struct {
	field string
	raw   any
}

type root struct {
	object *input.Object
	body   map[string]any
	field  string
}

func hidden(r root, path []string) bool {
	if r.field != "" || r.object == nil {
		return false
	}
	k := r.object.Key
	switch path[0] {
	case "metadata", "apiVersion", "kind":
		return false
	case "status":
		return true
	}
	if !evidence.BuiltinGroup(k.Group) && k.Group != "gateway.networking.k8s.io" && k.Group != "snapshot.storage.k8s.io" {
		return true
	}
	return k.Group == "" && k.Kind == "Secret" || k.Kind == "StorageClass" && (path[0] == "parameters" || path[0] == "mountOptions") || k.Kind == "CustomResourceDefinition"
}

func resolve(r root, path []string) (found []value, blind bool) {
	level := []value{{r.field, any(r.body)}}
	for depth, step := range path {
		var next []value
		for _, v := range level {
			switch t := v.raw.(type) {
			case map[string]any:
				if step == "*" {
					keys := make([]string, 0, len(t))
					for k := range t {
						keys = append(keys, k)
					}
					sort.Strings(keys)
					for _, k := range keys {
						next = append(next, value{v.field + "/" + input.Escape(k), t[k]})
					}
				} else if item, ok := t[step]; ok && item != nil {
					next = append(next, value{v.field + "/" + input.Escape(step), item})
				} else if depth == 0 && hidden(r, path) {
					blind = true
				}
			case []any:
				for i, item := range t {
					if step == "*" || step == strconv.Itoa(i) {
						next = append(next, value{v.field + "/" + strconv.Itoa(i), item})
					}
				}
			case string:
				blind = blind || t == evidence.Marker
			}
		}
		level = next
	}
	return level, blind || len(level) == 0 && hidden(r, path)
}

func text(v any) (string, bool) {
	switch t := v.(type) {
	case string:
		return t, true
	case bool:
		return strconv.FormatBool(t), true
	case int64:
		return strconv.FormatInt(t, 10), true
	case float64:
		return strconv.FormatFloat(t, 'g', -1, 64), true
	}
	return "", false
}

func (t *test) matches(s string) bool {
	for i, want := range t.Values {
		switch t.Operator {
		case "In", "NotIn":
			if s == want {
				return true
			}
		case "HasPrefix", "NotHasPrefix":
			if strings.HasPrefix(s, want) {
				return true
			}
		default:
			if t.patterns[i].MatchString(s) {
				return true
			}
		}
	}
	return false
}

func (t *test) holds(r root, every bool) truth {
	values, blind := resolve(r, t.path)
	switch t.Operator {
	case "Exists", "NotExists":
		if len(values) == 0 && blind {
			return unclear
		}
		if (len(values) > 0) == (t.Operator == "Exists") {
			return yes
		}
		return no
	}
	hits, misses := 0, 0
	for _, v := range values {
		s, ok := text(v.raw)
		switch {
		case ok && s == evidence.Marker:
			blind = true
		case ok && t.matches(s):
			hits++
		default:
			misses++
		}
	}
	if strings.HasPrefix(t.Operator, "Not") {
		switch {
		case hits > 0:
			return no
		case blind:
			return unclear
		}
		return yes
	}
	switch {
	case every && misses > 0:
		return no
	case !every && hits > 0:
		return yes
	case blind:
		return unclear
	case hits > 0:
		return yes
	}
	return no
}

func (c *packed) roots(ctx *rules.Context) []root {
	kinds := map[string]bool{}
	for _, k := range c.Match.Kinds {
		kinds[k] = true
	}
	var out []root
	for _, o := range ctx.Graph.Objects {
		if !kinds[o.Key.Kind] || c.Match.Group != "" && o.Canonical().Group != input.CanonicalGroup(c.Match.Group, o.Key.Kind) {
			continue
		}
		if c.Match.Scope == "" || c.Match.Scope == ScopeObject {
			out = append(out, root{object: o, body: o.Body})
			continue
		}
		w := ctx.Graph.WorkloadOf(o)
		if w == nil {
			continue
		}
		if c.Match.Scope == ScopeTemplate {
			out = append(out, root{object: o, body: map[string]any{"metadata": w.Meta, "spec": w.Spec}, field: strings.TrimSuffix(w.Field, "/spec")})
			continue
		}
		for _, one := range w.Containers {
			out = append(out, root{object: o, body: one.Body, field: one.Field})
		}
	}
	return out
}

func every(tests []test, r root, strict bool) (truth, string) {
	state, at := yes, ""
	for i := range tests {
		switch tests[i].holds(r, strict) {
		case no:
			return no, tests[i].Path
		case unclear:
			state, at = unclear, tests[i].Path
		}
	}
	return state, at
}

func (c *packed) evaluate(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, r := range c.roots(ctx) {
		if ctx.Stopped != nil && ctx.Stopped() {
			return nil
		}
		applies, at := every(c.when, r, false)
		if applies == no {
			continue
		}
		if c.Requires != nil {
			out = append(out, c.capabilities(ctx, r, applies)...)
			continue
		}
		field := r.field + c.assert[0].Path
		state := applies
		if state == yes {
			state, at = every(c.assert, r, true)
		}
		out = append(out, c.settle(r, field, state, at))
	}
	for i := range out {
		out[i].Paths = ctx.Graph.Paths(out[i].Object, out[i].Requirement)
	}
	return out
}

func (c *packed) finish(res rules.Result, about string) rules.Result {
	res.Requirement = "rule " + c.ID
	if about != "" {
		res.Requirement += " " + about
	}
	res.Limitations = append(res.Limitations, "This rule comes from the "+c.origin+".")
	if res.Outcome != contract.OutcomePass {
		res.Remediation = c.Remediation
	}
	if res.Outcome == contract.OutcomeFail {
		res.Confidence = c.Confidence
	}
	return res
}

func (c *packed) settle(r root, field string, state truth, at string) rules.Result {
	var res rules.Result
	switch state {
	case yes:
		res = rules.Pass(r.object, field, "%s: the condition holds.", c.Title)
	case no:
		res = rules.Fail(c.Severity, r.object, field, "%s", c.Message)
	default:
		res = rules.Unknown(severity(c.Severity), r.object, field, "%s: the value at %s was discarded when the manifest was read, so the condition cannot be decided.", c.Title, at)
		res.Missing = []string{"manifest value " + at + ": not retained"}
	}
	return c.finish(res, r.object.Key.String())
}

func severity(s contract.Severity) contract.Severity {
	if s == contract.SeverityBlocker {
		return contract.SeverityWarning
	}
	return s
}

var planned = map[string][2]string{
	"storageClass":        {"storage.k8s.io", "StorageClass"},
	"csiDriver":           {"storage.k8s.io", "CSIDriver"},
	"ingressClass":        {"networking.k8s.io", "IngressClass"},
	"gatewayClass":        {"gateway.networking.k8s.io", "GatewayClass"},
	"runtimeClass":        {"node.k8s.io", "RuntimeClass"},
	"priorityClass":       {"scheduling.k8s.io", "PriorityClass"},
	"volumeSnapshotClass": {"snapshot.storage.k8s.io", "VolumeSnapshotClass"},
}

func answer(t *facts.Target, capability, name string) facts.Answer {
	switch capability {
	case "storageClass":
		_, a := t.StorageClass(name)
		return a
	case "csiDriver":
		return t.CSIDriver(name)
	case "ingressClass":
		_, a := t.IngressClass(name)
		return a
	case "gatewayClass":
		_, a := t.GatewayClass(name)
		return a
	case "runtimeClass":
		_, a := t.RuntimeClass(name)
		return a
	case "priorityClass":
		return t.PriorityClass(contract.ResourceKey{Group: "scheduling.k8s.io", Kind: "PriorityClass", Name: name})
	case "volumeSnapshotClass":
		_, a := t.VolumeSnapshotClass(name)
		return a
	case "apiGroup":
		return t.APIGroup(name)
	case "nodeArchitecture":
		nodes, a := t.Nodes()
		if a.State != facts.Present {
			return a
		}
		for _, p := range nodes.Platforms {
			if p.Architecture == name {
				return a
			}
		}
		a.State = facts.Absent
		return a
	}
	if declared := t.DeclaredController(name); declared.State != facts.Unknown {
		return declared
	}
	seen, a := t.Controller(name)
	if seen != nil && seen.Ready == 0 {
		a.State = facts.Absent
	} else if a.State == facts.Absent {
		a.State = facts.Unknown
		a.Missing = []string{"controller " + name + ": not recognised on the target"}
	}
	return a
}

func (c *packed) capabilities(ctx *rules.Context, r root, applies truth) []rules.Result {
	q := c.Requires
	values := []value{{r.field + "/", q.Name}}
	blind := false
	if len(c.path) > 0 {
		values, blind = resolve(r, c.path)
	}
	if len(values) == 0 && blind {
		return []rules.Result{c.settle(r, r.field+q.Path, unclear, q.Path)}
	}
	var out []rules.Result
	for _, v := range values {
		name, ok := text(v.raw)
		if !ok || name == "" {
			continue
		}
		if applies == unclear || strings.Contains(name, evidence.Marker) || len(name) > maxName {
			out = append(out, c.settle(r, v.field, unclear, v.field))
			continue
		}
		about := q.Capability + "/" + evidence.SafeText(name)
		if kind, ok := planned[q.Capability]; ok {
			if ctx.Graph.Find(contract.ResourceKey{Group: kind[0], Kind: kind[1], Name: name}) != nil {
				res := c.finish(rules.Planned(r.object, v.field, "%s: %s is created by the supplied manifests, which was not observed on the target.", c.Title, about), about)
				out = append(out, res)
				continue
			}
		}
		a := answer(ctx.Target, q.Capability, name)
		var res rules.Result
		switch a.State {
		case facts.Present:
			res = rules.Pass(r.object, v.field, "%s: the target has %s.", c.Title, about)
		case facts.Absent:
			res = rules.Fail(c.Severity, r.object, v.field, "%s", c.Message)
			res.Conditions = []string{about + " is not available on the target"}
		default:
			res = rules.Unknown(severity(c.Severity), r.object, v.field, "%s: the target evidence does not show whether %s is available.", c.Title, about)
			if len(a.Missing) == 0 {
				a.Missing = []string{fmt.Sprintf("%s: conflicting evidence", about)}
			}
		}
		out = append(out, c.finish(res.With(a), about))
	}
	if blind && len(values) > 0 {
		out = append(out, c.settle(r, r.field+q.Path, unclear, q.Path))
	}
	return out
}
