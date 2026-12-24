package operations

import (
	"sort"

	"github.com/naman9271/kubetraverse/internal/controllers"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-OPS-001", Version: "1", Category: "controllers", Priority: "P1",
			Title: "Controller behind a dependency is running",
			Doc: rules.Doc{
				Problem:     "An installed CRD, IngressClass or StorageClass proves only that a name exists. Nothing happens to the object when the controller behind it is missing or down.",
				AppliesTo:   "Custom resources, VolumeSnapshots, Ingress and Gateway classes, and StorageClasses that the manifests use, by name or as the default of the target.",
				Fields:      []string{"/apiVersion", "/spec/ingressClassName", "/spec/gatewayClassName", "spec/storageClassName"},
				Evidence:    "The optional list of recognised controller images with their desired and ready replicas, and declarations about controllers.",
				Semantics:   "Passes when a recognised controller had a ready replica or is declared available. Fails with a warning when it was found without a ready replica, and with a blocker when it is declared unavailable. Unknown with a warning when the controller is not recognised or was not found, because managed platforms can run it outside the cluster. Unknown with information severity when the manifests install it. Unknown once, with information severity, when controllers were not collected.",
				Limitations: []string{"Only well-known images are recognised. Names of other workloads are never recorded.", "A ready replica does not prove that the controller can do its work."},
				Remediation: "Install or repair the controller, or declare it when it runs outside the cluster.",
				References:  []string{"https://kubernetes.io/docs/concepts/extend-kubernetes/operator/"},
			},
			Evaluate: running,
		},
		{
			ID: "KT-OPS-002", Version: "1", Category: "controllers", Priority: "P1",
			Title: "NetworkPolicies are enforced",
			Doc: rules.Doc{
				Problem:     "Every cluster accepts NetworkPolicies, and a cluster without a network plugin that supports them ignores them silently.",
				AppliesTo:   "NetworkPolicy objects.",
				Fields:      []string{"/spec"},
				Evidence:    "Recognised network plugins with a ready replica, and declarations about NetworkPolicy support.",
				Semantics:   "Passes when a recognised plugin with NetworkPolicy support is ready, or support is declared. Fails with a warning when support is declared unavailable. Unknown with a warning otherwise.",
				Limitations: []string{"Some platforms enforce policies in a component that cannot be recognised, such as K3s and recent kind versions.", "The effect of a policy is not tested."},
				Remediation: "Confirm the network plugin with the target operator and record it as a declaration.",
				References:  []string{"https://kubernetes.io/docs/concepts/services-networking/network-policies/#prerequisites"},
			},
			Evaluate: policies,
		},
	}
}

type use struct {
	object  *input.Object
	field   string
	subject string
	known   controllers.Known
	found   bool
	tail    []string
}

func uses(ctx *rules.Context) []use {
	var out []use
	for _, o := range ctx.Graph.Objects {
		group := o.Key.Group
		snapshot := group == "snapshot.storage.k8s.io" && o.Key.Kind == "VolumeSnapshot"
		if !snapshot && (evidence.BuiltinGroup(group) || group == "gateway.networking.k8s.io" || group == "snapshot.storage.k8s.io") {
			continue
		}
		if a := ctx.Target.API(group, o.Key.Version, o.Key.Kind); a.State == facts.Absent {
			continue
		}
		k, ok := controllers.ByAPI(group, o.Key.Kind)
		out = append(out, use{object: o, field: "/apiVersion", subject: group, known: k, found: ok})
	}
	for _, e := range ctx.Graph.Edges {
		var implementation string
		switch e.Relation {
		case graph.RelIngressClass:
			implementation = classController(ctx, e, "spec", "controller")
		case graph.RelGatewayClass:
			implementation = classController(ctx, e, "spec", "controllerName")
		case graph.RelStorageClass:
			implementation = classController(ctx, e, "provisioner")
		}
		if implementation == "" || implementation == "kubernetes.io/no-provisioner" {
			continue
		}
		out = append(out, implemented(e.From, e.Field, implementation, e.Via, e.To.String()))
	}
	return append(out, defaultUses(ctx)...)
}

