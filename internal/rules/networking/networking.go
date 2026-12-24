package networking

import (
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	ingressRef = "https://kubernetes.io/docs/concepts/services-networking/ingress/"
	serviceRef = "https://kubernetes.io/docs/concepts/services-networking/service/"
	gatewayRef = "https://gateway-api.sigs.k8s.io/concepts/conformance/"

	limitReach = "Traffic, DNS, certificates and controller health were not tested."

	networkingGroup = "networking.k8s.io"
	gatewayGroup    = "gateway.networking.k8s.io"

	defaultClass = "default IngressClass"
)

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-NET-001", Version: "1", Category: "networking", Priority: "P0",
			Title: "Named IngressClass exists on the target",
			Doc: rules.Doc{
				Problem:     "No controller picks up an Ingress whose class does not exist, and nothing reports an error.",
				AppliesTo:   "Ingress objects that set ingressClassName or the legacy kubernetes.io/ingress.class annotation.",
				Fields:      []string{"/spec/ingressClassName", "/metadata/annotations/kubernetes.io~1ingress.class"},
				Evidence:    "Complete IngressClass inventory of the target and IngressClass objects in the bundle.",
				Semantics:   "Passes when the class exists. Fails with a blocker when the inventory is complete and the class is absent, and when the API server would reject the field because it is empty or differs from the legacy annotation. Unknown when the inventory is forbidden or partial, when the class is only planned, or when only the legacy annotation is used, because each controller interprets that annotation itself.",
				Limitations: []string{"An IngressClass can exist while its controller is missing or unhealthy."},
				Remediation: "Use a class that the target offers, or install the matching ingress controller.",
				References:  []string{ingressRef + "#ingress-class"},
			},
			Evaluate: named,
		},
		{
			ID: "KT-NET-002", Version: "1", Category: "networking", Priority: "P0",
			Title: "Provider-specific Service and Ingress annotations",
			Doc: rules.Doc{
				Problem:     "Load balancer and ingress annotations are read by one implementation and silently ignored by every other.",
				AppliesTo:   "Service and Ingress annotations that match a documented provider or controller prefix.",
				Fields:      []string{"/metadata/annotations/*"},
				Evidence:    "A fixed list of documented annotation prefixes, the IngressClass controllers of the target, and declared load balancer providers.",
				Semantics:   "Passes when the matching controller or declared provider is present. For an Ingress with a known class, only the controller of that class counts. Fails with a warning when the evidence shows a controller that is known to belong to another integration, or when the load balancer is declared unavailable. Unknown otherwise, including for unfamiliar controller names, for an Ingress whose class cannot be resolved, and when the matching IngressClass is only planned.",
				Limitations: []string{"Only the annotation key is reported. Values are discarded when the manifest is read.", "Unlisted prefixes are not detected."},
				Remediation: "Translate the behaviour that the annotation configured, or remove it if the target does not need it.",
				References:  []string{ingressRef, serviceRef},
			},
			Evaluate: annotations,
		},
		{
			ID: "KT-NET-003", Version: "1", Category: "networking", Priority: "P0",
			Title: "LoadBalancer Services have an implementation",
			Doc: rules.Doc{
				Problem:     "A Service of type LoadBalancer is accepted by any cluster and stays without an address when nothing implements it.",
				AppliesTo:   "Services of type LoadBalancer.",
				Fields:      []string{"/spec/type", "/spec/loadBalancerClass"},
				Evidence:    "An operator declaration about the target's load balancer implementation.",
				Semantics:   "Passes when an implementation is declared and the Service does not ask for a specific loadBalancerClass. Fails with a blocker when it is declared unavailable. Unknown in every other case; it is never inferred from a provider or distribution name.",
				Limitations: []string{"Address allocation, quotas and reachability are not tested."},
				Remediation: "Confirm which component assigns addresses on the target, and record it as a declaration.",
				References:  []string{serviceRef + "#loadbalancer"},
			},
			Evaluate: loadBalancer,
		},
		{
			ID: "KT-NET-004", Version: "1", Category: "networking", Priority: "P1",
			Title: "Ingress without a class has a defined default",
			Doc: rules.Doc{
				Problem:     "An Ingress without a class depends on a default IngressClass or on controller-specific behaviour.",
				AppliesTo:   "Ingress objects that name no class in ingressClassName or the legacy annotation.",
				Fields:      []string{"/spec/ingressClassName"},
				Evidence:    "IngressClass inventory including default annotations.",
				Semantics:   "Passes when exactly one default class exists. Fails with a warning when a complete inventory has no default, or when several defaults exist on a release before 1.25, which rejects such an Ingress. Unknown when several defaults exist on a later release, which picks the newest one, when the default is only planned or the manifests switch it off, when an empty legacy annotation turns defaulting off, or when the inventory is incomplete.",
				Limitations: []string{"Some controllers also serve Ingress objects without a class; that setting is not visible through the API."},
				Remediation: "Set ingressClassName explicitly.",
				References:  []string{ingressRef + "#default-ingress-class"},
			},
			Evaluate: defaults,
		},
		{
			ID: "KT-NET-005", Version: "1", Category: "networking", Priority: "P1",
			Title: "Gateway API class and parent are available",
			Doc: rules.Doc{
				Problem:     "Gateway API resources need a GatewayClass that a controller has accepted, and optional features differ between controllers.",
				AppliesTo:   "Gateway objects and routes that name a parent Gateway.",
				Fields:      []string{"/spec/gatewayClassName", "/spec/parentRefs/*/name"},
				Evidence:    "GatewayClass inventory with the Accepted condition, and Gateway objects in the bundle.",
				Semantics:   "Passes when the class exists and is not rejected by its controller, and when a listener of the parent Gateway in the bundle admits the route by name, port, kind and namespace. Fails with a blocker when the class is confirmed absent, and with a warning when its controller reports that it is not accepted or when no listener admits the route. Unknown when evidence is missing or a parent Gateway is outside the bundle.",
				Limitations: []string{"Listener hostnames, certificates and conflicts between listeners are not evaluated.", "A served API and an accepted class do not prove support for optional features."},
				Remediation: "Pick a class that the target controller accepts, and check its conformance report for the features in use.",
				References:  []string{gatewayRef},
			},
			Evaluate: gateways,
		},
		{
			ID: "KT-NET-006", Version: "1", Category: "networking", Priority: "P1",
			Title: "Route backends resolve to a Service",
			Doc: rules.Doc{
				Problem:     "An Ingress or route can reference a Service that is delivered separately, or not at all.",
				AppliesTo:   "Ingress backends and Gateway API backendRefs that point to Services.",
				Fields:      []string{"/spec/rules/*", "/spec/defaultBackend"},
				Evidence:    "The supplied Services and ReferenceGrants, and operator declarations of existing objects.",
				Semantics:   "Passes when the Service is in the bundle and exposes the referenced port. Fails with a warning when the Service is in the bundle without that port. Unknown when the Service is not in the bundle, or when a route points to another namespace and no ReferenceGrant in the bundle allows it.",
				Limitations: []string{"A Service that is missing from the bundle may already exist on the target.", "Endpoints behind the Service are not checked."},
				Remediation: "Include the Service in the assessed input, or declare that it exists on the target.",
				References:  []string{ingressRef + "#the-ingress-resource"},
			},
			Evaluate: backends,
		},
	}
}

