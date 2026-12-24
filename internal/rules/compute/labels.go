package compute

import (
	"sort"
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type labelTerm struct {
	key      string
	operator string
	text     string
}

type labelGroup struct {
	labels   []labelTerm
	platform *selector
	fields   bool
}

type labelUse struct {
	field string
	name  string
	terms []labelGroup
	fixed *selector
	on    func(contract.NodeGroup) Fit
}

func labelUses(w *graph.Workload) []labelUse {
	var out []labelUse
	required := input.Map(w.Spec, "nodeSelector")
	keys := make([]string, 0, len(required))
	for k := range required {
		if platformLabel(k) == "" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	for _, k := range keys {
		want, _ := required[k].(string)
		text := k + "=" + want
		group := labelGroup{labels: []labelTerm{{key: k, operator: "In", text: text}}, platform: &selector{}}
		out = append(out, labelUse{field: w.Field + "/nodeSelector/" + input.Escape(k), name: text, terms: []labelGroup{group}, fixed: &selector{}, on: func(g contract.NodeGroup) Fit {
			return MatchExpression(g, k, "In", []string{want})
		}})
	}
	if use, ok := affinityUse(w); ok {
		out = append(out, use)
	}
	return out
}

func affinityUse(w *graph.Workload) (labelUse, bool) {
	use := labelUse{field: w.Field + affinityField, fixed: fixedPlatform(w)}
	var names, fields []string
	beyondPlatform := false
	for _, t := range affinityTerms(w) {
		group := labelGroup{platform: platformTerm(t.raw, t.field), fields: len(input.List(t.raw, "matchFields")) > 0}
		var parts []string
		for j, e := range input.List(t.raw, "matchExpressions") {
			l := labelTerm{key: input.String(e, "key"), operator: input.String(e, "operator")}
			l.text = strings.TrimSpace(l.key + " " + l.operator + " " + strings.Join(input.Strings(e, "values"), " or "))
			parts = append(parts, l.text)
			fields = append(fields, t.field+"/matchExpressions/"+strconv.Itoa(j))
			if platformLabel(l.key) == "" {
				group.labels = append(group.labels, l)
			}
		}
		if group.fields {
			parts = append(parts, "a named node")
			fields = append(fields, t.field+"/matchFields")
		}
		beyondPlatform = beyondPlatform || group.fields || len(group.labels) > 0
		use.terms, names = append(use.terms, group), append(names, strings.Join(parts, " and "))
	}
	if !beyondPlatform {
		return use, false
	}
	if len(fields) == 1 {
		use.field = fields[0]
	}
	use.name = strings.Join(names, ", or ")
	terms := input.List(w.Spec, "affinity", "nodeAffinity", "requiredDuringSchedulingIgnoredDuringExecution", "nodeSelectorTerms")
	use.on = func(g contract.NodeGroup) Fit {
		if !use.fixed.allows(contract.Platform{OS: g.OS, Architecture: g.Architecture}) {
			return FitNo
		}
		return MatchTerms(g, terms)
	}
	return use, true
}

type verdict int

const (
	undecided verdict = iota
	met
	unmet
)

type nodeFacts struct {
	counts    map[string]int
	platforms []contract.Platform
	groups    []contract.NodeGroup
	complete  bool
	whole     bool
}

func (t labelTerm) judge(n nodeFacts) verdict {
	present := n.counts[t.key] > 0
	absent := !present && n.complete && evidence.CollectedTopologyKey(t.key)
	negative := t.operator == "NotIn" || t.operator == "DoesNotExist"
	switch {
	case absent && negative:
		return met
	case absent:
		return unmet
	case present && t.operator == "Exists":
		return met
	}
	return undecided
}

func (g labelGroup) judge(n nodeFacts, fixed *selector) verdict {
	possible, together, everywhere := false, false, true
	for _, p := range n.platforms {
		possible = possible || g.platform.allows(p)
		both := g.platform.allows(p) && fixed.allows(p)
		together, everywhere = together || both, everywhere && both
	}
	if !possible && len(g.platform.match) > 0 && n.complete {
		return unmet
	}
	conditions := 0
	if !everywhere {
		conditions++
	}
	state := met
	if g.fields || !together {
		state = undecided
	}
	for _, t := range g.labels {
		switch t.judge(n) {
		case unmet:
			return unmet
		case undecided:
			state = undecided
		}
		if t.operator == "Exists" {
			conditions++
		}
	}
	if state == met && conditions > 1 {
		return undecided
	}
	return state
}

func (u labelUse) judge(n nodeFacts) verdict {
	best := FitNo
	for _, g := range n.groups {
		best = max(best, u.on(g))
	}
	if best == FitYes {
		return met
	}
	if best == FitNo && n.whole {
		return unmet
	}
	out := unmet
	for _, term := range u.terms {
		switch term.judge(n, u.fixed) {
		case met:
			return met
		case undecided:
			out = undecided
		}
	}
	return out
}

func labels(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	nodes, answer := ctx.Target.Nodes()
	observed := nodeFacts{counts: map[string]int{}, platforms: nodes.Platforms, complete: ctx.Target.CoverageOf(contract.SectionNodePlatforms).Conclusive(), groups: nodes.Groups}
	observed.whole = observed.complete && len(nodes.Groups) > 0 && !nodes.GroupsTruncated
	for _, t := range nodes.TopologyKeys {
		observed.counts[t.Key] = t.DistinctValues
	}
	for _, w := range ctx.Graph.Workloads {
		if node := input.String(w.Spec, "nodeName"); node != "" {
			r := rules.Unknown(rules.Warning, w.Object, w.Field+"/nodeName", "The workload names one node directly. Pods stay Pending or are removed when the target has no node with that name, and node names are not collected.")
			r.Missing = append(r.Missing, "node names: not collected")
			r.Remediation = "Remove nodeName and select nodes by label."
			r.Requirement = "one named node"
			r.Paths = ctx.Graph.Paths(w.Object, r.Requirement)
			out = append(out, r)
		}
		for _, use := range labelUses(w) {
			a := answer
			state := undecided
			if a.State == facts.Present {
				state = use.judge(observed)
			}
			var r rules.Result
			switch state {
			case met:
				r = rules.Pass(w.Object, use.field, "Observed nodes satisfy the constraint %s.", use.name)
			case unmet:
				r = rules.Fail(rules.Warning, w.Object, use.field, "The workload requires nodes with %s, and no observed node can satisfy this.", use.name)
				r.Remediation = "Label matching nodes on the target, or change the constraint."
			default:
				if a.State == facts.Present {
					a.Missing = append(append([]string{}, a.Missing...), "node labels: only platform, zone and region values are collected")
					a.Reason = "the profile holds no other label values"
				}
				r = rules.Unknown(rules.Warning, w.Object, use.field, "The workload requires nodes with %s, and whether the target has them is unknown: %s.", use.name, a.Reason)
				r.Remediation = "Confirm the node labels with the target operator, or change the constraint."
			}
			r.Requirement = "node label " + use.name
			r.Paths = ctx.Graph.Paths(w.Object, r.Requirement)
			out = append(out, r.With(a).Limit(limitCapacity))
		}
	}
	return out
}