func implemented(o *input.Object, field, implementation string, tail ...string) use {
	k, ok := controllers.ByImplementation(implementation)
	u := use{object: o, field: field, subject: implementation, known: k, found: ok}
	for _, step := range tail {
		if step != "" {
			u.tail = append(u.tail, step)
		}
	}
	return u
}

func defaultUses(ctx *rules.Context) []use {
	var out []use
	if classes, a := ctx.Target.DefaultStorageClasses(); a.State == facts.Present && len(classes) == 1 && classes[0].Provisioner != "kubernetes.io/no-provisioner" {
		for _, c := range ctx.Graph.Claims {
			if c.Mode == graph.ClassOmitted && c.VolumeName == "" {
				out = append(out, implemented(c.Object, c.ClassField, classes[0].Provisioner, c.Label, rules.Requirement("StorageClass", classes[0].Name)))
			}
		}
	}
	if classes, a := ctx.Target.DefaultIngressClasses(); a.State == facts.Present && len(classes) == 1 && classes[0].Controller != "" {
		for _, o := range ctx.Graph.Objects {
			if o.Key.Kind != "Ingress" || input.CanonicalGroup(o.Key.Group, o.Key.Kind) != "networking.k8s.io" {
				continue
			}
			_, named := input.StringOK(o.Body, "spec", "ingressClassName")
			_, annotated := input.StringOK(o.Body, "metadata", "annotations", evidence.AnnotationIngressClass)
			if !named && !annotated {
				out = append(out, implemented(o, "/spec/ingressClassName", classes[0].Controller, rules.Requirement("IngressClass", classes[0].Name)))
			}
		}
	}
	return out
}

func classController(ctx *rules.Context, e graph.Edge, path ...string) string {
	switch e.Relation {
	case graph.RelIngressClass:
		if c, a := ctx.Target.IngressClass(e.To.Name); c != nil && a.State == facts.Present {
			return c.Controller
		}
	case graph.RelGatewayClass:
		if c, a := ctx.Target.GatewayClass(e.To.Name); c != nil && a.State == facts.Present {
			return c.Controller
		}
	case graph.RelStorageClass:
		if c, a := ctx.Target.StorageClass(e.To.Name); c != nil && a.State == facts.Present {
			return c.Provisioner
		}
	}
	if e.Target != nil {
		return input.String(e.Target.Body, path...)
	}
	return ""
}

func suppliedControllers(ctx *rules.Context) map[string]string {
	out := map[string]string{}
	for _, w := range ctx.Graph.Workloads {
		for _, c := range w.Containers {
			if k, ok := controllers.ByImage(input.String(c.Body, "image")); ok && out[k.Name] == "" {
				out[k.Name] = w.Object.Key.String()
			}
		}
	}
	return out
}

func running(ctx *rules.Context) []rules.Result {
	all := uses(ctx)
	if len(all) == 0 {
		return nil
	}
	uncollected := ctx.Target.CoverageOf(contract.SectionControllers) == contract.CoverageNotCollected
	supplied := suppliedControllers(ctx)
	pending := map[string]bool{}
	var out []rules.Result
	for _, u := range all {
		r, settled := judge(ctx, u, supplied)
		if !settled && uncollected {
			pending[u.subject] = true
			continue
		}
		r.Requirement = "running controller for " + u.subject
		r.Paths = ctx.Graph.Paths(u.object, append(append([]string{}, u.tail...), r.Requirement)...)
		out = append(out, r)
	}
	if len(pending) > 0 {
		names := make([]string, 0, len(pending))
		for n := range pending {
			names = append(names, evidence.SafeText(n))
		}
		sort.Strings(names)
		shown := names
		if len(shown) > 8 {
			shown = append(append([]string{}, shown[:8]...), "and others")
		}
		_, a := ctx.Target.Controller("")
		r := rules.Unknown(rules.Information, nil, "/coverage/"+string(contract.SectionControllers), "The state of the controllers behind these dependencies was not collected: %s.", list(shown)).With(a)
		r.Resource = contract.ResourceKey{Group: "kubetraverse", Version: contract.SchemaVersion, Kind: contract.KindProfile, Name: ctx.Target.ID()}
		r.Conditions = names
		r.Remediation = "Collect the snapshot with --include-controllers, or declare the controllers."
		r.Requirement = "state of the controllers on the target"
		out = append(out, r)
	}
	return out
}