func isIngress(o *input.Object) bool {
	return o.Key.Kind == "Ingress" && input.CanonicalGroup(o.Key.Group, o.Key.Kind) == networkingGroup
}

func annotationField(key string) string {
	return "/metadata/annotations/" + input.Escape(key)
}

func classRequirement(name string) string { return rules.Requirement("IngressClass", name) }

func planned(ctx *rules.Context, group, kind, name string) bool {
	return ctx.Graph.Find(contract.ResourceKey{Group: group, Kind: kind, Name: name}) != nil
}

func named(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		if !isIngress(o) {
			continue
		}
		class, set := input.StringOK(o.Body, "spec", "ingressClassName")
		if legacy, annotated := input.StringOK(o.Body, "metadata", "annotations", evidence.AnnotationIngressClass); set && (class == "" || annotated && legacy != class) {
			out = append(out, rejectedClass(ctx, o, class))
			continue
		}
		if class == "" {
			if legacy := input.String(o.Body, "metadata", "annotations", evidence.AnnotationIngressClass); legacy != "" {
				out = append(out, legacyResult(ctx, o, legacy))
			}
			continue
		}
		const field = "/spec/ingressClassName"
		_, a := ctx.Target.IngressClass(class)
		var r rules.Result
		switch {
		case a.State == facts.Present:
			r = rules.Pass(o, field, "IngressClass %q is present on the target.", class).Limit(limitReach)
		case planned(ctx, networkingGroup, "IngressClass", class):
			r = rules.Planned(o, field, "IngressClass %q is a planned prerequisite: the supplied manifests define it, and it has not been observed on the target.", class).Limit(limitReach)
			r.Remediation = "Apply the class and install its controller before the Ingress."
		case a.State == facts.Absent:
			r = rules.Fail(rules.Blocker, o, field, "IngressClass %q is not present in the complete target inventory.%s", class, offered(ctx)).Limit(limitReach)
			r.Remediation = "Use a class that the target offers, or install the matching ingress controller."
		default:
			r = rules.Unknown(rules.Warning, o, field, "Whether IngressClass %q exists on the target is unknown: %s.", class, a.Reason).Limit(limitReach)
			r.Remediation = "Collect the IngressClass inventory with a role that may list ingressclasses."
		}
		r.Requirement = classRequirement(class)
		r.Paths = ctx.Graph.Paths(o, r.Requirement)
		out = append(out, r.With(a))
	}
	return out
}

