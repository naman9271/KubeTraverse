package compute

import (
	"sort"
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	limitScheduling = "Free capacity and nodes that an autoscaler could add were not considered."
	nodeInventory   = "node groups that accept the Pod"
)

type nodeGroups struct {
	items  []contract.NodeGroup
	whole  bool
	answer facts.Answer
}

func groupsOf(ctx *rules.Context) (nodeGroups, bool) {
	nodes, a := ctx.Target.Nodes()
	if ctx.Target.CoverageOf(contract.SectionNodePlatforms) == contract.CoverageNotCollected || a.State == facts.Present && len(nodes.Groups) == 0 {
		return nodeGroups{}, false
	}
	g := nodeGroups{answer: a}
	if a.State == facts.Present {
		g.items = nodes.Groups
		g.whole = ctx.Target.CoverageOf(contract.SectionNodePlatforms).Conclusive() && !nodes.GroupsTruncated
	}
	return g, true
}

func (n nodeGroups) incomplete() (facts.Answer, string) {
	a := n.answer
	if a.State == facts.Present {
		a.Missing = append(append([]string{}, a.Missing...), "nodePlatforms: partial")
		a.Reason = "the node inventory is incomplete"
	}
	return a, a.Reason
}

func bound(w *graph.Workload) bool { return input.String(w.Spec, "nodeName") != "" }

func taints(ctx *rules.Context) []rules.Result {
	nodes, ok := groupsOf(ctx)
	if !ok {
		return nil
	}
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		if bound(w) {
			continue
		}
		whole := withRuntimeClass(ctx, w)
		field := w.Field + "/tolerations"
		best, selected, uncertain := FitNo, false, false
		found := map[string]bool{}
		for _, g := range nodes.items {
			fit := Selects(whole, g)
			if fit == FitNo {
				continue
			}
			selected = true
			blocking, doubtful := blockingTaints(whole, g)
			if len(blocking) == 0 {
				best = max(best, fit)
				continue
			}
			uncertain = uncertain || doubtful
			for _, t := range blocking {
				found[t] = true
			}
		}
		names := make([]string, 0, len(found))
		for t := range found {
			names = append(names, t)
		}
		sort.Strings(names)
		a := nodes.answer
		var r rules.Result
		switch {
		case best == FitYes:
			r = rules.Pass(w.Object, field, "At least one observed node group fits the node constraints and has no taint that the workload does not tolerate.")
		case !nodes.whole:
			var why string
			a, why = nodes.incomplete()
			r = rules.Unknown(rules.Warning, w.Object, field, "Whether a node accepts this workload is unknown: %s.", why)
			r.Remediation = "Collect the nodes with --include-nodes, if the operator permits it."
		case best == FitMaybe || uncertain:
			r = rules.Unknown(rules.Information, w.Object, field, "An observed node group could accept this workload, but that depends on labels or taint values that are not collected.")
			r.Missing = append(r.Missing, "node labels: only platform, zone and region values are collected")
			r.Remediation = "Confirm the node labels with the target operator."
		case !selected:
			r = rules.Fail(rules.Warning, w.Object, field, "No single observed node group meets all node constraints of this workload together.")
			r.Remediation = "Add matching nodes, or relax the node selector or affinity for the target."
		default:
			r = rules.Fail(rules.Warning, w.Object, field, "Every observed node group that fits this workload has a taint that it does not tolerate: %s.", strings.Join(names, ", "))
			r.Conditions = names
			r.Remediation = "Add a toleration, or provide nodes without the taint."
		}
		r.Requirement = nodeInventory
		r.Paths = ctx.Graph.Paths(w.Object, r.Requirement)
		out = append(out, r.With(a).Limit(limitScheduling))
	}
	return out
}