func list(items []string) string {
	out := ""
	for i, s := range items {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}

func declared(ctx *rules.Context, u use) facts.Answer {
	if u.found {
		if a := ctx.Target.DeclaredController(u.known.Name); a.State != facts.Unknown {
			return a
		}
	}
	return ctx.Target.DeclaredController(u.subject)
}

func judge(ctx *rules.Context, u use, supplied map[string]string) (rules.Result, bool) {
	d := declared(ctx, u)
	switch d.State {
	case facts.Present:
		return rules.Pass(u.object, u.field, "The controller for %s is declared available on the target.", u.subject).With(d), true
	case facts.Absent:
		r := rules.Fail(rules.Blocker, u.object, u.field, "The controller for %s is declared unavailable on the target.", u.subject).With(d)
		r.Remediation = "Install the controller before the objects that need it."
		return r, true
	}
	if !u.found {
		r := rules.Unknown(rules.Warning, u.object, u.field, "Whether a controller for %s runs on the target is unknown: KubeTraverse does not recognise its image.", u.subject)
		_, a := ctx.Target.Controller("")
		r.Evidence = a.Evidence
		r.Missing = append(r.Missing, "controller for "+u.subject+": not recognised")
		r.Remediation = "Confirm that the controller runs on the target and declare it."
		return r, false
	}
	c, a := ctx.Target.Controller(u.known.Name)
	switch {
	case c != nil && a.State == facts.Present && c.Ready > 0:
		return rules.Pass(u.object, u.field, "The controller %s for %s had %d ready replicas when the snapshot was taken.", u.known.Name, u.subject, c.Ready).With(a).
			Limit("A ready replica does not prove that the controller can do its work."), true
	case supplied[u.known.Name] != "":
		r := rules.Planned(u.object, u.field, "The controller %s for %s is installed by %s in the supplied manifests, and has not been observed on the target.", u.known.Name, u.subject, supplied[u.known.Name])
		r.Remediation = "Install the controller first and wait until it is ready."
		return r, true
	case c != nil && a.State == facts.Present:
		r := rules.Fail(rules.Warning, u.object, u.field, "The controller %s for %s had no ready replica when the snapshot was taken (%d desired).", u.known.Name, u.subject, c.Desired).With(a)
		r.Remediation = "Repair the controller on the target and collect a new snapshot."
		return r, true
	case a.State == facts.Absent:
		r := rules.Unknown(rules.Warning, u.object, u.field, "The controller %s for %s was not found on the target. A managed platform can run it outside the cluster.", u.known.Name, u.subject).With(a)
		r.Missing = append(r.Missing, "controller "+u.known.Name+": not observed")
		r.Remediation = "Install the controller, or declare it when the platform provides it."
		return r, true
	}
	r := rules.Unknown(rules.Warning, u.object, u.field, "Whether the controller %s for %s runs on the target is unknown: %s.", u.known.Name, u.subject, a.Reason).With(a)
	r.Remediation = "Collect the snapshot with --include-controllers, or declare the controller."
	return r, false
}

func policies(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.OfKind("networking.k8s.io", "NetworkPolicy") {
		a := ctx.Target.NetworkPolicy()
		var r rules.Result
		switch a.State {
		case facts.Present:
			r = rules.Pass(o, "/spec", "The target has a network plugin that enforces NetworkPolicies.")
		case facts.Absent:
			r = rules.Fail(rules.Warning, o, "/spec", "The target is declared not to enforce NetworkPolicies. The object is accepted and has no effect.")
			r.Remediation = "Use a network plugin that enforces NetworkPolicies, or accept that traffic is not restricted."
		default:
			r = rules.Unknown(rules.Warning, o, "/spec", "Whether the target enforces NetworkPolicies is unknown: %s. Without enforcement, the policy is accepted and has no effect.", a.Reason)
			r.Remediation = "Confirm the network plugin with the target operator and declare networkPolicy."
		}
		r.Requirement = "NetworkPolicy enforcement"
		r.Paths = ctx.Graph.Paths(o, r.Requirement)
		out = append(out, r.With(a))
	}
	return out
}