func rejectedClass(ctx *rules.Context, o *input.Object, class string) rules.Result {
	reason := "ingressClassName is an empty string, which the API server rejects"
	remediation := "Remove the field to use the default class, or name a class."
	requirement := "valid ingressClassName"
	if class != "" {
		reason = "ingressClassName and the legacy class annotation name different classes, which the API server rejects when the Ingress is created"
		remediation = "Remove the legacy annotation."
	}
	r := rules.Fail(rules.Blocker, o, "/spec/ingressClassName", "%s.", reason)
	r.Remediation = remediation
	r.Requirement = requirement
	r.Paths = ctx.Graph.Paths(o)
	return r
}

func legacyResult(ctx *rules.Context, o *input.Object, class string) rules.Result {
	_, a := ctx.Target.IngressClass(class)
	severity := rules.Warning
	detail := "No IngressClass with that name was confirmed on the target"
	if a.State == facts.Present {
		severity = rules.Information
		detail = "The target has an IngressClass with the same name, but a controller has to honour the annotation"
	}
	r := rules.Unknown(severity, o, annotationField(evidence.AnnotationIngressClass), "The Ingress selects its controller with the legacy class annotation %q. %s.", class, detail).Limit(limitReach)
	r.Missing = append(r.Missing, "controller handling of the legacy ingress class annotation: not observable")
	r.Requirement = classRequirement(class)
	r.Paths = ctx.Graph.Paths(o, r.Requirement)
	r.Remediation = "Replace the annotation with ingressClassName."
	return r.With(a)
}

func offered(ctx *rules.Context) string {
	classes := ctx.Target.Profile.Capabilities.IngressClasses.Value
	if len(classes) == 0 {
		return " The target has no IngressClasses."
	}
	names := make([]string, 0, len(classes))
	for i, c := range classes {
		if i == 5 {
			names = append(names, "and others")
			break
		}
		names = append(names, c.Name)
	}
	return " The target offers: " + strings.Join(names, ", ") + "."
}

func annotations(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		if !isIngress(o) && (o.Key.Group != "" || o.Key.Kind != "Service") {
			continue
		}
		found := input.Map(o.Body, "metadata", "annotations")
		keys := make([]string, 0, len(found))
		for k := range found {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			p, ok := match(o.Key.Kind, k)
			if !ok {
				continue
			}
			r := annotationResult(ctx, o, k, p)
			r.Requirement = p.integration
			r.Paths = ctx.Graph.Paths(o, p.integration)
			out = append(out, r.Limit("Only the annotation key was read; its value was discarded."))
		}
	}
	return out
}

