package storage

import (
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/rules/compute"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const zoneSeparator = "__"

func matchZones(g contract.NodeGroup, key string, zones []string) compute.Fit {
	if key != evidence.LabelZone && g.Zone == "" {
		return compute.FitMaybe
	}
	return compute.MatchExpression(g, evidence.LabelZone, "In", zones)
}

func volumeTerm(g contract.NodeGroup, term any) compute.Fit {
	fit := compute.FitYes
	for _, e := range input.List(term, "matchExpressions") {
		key, operator, values := input.String(e, "key"), input.String(e, "operator"), input.Strings(e, "values")
		one := compute.MatchExpression(g, key, operator, values)
		if evidence.ZoneKey(key) && operator == "In" {
			one = matchZones(g, key, values)
		}
		fit = min(fit, one)
	}
	if len(input.List(term, "matchFields")) > 0 {
		fit = min(fit, compute.FitMaybe)
	}
	return fit
}

type volumeConstraint struct {
	field string
	text  string
	on    func(contract.NodeGroup) compute.Fit
}

func volumeConstraints(o *input.Object) []volumeConstraint {
	var out []volumeConstraint
	if terms := input.List(o.Body, "spec", "nodeAffinity", "required", "nodeSelectorTerms"); len(terms) > 0 {
		var texts []string
		for _, term := range terms {
			var parts []string
			for _, e := range input.List(term, "matchExpressions") {
				parts = append(parts, strings.TrimSpace(input.String(e, "key")+" "+input.String(e, "operator")+" "+strings.Join(input.Strings(e, "values"), " or ")))
			}
			texts = append(texts, strings.Join(parts, " and "))
		}
		out = append(out, volumeConstraint{field: "/spec/nodeAffinity", text: strings.Join(texts, ", or "), on: func(g contract.NodeGroup) compute.Fit {
			fit := compute.FitNo
			for _, term := range terms {
				fit = max(fit, volumeTerm(g, term))
			}
			return fit
		}})
	}
	for _, l := range [][2]string{{evidence.LabelRegion, evidence.LabelRegion}, {evidence.LabelZone, evidence.LabelZone}, {evidence.LabelRegionBeta, evidence.LabelRegion}, {evidence.LabelZoneBeta, evidence.LabelZone}} {
		label, key := l[0], l[1]
		value := input.String(o.Body, "metadata", "labels", label)
		if value == "" {
			continue
		}
		values := strings.Split(value, zoneSeparator)
		out = append(out, volumeConstraint{field: "/metadata/labels/" + input.Escape(label), text: key + " In " + strings.Join(values, " or "), on: func(g contract.NodeGroup) compute.Fit {
			if g.Zone == "" && g.Region == "" {
				return compute.FitYes
			}
			return compute.MatchExpression(g, key, "In", values)
		}})
	}
	return out
}

func classZones(ctx *rules.Context, c graph.Claim) ([]string, string) {
	if c.Mode == graph.ClassEmpty {
		return nil, ""
	}
	if class, a := resolveClass(ctx.Target, c); class != nil && a.State == facts.Present {
		return class.Zones, class.Name
	}
	if c.Mode != graph.ClassNamed {
		return nil, ""
	}
	class := planned(ctx, c.Class)
	if class == nil {
		return nil, ""
	}
	zones := map[string]bool{}
	for _, term := range input.List(class.Body, "allowedTopologies") {
		limited := false
		for _, e := range input.List(term, "matchLabelExpressions") {
			if evidence.ZoneKey(input.String(e, "key")) {
				limited = true
				for _, z := range input.Strings(e, "values") {
					zones[z] = true
				}
			}
		}
		if !limited {
			return nil, ""
		}
	}
	out := make([]string, 0, len(zones))
	for z := range zones {
		out = append(out, z)
	}
	sort.Strings(out)
	return out, c.Class
}

func claimConstraints(ctx *rules.Context, c graph.Claim) []volumeConstraint {
	if c.VolumeName != "" {
		if o := ctx.Graph.Find(contract.ResourceKey{Kind: "PersistentVolume", Name: c.VolumeName}); o != nil {
			return volumeConstraints(o)
		}
		return nil
	}
	zones, name := classZones(ctx, c)
	if len(zones) == 0 {
		return nil
	}
	return []volumeConstraint{{text: "StorageClass " + name + " in zone " + strings.Join(zones, " or "), on: func(g contract.NodeGroup) compute.Fit {
		if g.Zone == "" {
			return compute.FitMaybe
		}
		return compute.MatchExpression(g, evidence.LabelZone, "In", zones)
	}}}
}

func PinsVolumes(ctx *rules.Context) bool {
	for _, o := range ctx.Graph.OfKind("", "PersistentVolume") {
		if len(volumeConstraints(o)) > 0 {
			return true
		}
	}
	for _, c := range ctx.Graph.Claims {
		if len(claimConstraints(ctx, c)) > 0 {
			return true
		}
	}
	return false
}

func best(nodes []contract.NodeGroup, constraints []volumeConstraint, extra func(contract.NodeGroup) compute.Fit) compute.Fit {
	out := compute.FitNo
	for _, g := range nodes {
		fit := extra(g)
		for _, c := range constraints {
			fit = min(fit, c.on(g))
		}
		out = max(out, fit)
	}
	return out
}

func anywhere(contract.NodeGroup) compute.Fit { return compute.FitYes }

func volumeTopology(ctx *rules.Context) []rules.Result {
	nodes, a := ctx.Target.Nodes()
	var groups []contract.NodeGroup
	whole := false
	if a.State == facts.Present {
		groups = nodes.Groups
		whole = ctx.Target.CoverageOf(contract.SectionNodePlatforms).Conclusive() && !nodes.GroupsTruncated && len(groups) > 0
		if !whole {
			a.Missing = append(a.Missing, "node groups: incomplete or not collected")
			a.Reason = "the profile holds no complete list of node groups"
		}
	}
	var out []rules.Result
	unreachable := map[*input.Object]bool{}
	for _, o := range ctx.Graph.OfKind("", "PersistentVolume") {
		constraints := volumeConstraints(o)
		if len(constraints) == 0 {
			continue
		}
		fit := best(groups, constraints, anywhere)
		r := topologyResult(o, constraints[0].field, join(constraints), fit, whole, a, "volume")
		unreachable[o] = r.Outcome == contract.OutcomeFail
		r.Requirement = "node for PersistentVolume/" + o.Key.Name
		r.Paths = ctx.Graph.Paths(o, r.Requirement)
		out = append(out, r)
	}
	claims := map[*input.Object][]graph.Claim{}
	for _, c := range ctx.Graph.Claims {
		claims[c.Object] = append(claims[c.Object], c)
	}
	for _, w := range ctx.Graph.Workloads {
		var constraints []volumeConstraint
		broken := false
		for _, c := range workloadClaims(ctx, w, claims) {
			constraints = append(constraints, claimConstraints(ctx, c)...)
			if o := ctx.Graph.Find(contract.ResourceKey{Kind: "PersistentVolume", Name: c.VolumeName}); o != nil {
				broken = broken || unreachable[o]
			}
		}
		if len(constraints) == 0 || broken {
			continue
		}
		fit := best(groups, constraints, func(g contract.NodeGroup) compute.Fit { return compute.Selects(w, g) })
		r := topologyResult(w.Object, w.Field+"/volumes", join(constraints), fit, whole, a, "workload")
		r.Requirement = "node that reaches the volumes of " + w.Object.Key.String()
		r.Paths = ctx.Graph.Paths(w.Object, r.Requirement)
		out = append(out, r)
	}
	return out
}

func workloadClaims(ctx *rules.Context, w *graph.Workload, claims map[*input.Object][]graph.Claim) []graph.Claim {
	out := append([]graph.Claim{}, claims[w.Object]...)
	for _, e := range ctx.Graph.From(w.Object) {
		if e.Relation == graph.RelClaim && e.Target != nil {
			out = append(out, claims[e.Target]...)
		}
	}
	return out
}

func join(constraints []volumeConstraint) string {
	seen := map[string]bool{}
	var out []string
	for _, c := range constraints {
		if !seen[c.text] {
			seen[c.text] = true
			out = append(out, c.text)
		}
	}
	return strings.Join(out, "; ")
}

func topologyResult(o *input.Object, field, wanted string, fit compute.Fit, whole bool, a facts.Answer, what string) rules.Result {
	var r rules.Result
	switch {
	case fit == compute.FitYes:
		r = rules.Pass(o, field, "An observed node group can reach the storage of this %s: %s.", what, wanted)
		a.Missing = nil
	case fit == compute.FitNo && whole && what == "volume":
		r = rules.Fail(rules.Blocker, o, field, "This volume can be attached only to nodes with %s, and no observed node matches. Pods that use it stay Pending.", wanted)
		r.Remediation = "Restore the data into a new volume on the target, and remove the PersistentVolume from the manifests."
	case fit == compute.FitNo && whole:
		r = rules.Fail(rules.Warning, o, field, "No observed node group meets the node constraints of this workload and reaches its storage at the same time: %s.", wanted)
		r.Remediation = "Align the zones of the workload, its volumes and the StorageClass with the zones of the target."
	default:
		if a.State == facts.Present && whole {
			a.Missing = append(a.Missing, "node labels: only platform, zone and region values are collected")
			a.Reason = "it depends on labels that are not collected"
		}
		r = rules.Unknown(rules.Warning, o, field, "The storage of this %s is limited to %s, and whether a target node can reach it is unknown: %s.", what, wanted, a.Reason)
		r.Remediation = "Collect the nodes with --include-nodes, or confirm the zones with the target operator."
	}
	return r.With(a).Limit("Nodes that an autoscaler could add were not considered.")
}
