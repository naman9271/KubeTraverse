package api

import (
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const field = "/apiVersion"

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-API-001", Version: "1", Category: "api", Priority: "P0",
			Title: "Exact workload API is served by the target",
			Doc: rules.Doc{
				Problem:     "A manifest can only be created when the target API server serves its exact group, version and kind.",
				AppliesTo:   "Every object whose API group is built into Kubernetes.",
				Fields:      []string{"/apiVersion", "/kind"},
				Evidence:    "API discovery for the exact group and version.",
				Semantics:   "Passes when the exact version and kind are served. Fails with a blocker when discovery of the group version succeeded and the kind is absent, or when the complete group list does not contain it. Unknown when discovery of that group version failed or was not collected.",
				Limitations: []string{"A served API does not prove that the controller behind it is healthy or that the credential used later may write to it."},
				Remediation: "Render the manifest for an API version that the target serves, then collect the evidence again.",
				References:  []string{"https://kubernetes.io/docs/concepts/overview/kubernetes-api/"},
			},
			Evaluate: served,
		},
		{
			ID: "KT-API-002", Version: "2", Category: "api", Priority: "P0",
			Title: "Required custom kind is available on the target",
			Doc: rules.Doc{
				Problem:     "Custom resources need their CustomResourceDefinition, and usually a controller, before they mean anything.",
				AppliesTo:   "Every object whose API group is not built into Kubernetes.",
				Fields:      []string{"/apiVersion", "/kind"},
				Evidence:    "API discovery plus CustomResourceDefinition objects in the supplied manifests.",
				Semantics:   "Passes when the target serves the kind. Fails with a blocker when complete discovery lacks the kind and the bundle does not supply it, and when a supplied definition stops serving a version that the target serves now. Unknown with information severity when the bundle supplies the definition, because it is planned rather than observed. Unknown with warning severity when discovery is incomplete.",
				Limitations: []string{"Controller, operator and conversion webhook health are never inferred from a served kind."},
				Remediation: "Install a compatible version of the operator or definition on the target before deploying the custom resource.",
				References:  []string{"https://kubernetes.io/docs/concepts/extend-kubernetes/api-extension/custom-resources/"},
			},
			Evaluate: custom,
		},
		{
			ID: "KT-API-003", Version: "1", Category: "api", Priority: "P1",
			Title: "API version lifecycle on the target release",
			Doc: rules.Doc{
				Problem:     "Deprecated API versions work until an upgrade removes them.",
				AppliesTo:   "Objects whose API version appears in the pinned Kubernetes lifecycle table.",
				Fields:      []string{"/apiVersion"},
				Evidence:    "Target server version, API discovery, and lifecycle markers generated from a pinned k8s.io/api release.",
				Semantics:   "Passes when the version is served and not deprecated at the target release. Fails with a warning when the version is deprecated at the target release and still served. Fails with a blocker, sharing the KT-API-001 root cause, when it is confirmed absent. Unknown when the server version or discovery is not available.",
				Limitations: []string{"The lifecycle table reflects upstream Kubernetes. A distribution may keep or drop API versions on a different schedule."},
				Remediation: "Move to the replacement API version and review field changes in the migration guide.",
				References:  []string{"https://kubernetes.io/docs/reference/using-api/deprecation-guide/"},
			},
			Evaluate: lifecycle,
		},
	}
}

func requirement(o *input.Object) string {
	return "API " + o.Key.GVK()
}

func servedHint(ctx *rules.Context, o *input.Object) string {
	versions := ctx.Target.ServedVersions(o.Key.Group, o.Key.Kind)
	if len(versions) == 0 {
		return ""
	}
	return " The target serves " + o.Key.Kind + " as " + strings.Join(versions, ", ") + "."
}

func served(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		if !evidence.BuiltinGroup(o.Key.Group) {
			continue
		}
		a := ctx.Target.API(o.Key.Group, o.Key.Version, o.Key.Kind)
		var r rules.Result
		switch a.State {
		case facts.Present:
			r = rules.Pass(o, field, "%s is served by the target.", o.Key.GVK())
		case facts.Absent:
			r = rules.Fail(rules.Blocker, o, field, "%s is not served by the target.%s", o.Key.GVK(), servedHint(ctx, o))
			r.Remediation = "Render this object for a served API version, then assess again."
		default:
			r = rules.Unknown(rules.Warning, o, field, "Whether the target serves %s is unknown: %s.", o.Key.GVK(), a.Reason)
			r.Remediation = "Collect a snapshot in which discovery of this group version succeeds."
		}
		r.Requirement = requirement(o)
		out = append(out, r.With(a))
	}
	return out
}