func annotationResult(ctx *rules.Context, o *input.Object, key string, p pattern) rules.Result {
	field := annotationField(key)
	if len(p.controllers) > 0 {
		classes, a := ctx.Target.IngressControllers()
		own := ownClass(ctx, o)
		if own.known {
			return ownClassResult(o, field, key, p, own).With(a)
		}
		for _, c := range classes {
			for _, want := range p.controllers {
				if c.Controller == want && a.State == facts.Present {
					if isIngress(o) {
						reason := "which class this Ingress uses could not be determined"
						if own.name != "" {
							reason = "the class \"" + own.name + "\" of this Ingress was not found"
						}
						r := rules.Unknown(rules.Warning, o, field, "Annotation %q belongs to %s. The target has a class for that controller, but %s.", key, p.integration, reason)
						r.Missing = append(r.Missing, "controller of this Ingress: unknown")
						r.Remediation = "Set ingressClassName to a class that the matching controller serves."
						return r.With(a)
					}
					return rules.Pass(o, field, "Annotation %q belongs to %s, and the target has an IngressClass for that controller.", key, p.integration).With(a)
				}
			}
		}
		if plannedController(ctx, p.controllers) {
			r := rules.Planned(o, field, "Annotation %q belongs to %s. The supplied manifests define an IngressClass for that controller, and it has not been observed on the target.", key, p.integration)
			r.Remediation = "Install the controller and its class before the Ingress."
			return r.With(a)
		}
		if foreign := unrecognised(classes); foreign != "" && a.State == facts.Present {
			return unrecognisedResult(o, field, key, p, foreign).With(a)
		}
		if a.State == facts.Absent || a.State == facts.Present && ctx.Target.CoverageOf(contract.SectionIngressClasses).Conclusive() {
			r := rules.Fail(rules.Warning, o, field, "Annotation %q belongs to %s, and no IngressClass on the target uses that controller, so the setting would be ignored.", key, p.integration).
				Limit("A controller can run without an IngressClass; that case is not visible here.")
			r.Remediation = "Find the equivalent setting for the target controller. See " + p.reference + "."
			return r.With(a)
		}
		r := rules.Unknown(rules.Warning, o, field, "Annotation %q belongs to %s, and whether the target runs that controller is unknown.", key, p.integration)
		r.Remediation = "Collect the IngressClass inventory of the target."
		if a.State == facts.Present {
			a.Missing = append(a.Missing, "ingressClasses: partial")
		}
		return r.With(a)
	}
	a := ctx.Target.LoadBalancer()
	provider := ctx.Target.LoadBalancerProvider()
	switch {
	case a.State == facts.Present && provider == p.provider:
		return rules.Pass(o, field, "Annotation %q belongs to %s, which is the declared load balancer provider of the target.", key, p.integration).With(a)
	case a.State == facts.Present && provider != "":
		r := rules.Fail(rules.Warning, o, field, "Annotation %q belongs to %s, but the target is declared to use a different load balancer provider.", key, p.integration)
		r.Remediation = "Translate the setting for the target provider. See " + p.reference + "."
		return r.With(a)
	case a.State == facts.Absent:
		r := rules.Fail(rules.Warning, o, field, "Annotation %q belongs to %s, and the target is declared to have no load balancer implementation.", key, p.integration)
		r.Remediation = "Expose the workload another way, or install a load balancer implementation."
		return r.With(a)
	}
	r := rules.Unknown(rules.Warning, o, field, "Annotation %q belongs to %s, and whether the target provides that integration is unknown.", key, p.integration)
	if len(a.Missing) == 0 {
		a.Missing = []string{"loadBalancer provider: not declared"}
	}
	r.Remediation = "Declare the load balancer provider of the target, or translate the setting. See " + p.reference + "."
	return r.With(a)
}

type ingressClass struct {
	name       string
	controller string
	planned    bool
	known      bool
}

func resolveClass(ctx *rules.Context, name string) ingressClass {
	if class, a := ctx.Target.IngressClass(name); class != nil && a.State == facts.Present {
		return ingressClass{name: name, controller: class.Controller, known: class.Controller != ""}
	}
	o := ctx.Graph.Find(contract.ResourceKey{Group: networkingGroup, Kind: "IngressClass", Name: name})
	if o == nil {
		return ingressClass{name: name}
	}
	controller := input.String(o.Body, "spec", "controller")
	return ingressClass{name: name, controller: controller, planned: true, known: controller != ""}
}

func ownClass(ctx *rules.Context, o *input.Object) ingressClass {
	if !isIngress(o) {
		return ingressClass{}
	}
	if name := input.String(o.Body, "spec", "ingressClassName"); name != "" {
		return resolveClass(ctx, name)
	}
	if name, annotated := input.StringOK(o.Body, "metadata", "annotations", evidence.AnnotationIngressClass); annotated {
		return resolveClass(ctx, name)
	}
	found, a := ctx.Target.DefaultIngressClasses()
	if on, off := suppliedDefaults(ctx); a.State == facts.Present && len(found) == 1 && len(on) == 0 && !off[found[0].Name] {
		return resolveClass(ctx, found[0].Name)
	}
	return ingressClass{}
}

