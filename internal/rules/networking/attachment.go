package networking

import (
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type answer int

const (
	no answer = iota
	maybe
	yes
)

func least(a, b answer) answer {
	if a < b {
		return a
	}
	return b
}

var protocolKinds = map[string][]string{
	"HTTP":  {"HTTPRoute", "GRPCRoute"},
	"HTTPS": {"HTTPRoute", "GRPCRoute"},
	"TCP":   {"TCPRoute"},
	"UDP":   {"UDPRoute"},
}

func parentGateway(ctx *rules.Context, e graph.Edge) rules.Result {
	r := reference(ctx, e, "parent Gateway")
	if r.Outcome != contract.OutcomePass {
		return r
	}
	section := input.String(e.Ref, "sectionName")
	port, hasPort := input.Int(e.Ref, "port")
	crosses := e.To.Namespace != e.From.Key.Namespace
	label := e.To.String()
	replace := func(with rules.Result, remediation string) rules.Result {
		with.Evidence, with.Requirement, with.Paths, with.Remediation = r.Evidence, r.Requirement, r.Paths, remediation
		with.Limitations = append(with.Limitations, r.Limitations...)
		return with
	}
	if e.Target == nil {
		severity := rules.Warning
		if !crosses && section == "" && !hasPort {
			severity = rules.Information
		}
		u := rules.Unknown(severity, e.From, e.Field, "The parent Gateway %s is recorded as present on the target, and whether its listeners admit this route is unknown.", label)
		u.Missing = append(u.Missing, "listeners of "+label+": not collected")
		return replace(u, "Include the Gateway in the assessed input, or confirm its listeners with the operator.")
	}
	best := no
	listeners := input.List(e.Target.Body, "spec", "listeners")
	for _, l := range listeners {
		if section != "" && input.String(l, "name") != section {
			continue
		}
		if own, ok := input.Int(l, "port"); hasPort && ok && own != port {
			continue
		}
		if a := least(admitsKind(l, e.From.Key), admitsNamespace(ctx, l, e.From.Key.Namespace, e.To.Namespace)); a > best {
			best = a
		}
	}
	switch {
	case best == yes:
		return r
	case best == maybe || len(listeners) == 0:
		u := rules.Unknown(rules.Warning, e.From, e.Field, "The parent Gateway %s is in the supplied manifests, and whether one of its listeners admits this route could not be decided.", label)
		u.Missing = append(u.Missing, "route admission by the listeners of "+label+": not decidable from the manifests")
		return replace(u, "Check the allowedRoutes of the listener against the labels of the route's namespace.")
	}
	return replace(rules.Fail(rules.Warning, e.From, e.Field, "The parent Gateway %s is in the supplied manifests, but none of its listeners admits this route by name, port, kind and namespace.", label),
		"Correct the parent reference, or change allowedRoutes on the listener. Without a setting, a listener admits routes from its own namespace only.")
}

func admitsKind(listener any, route contract.ResourceKey) answer {
	if kinds := input.List(listener, "allowedRoutes", "kinds"); len(kinds) > 0 {
		for _, k := range kinds {
			group, set := input.StringOK(k, "group")
			if input.String(k, "kind") == route.Kind && (!set || group == route.Group) {
				return yes
			}
		}
		return no
	}
	protocol := input.String(listener, "protocol")
	if protocol == "TLS" {
		return admitsTLS(input.String(listener, "tls", "mode"), route.Kind)
	}
	known, ok := protocolKinds[protocol]
	if !ok {
		return maybe
	}
	for _, kind := range known {
		if kind == route.Kind {
			return yes
		}
	}
	return no
}

func admitsTLS(mode, kind string) answer {
	passthrough := mode == "Passthrough"
	switch {
	case kind == "TLSRoute" && passthrough, kind == "TCPRoute" && !passthrough:
		return yes
	case kind == "TLSRoute":
		return maybe
	}
	return no
}

const namespaceNameLabel = "kubernetes.io/metadata.name"

func admitsNamespace(ctx *rules.Context, listener any, route, gateway string) answer {
	same := no
	switch {
	case route == gateway:
		same = yes
	case route == "" || gateway == "":
		same = maybe
	}
	switch input.String(listener, "allowedRoutes", "namespaces", "from") {
	case "", "Same":
		return same
	case "All":
		return yes
	case "None":
		return no
	case "Selector":
	default:
		return maybe
	}
	selector := input.Map(listener, "allowedRoutes", "namespaces", "selector")
	if selector == nil || route == "" || len(input.List(selector, "matchExpressions")) > 0 {
		return maybe
	}
	var labels map[string]any
	if ns := ctx.Graph.Find(contract.ResourceKey{Kind: "Namespace", Name: route}); ns != nil {
		labels = input.Map(ns.Body, "metadata", "labels")
	}
	result := yes
	for k, want := range input.Map(selector, "matchLabels") {
		text, ok := want.(string)
		switch {
		case !ok:
			result = maybe
		case k == namespaceNameLabel && text != route:
			return no
		case k != namespaceNameLabel && !input.SameString(labels[k], text):
			result = maybe
		}
	}
	return result
}

func granted(ctx *rules.Context, e graph.Edge) bool {
	for _, o := range ctx.Graph.OfKind(gatewayGroup, "ReferenceGrant") {
		if o.Key.Namespace != e.To.Namespace {
			continue
		}
		from, to := false, false
		for _, f := range input.List(o.Body, "spec", "from") {
			from = from || input.String(f, "group") == e.From.Key.Group && input.String(f, "kind") == e.From.Key.Kind && input.String(f, "namespace") == e.From.Key.Namespace
		}
		for _, t := range input.List(o.Body, "spec", "to") {
			name := input.String(t, "name")
			to = to || input.String(t, "group") == e.To.Group && input.String(t, "kind") == e.To.Kind && (name == "" || name == e.To.Name)
		}
		if from && to {
			return true
		}
	}
	return false
}