func definition(g *graph.Graph, group, version, kind string) (supplied, versionServed bool) {
	for _, o := range g.Objects {
		if o.Key.Group != "apiextensions.k8s.io" || o.Key.Kind != "CustomResourceDefinition" {
			continue
		}
		if input.String(o.Body, "spec", "group") != group || input.String(o.Body, "spec", "names", "kind") != kind {
			continue
		}
		supplied = true
		versions := input.List(o.Body, "spec", "versions")
		if len(versions) == 0 && input.String(o.Body, "spec", "version") == version {
			versionServed = true
		}
		for _, v := range versions {
			on, _ := input.Bool(v, "served")
			if input.String(v, "name") == version && on {
				versionServed = true
			}
		}
	}
	return supplied, versionServed
}

func custom(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		if evidence.BuiltinGroup(o.Key.Group) {
			continue
		}
		a := ctx.Target.API(o.Key.Group, o.Key.Version, o.Key.Kind)
		supplied, versionServed := definition(ctx.Graph, o.Key.Group, o.Key.Version, o.Key.Kind)
		var r rules.Result
		switch {
		case a.State == facts.Present && supplied && !versionServed:
			r = rules.Fail(rules.Blocker, o, field, "The target serves %s, but the supplied CustomResourceDefinition replaces the installed one and does not serve this version.", o.Key.GVK())
			r.Remediation = "Use a version that the supplied definition serves."
		case a.State == facts.Present:
			r = rules.Pass(o, field, "Custom kind %s is served by the target.", o.Key.GVK()).
				Limit("The health of the controller that reconciles this kind was not verified.")
		case versionServed:
			r = rules.Planned(o, field, "%s is a planned prerequisite: the supplied manifests define it, and it has not been observed on the target.", o.Key.GVK()).
				Limit("Runtime availability of the definition and its controller is unknown until it is installed and collected again.")
			r.Remediation = "Apply the CustomResourceDefinition before the custom resource and confirm that its controller is running."
		case a.State == facts.Absent && supplied:
			r = rules.Fail(rules.Blocker, o, field, "The supplied CustomResourceDefinition does not serve version %s of %s, and neither does the target.", o.Key.Version, o.Key.Kind)
			r.Remediation = "Use a version that the supplied definition serves."
		case a.State == facts.Absent:
			r = rules.Fail(rules.Blocker, o, field, "Custom kind %s is not served by the target and the supplied manifests do not define it.%s", o.Key.GVK(), servedHint(ctx, o))
			r.Remediation = "Install the operator or CustomResourceDefinition that provides this kind, then collect the evidence again."
		default:
			r = rules.Unknown(rules.Warning, o, field, "Whether the target serves custom kind %s is unknown: %s.", o.Key.GVK(), a.Reason)
			r.Remediation = "Collect a snapshot in which discovery of this group version succeeds."
		}
		r.Requirement = requirement(o)
		out = append(out, r.With(a))
	}
	return out
}

func lifecycle(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		entry, ok := lifecycles[o.Key.Group+"/"+o.Key.Version+"/"+o.Key.Kind]
		if !ok {
			continue
		}
		major, minor, version := ctx.Target.ServerVersion()
		a := ctx.Target.API(o.Key.Group, o.Key.Version, o.Key.Kind)
		replacement := ""
		if entry.Replacement != "" {
			replacement = " The replacement is " + entry.Replacement + "."
		}
		schedule := "deprecated since Kubernetes " + entry.Deprecated
		if entry.Removed != "" {
			schedule += " and removed in " + entry.Removed
		}
		var r rules.Result
		switch {
		case a.State == facts.Absent:
			r = rules.Fail(rules.Blocker, o, field, "%s is %s, and the target does not serve it.%s", o.Key.GVK(), schedule, replacement)
		case version.State != facts.Present:
			r = rules.Unknown(rules.Warning, o, field, "%s is %s, but the target release is unknown.%s", o.Key.GVK(), schedule, replacement).With(version)
		case a.State != facts.Present:
			r = rules.Unknown(rules.Warning, o, field, "%s is %s, but whether the target still serves it is unknown.%s", o.Key.GVK(), schedule, replacement)
		case reached(entry.Deprecated, major, minor):
			r = rules.Fail(rules.Warning, o, field, "%s is %s. The target still serves it.%s", o.Key.GVK(), schedule, replacement)
		default:
			r = rules.Pass(o, field, "%s is not yet deprecated on the target release.", o.Key.GVK())
		}
		if r.Outcome != contract.OutcomePass {
			r.Remediation = "Plan the move to the replacement API version before the target is upgraded."
		}
		r.Requirement = requirement(o)
		r = r.With(a).Limit("Lifecycle data describes upstream Kubernetes releases; distributions can differ.")
		if version.State == facts.Present {
			r.Evidence = append(r.Evidence, version.Evidence...)
		}
		out = append(out, r)
	}
	return out
}