func ownClassResult(o *input.Object, field, key string, p pattern, own ingressClass) rules.Result {
	matches := false
	for _, want := range p.controllers {
		matches = matches || own.controller == want
	}
	switch {
	case !matches && !recognised(own.controller):
		return unrecognisedResult(o, field, key, p, own.controller)
	case !matches:
		r := rules.Fail(rules.Warning, o, field, "Annotation %q belongs to %s, but IngressClass %q of this Ingress is served by controller %q, so the setting would be ignored.", key, p.integration, own.name, own.controller)
		r.Remediation = "Find the equivalent setting for the target controller. See " + p.reference + "."
		return r
	case own.planned:
		r := rules.Planned(o, field, "Annotation %q belongs to %s, which serves IngressClass %q. The supplied manifests define that class, and it has not been observed on the target.", key, p.integration, own.name)
		r.Remediation = "Install the controller and its class before the Ingress."
		return r
	}
	return rules.Pass(o, field, "Annotation %q belongs to %s, and the target has an IngressClass for that controller.", key, p.integration)
}

func recognised(controller string) bool {
	for _, p := range patterns {
		for _, c := range p.controllers {
			if c == controller {
				return true
			}
		}
	}
	return false
}

func unrecognised(classes []contract.IngressClass) string {
	for _, c := range classes {
		if !recognised(c.Controller) {
			return c.Controller
		}
	}
	return ""
}

func unrecognisedResult(o *input.Object, field, key string, p pattern, controller string) rules.Result {
	r := rules.Unknown(rules.Warning, o, field, "Annotation %q belongs to %s. Whether controller %q on the target reads it is unknown, because a second instance or a managed offering can use its own controller name.", key, p.integration, controller)
	r.Missing = append(r.Missing, "implementation behind controller "+controller+": not known")
	r.Remediation = "Check the controller documentation. See " + p.reference + "."
	return r
}

func plannedController(ctx *rules.Context, controllers []string) bool {
	for _, o := range ctx.Graph.OfKind(networkingGroup, "IngressClass") {
		for _, want := range controllers {
			if input.String(o.Body, "spec", "controller") == want {
				return true
			}
		}
	}
	return false
}

func suppliedDefaults(ctx *rules.Context) (on []string, off map[string]bool) {
	off = map[string]bool{}
	for _, o := range ctx.Graph.OfKind(networkingGroup, "IngressClass") {
		if v, stated := input.StringOK(o.Body, "metadata", "annotations", evidence.AnnotationDefaultIngressClass); v == "true" {
			on = append(on, o.Key.Name)
		} else if stated {
			off[o.Key.Name] = true
		}
	}
	return on, off
}

func loadBalancer(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		if o.Key.Group != "" || o.Key.Kind != "Service" || input.String(o.Body, "spec", "type") != "LoadBalancer" {
			continue
		}
		const field = "/spec/type"
		a := ctx.Target.LoadBalancer()
		class := input.String(o.Body, "spec", "loadBalancerClass")
		var r rules.Result
		switch {
		case a.State == facts.Present && class != "":
			r = rules.Unknown(rules.Warning, o, "/spec/loadBalancerClass", "The Service asks for load balancer class %q, and whether the recorded implementation serves that class is unknown.", class)
			r.Missing = append(r.Missing, "loadBalancerClass: not collected")
			r.Remediation = "Confirm the class with the target operator, or remove the field to use the default implementation."
		case a.State == facts.Present:
			r = rules.Pass(o, field, "A load balancer implementation is recorded for the target.")
		case a.State == facts.Absent:
			r = rules.Fail(rules.Blocker, o, field, "The Service needs a load balancer, and the target is recorded as having no implementation.")
			r.Remediation = "Install an implementation such as MetalLB, or expose the Service another way."
		default:
			r = rules.Unknown(rules.Warning, o, field, "The Service needs a load balancer, and the target implementation is unknown: %s.", a.Reason)
			r.Remediation = "Create a test Service of type LoadBalancer on a non-production target or ask its operator, then record the answer as a declaration."
		}
		r.Requirement = "LoadBalancer implementation"
		r.Paths = ctx.Graph.Paths(o, r.Requirement)
		out = append(out, r.With(a).Limit("Address allocation and reachability were not tested."))
	}
	return out
}