func sizes(ctx *rules.Context) []rules.Result {
	nodes, ok := groupsOf(ctx)
	if !ok {
		return nil
	}
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		whole := withRuntimeClass(ctx, w)
		d := demandOf(whole)
		if !d.stated {
			continue
		}
		best, candidate, uncertain := FitNo, false, false
		for _, g := range nodes.items {
			fit := Selects(whole, g)
			if bound(w) {
				fit = FitMaybe
			}
			blocking, doubtful := blockingTaints(whole, g)
			if fit == FitNo || len(blocking) > 0 && !bound(w) {
				uncertain = uncertain || doubtful
				continue
			}
			candidate = true
			if d.fits(g) {
				best = max(best, fit)
			}
		}
		field := w.Field + "/containers"
		wanted := strconv.FormatInt(d.cpuMillis, 10) + "m CPU and " + strconv.FormatInt(mebibytes(d.memory), 10) + " MiB memory"
		a := nodes.answer
		var r rules.Result
		switch {
		case d.broken:
			r = rules.Unknown(rules.Warning, w.Object, field, "A CPU or memory quantity of this workload could not be read, so its size was not compared with the nodes.")
			r.Missing = append(r.Missing, "resources: unreadable quantity")
			r.Remediation = "Correct the quantity."
		case best == FitYes:
			r = rules.Pass(w.Object, field, "One Pod needs %s, and fits on an empty observed node.", wanted)
		case !nodes.whole:
			var why string
			a, why = nodes.incomplete()
			r = rules.Unknown(rules.Warning, w.Object, field, "One Pod needs %s, and whether a node is large enough is unknown: %s.", wanted, why)
			r.Remediation = "Collect the nodes with --include-nodes, if the operator permits it."
		case best == FitMaybe || uncertain:
			r = rules.Unknown(rules.Information, w.Object, field, "One Pod needs %s. An observed node group is large enough, but whether it accepts the workload depends on labels that are not collected.", wanted)
			r.Missing = append(r.Missing, "node labels: only platform, zone and region values are collected")
			r.Remediation = "Confirm the node labels with the target operator."
		case !candidate:
			continue
		default:
			r = rules.Fail(rules.Warning, w.Object, field, "One Pod needs %s, which is more than any suitable observed node offers.", wanted)
			r.Remediation = "Lower the requests, or provide larger nodes."
		}
		r.Requirement = "node with " + wanted
		r.Paths = ctx.Graph.Paths(w.Object, r.Requirement)
		out = append(out, r.With(a).Limit(limitScheduling, "Only a single Pod on an empty node was compared."))
	}
	return out
}

type metricUse struct {
	field string
	group string
	what  string
}

func metricUses(o *input.Object) []metricUse {
	groups := map[string]metricUse{
		"Resource":          {group: "metrics.k8s.io", what: "resource metrics"},
		"ContainerResource": {group: "metrics.k8s.io", what: "container resource metrics"},
		"Pods":              {group: "custom.metrics.k8s.io", what: "Pod metrics"},
		"Object":            {group: "custom.metrics.k8s.io", what: "object metrics"},
		"External":          {group: "external.metrics.k8s.io", what: "external metrics"},
	}
	var out []metricUse
	for i, m := range input.List(o.Body, "spec", "metrics") {
		if use, ok := groups[input.String(m, "type")]; ok {
			use.field = "/spec/metrics/" + strconv.Itoa(i)
			out = append(out, use)
		}
	}
	if len(out) == 0 {
		use := groups["Resource"]
		use.field = "/spec"
		if _, ok := input.Lookup(o.Body, "spec", "targetCPUUtilizationPercentage"); ok {
			use.field = "/spec/targetCPUUtilizationPercentage"
		}
		out = append(out, use)
	}
	return out
}

func suppliedAPIService(ctx *rules.Context, group string) bool {
	for _, o := range ctx.Graph.OfKind("apiregistration.k8s.io", "APIService") {
		if input.String(o.Body, "spec", "group") == group {
			return true
		}
	}
	return false
}

func metrics(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.OfKind("autoscaling", "HorizontalPodAutoscaler") {
		for _, use := range metricUses(o) {
			a := ctx.Target.APIGroup(use.group)
			var r rules.Result
			switch {
			case a.State == facts.Present:
				r = rules.Pass(o, use.field, "The autoscaler uses %s, and the target serves %s.", use.what, use.group)
			case suppliedAPIService(ctx, use.group):
				r = rules.Planned(o, use.field, "The autoscaler uses %s. The supplied manifests register %s, which has not been observed on the target.", use.what, use.group)
				r.Remediation = "Install the metrics server first and confirm that it answers."
				a.Missing = nil
			case a.State == facts.Absent:
				r = rules.Fail(rules.Warning, o, use.field, "The autoscaler uses %s, and the target does not serve %s. The object is accepted, but nothing is scaled.", use.what, use.group)
				r.Remediation = "Install a metrics server or the matching adapter, or set a fixed number of replicas."
			default:
				r = rules.Unknown(rules.Warning, o, use.field, "The autoscaler uses %s, and whether the target provides %s is unknown: %s.", use.what, use.group, a.Reason)
				r.Remediation = "Check the metrics server on the target and collect a new snapshot."
			}
			r.Requirement = "metrics API " + use.group
			r.Paths = ctx.Graph.Paths(o, r.Requirement)
			out = append(out, r.With(a).Limit("Whether the specific metric exists was not checked."))
		}
	}
	return out
}