func defaults(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	pending, off := suppliedDefaults(ctx)
	for _, o := range ctx.Graph.Objects {
		if !isIngress(o) {
			continue
		}
		legacy, annotated := input.StringOK(o.Body, "metadata", "annotations", evidence.AnnotationIngressClass)
		if _, set := input.StringOK(o.Body, "spec", "ingressClassName"); set || legacy != "" {
			continue
		}
		const field = "/spec/ingressClassName"
		found, a := ctx.Target.DefaultIngressClasses()
		names := make([]string, 0, len(found))
		observed := map[string]bool{}
		for _, c := range found {
			names = append(names, c.Name)
			observed[c.Name] = true
		}
		var additional []string
		for _, name := range pending {
			if !observed[name] {
				additional = append(additional, name)
			}
		}
		var r rules.Result
		switch {
		case annotated:
			r = rules.Unknown(rules.Warning, o, annotationField(evidence.AnnotationIngressClass), "The legacy class annotation is present but empty. The API server then assigns no default class, and each controller decides whether to serve the Ingress.")
			r.Missing = append(r.Missing, "controller handling of the legacy ingress class annotation: not observable")
			a.Missing = nil
		case a.Known() && len(found) == 1 && len(pending) == 0 && off[names[0]]:
			r = rules.Unknown(rules.Warning, o, field, "The Ingress names no class. The target default is %q, and the supplied manifests switch that setting off.", names[0])
			r.Missing = append(r.Missing, "ingressClasses: default after the manifests are applied")
		case a.Known() && len(found) == 0 && len(additional) == 1:
			r = rules.Planned(o, field, "The Ingress names no class. The default IngressClass %q is planned in the supplied manifests and has not been observed on the target.", additional[0])
		case a.Known() && len(additional) > 0:
			r = rules.Unknown(rules.Warning, o, field, "The Ingress names no class, and several classes would be marked as default once the supplied manifests are applied: %s.", strings.Join(append(names, additional...), ", "))
			r.Missing = append(r.Missing, "ingressClasses: ambiguous default")
		case !a.Known():
			r = rules.Unknown(rules.Warning, o, field, "The Ingress names no class, and the target default is unknown: %s.", a.Reason)
		case len(found) == 1:
			r = rules.Pass(o, field, "The Ingress uses the target default IngressClass %q.", names[0])
		case len(found) == 0:
			r = rules.Fail(rules.Warning, o, field, "The Ingress names no class, and the complete target inventory has no default.").
				Limit("Some controllers are configured to serve Ingress objects without a class.")
		default:
			r = ambiguousDefault(ctx, o, field, names)
		}
		if r.Outcome != contract.OutcomePass {
			r.Remediation = "Set ingressClassName explicitly."
		}
		r.Requirement = defaultClass
		r.Paths = ctx.Graph.Paths(o, defaultClass)
		out = append(out, r.With(a).Limit(limitReach))
	}
	return out
}

func ambiguousDefault(ctx *rules.Context, o *input.Object, field string, names []string) rules.Result {
	major, minor, version := ctx.Target.ServerVersion()
	if version.State == facts.Present && major == 1 && minor < 25 {
		return rules.Fail(rules.Warning, o, field, "The Ingress names no class, and several classes are marked as default: %s. This Kubernetes release rejects a new Ingress in that situation.", strings.Join(names, ", ")).With(version)
	}
	r := rules.Unknown(rules.Warning, o, field, "The Ingress names no class, and several classes are marked as default: %s. Current Kubernetes releases pick the newest one, and creation times are not collected.", strings.Join(names, ", "))
	r.Missing = append(r.Missing, "ingressClasses: ambiguous default")
	return r
}

func gateways(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, e := range ctx.Graph.Edges {
		o := e.From
		switch e.Relation {
		case graph.RelGatewayClass:
			class, a := ctx.Target.GatewayClass(e.To.Name)
			var r rules.Result
			switch {
			case a.State == facts.Present && class != nil && class.Accepted == "False":
				r = rules.Fail(rules.Warning, o, e.Field, "GatewayClass %q is present, but its controller reports it as not accepted.", e.To.Name)
				r.Remediation = "Fix the GatewayClass on the target, or choose an accepted class."
			case a.State == facts.Present:
				r = rules.Pass(o, e.Field, "GatewayClass %q is present on the target.", e.To.Name)
				if class == nil || class.Accepted != "True" {
					r = r.Limit("The controller has not reported this class as accepted.")
				}
			case e.Target != nil:
				r = rules.Planned(o, e.Field, "GatewayClass %q is planned in the supplied manifests.", e.To.Name)
				r.Remediation = "Apply the class and confirm that a controller accepts it."
			case a.State == facts.Absent:
				r = rules.Fail(rules.Blocker, o, e.Field, "GatewayClass %q is not present on the target.", e.To.Name)
				r.Remediation = "Install a Gateway controller, or use a class that the target offers."
			default:
				r = rules.Unknown(rules.Warning, o, e.Field, "Whether GatewayClass %q exists on the target is unknown: %s.", e.To.Name, a.Reason)
				r.Remediation = "Collect the GatewayClass inventory."
			}
			r.Requirement = rules.Requirement("GatewayClass", e.To.Name)
			r.Paths = ctx.Graph.Paths(o, r.Requirement)
			out = append(out, r.With(a).Limit("Support for optional Gateway API features depends on the controller.", limitReach))
		case graph.RelParentGateway:
			if e.To.Kind != "Gateway" {
				continue
			}
			r := parentGateway(ctx, e)
			out = append(out, r.Limit(limitReach))
		}
	}
	return out
}

func reference(ctx *rules.Context, e graph.Edge, role string) rules.Result {
	label := e.To.String()
	var r rules.Result
	if e.Target != nil {
		r = rules.Pass(e.From, e.Field, "The %s %s is in the supplied manifests.", role, label)
	} else {
		a := ctx.Target.Object(e.To)
		switch a.State {
		case facts.Present:
			r = rules.Pass(e.From, e.Field, "The %s %s is recorded as present on the target.", role, label)
		case facts.Absent:
			r = rules.Fail(rules.Blocker, e.From, e.Field, "The %s %s is not in the supplied manifests and is recorded as missing on the target.", role, label)
			r.Remediation = "Create the object on the target, or include it in the deployment."
		default:
			r = rules.Unknown(rules.Warning, e.From, e.Field, "The %s %s is not in the supplied manifests, and its presence on the target is unknown.", role, label)
			r.Remediation = "Include the object in the assessed input, or declare that it exists on the target."
		}
		r = r.With(a)
	}
	r.Requirement = label
	r.Paths = ctx.Graph.Paths(e.From, label)
	return r
}

func backends(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, e := range ctx.Graph.Edges {
		if e.Relation != graph.RelBackend {
			continue
		}
		r := reference(ctx, e, "backend")
		if e.Target != nil && e.Port != nil && !exposes(e.Target, e.Port) {
			r = rules.Fail(rules.Warning, e.From, e.Field, "The backend %s is in the supplied manifests, but it does not expose the referenced port.", e.To.String())
			r.Requirement = e.To.String()
			r.Paths = ctx.Graph.Paths(e.From, e.To.String())
			r.Remediation = "Align the backend port with a port of the Service."
		}
		if r.Outcome != contract.OutcomeFail && e.From.Key.Group == gatewayGroup && e.To.Namespace != e.From.Key.Namespace && !granted(ctx, e) {
			r = rules.Unknown(rules.Warning, e.From, e.Field, "The backend %s is in another namespace, and no ReferenceGrant in the supplied manifests allows the reference.", e.To.String())
			r.Missing = append(r.Missing, "referenceGrants in Namespace/"+e.To.Namespace+": not collected")
			r.Requirement = e.To.String()
			r.Paths = ctx.Graph.Paths(e.From, e.To.String())
			r.Remediation = "Include the ReferenceGrant in the assessed input, or confirm with the owner of the namespace that it exists."
		}
		out = append(out, r.Limit("Endpoints behind the Service were not checked."))
	}
	return out
}

func exposes(service *input.Object, port any) bool {
	ports := input.List(service.Body, "spec", "ports")
	if len(ports) == 0 {
		return true
	}
	for _, p := range ports {
		switch want := port.(type) {
		case int64:
			if n, ok := input.Int(p, "port"); ok && n == want {
				return true
			}
		case string:
			if want == "use-annotation" || input.String(p, "name") == want {
				return true
			}
		default:
			return true
		}
	}
	return false
}
