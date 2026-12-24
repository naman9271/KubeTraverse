package admission

import (
	"strings"

	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const podSecurityPrefix = "pod-security.kubernetes.io/"

func modeLevel(ctx *rules.Context, namespace, mode string) namespaceLevel {
	policy, a := ctx.Target.Namespace(namespace)
	if ns := ctx.Graph.Find(contract.ResourceKey{Kind: "Namespace", Name: namespace}); ns != nil {
		if level := input.String(ns.Body, "metadata", "labels", podSecurityPrefix+mode); level != "" {
			version := input.String(ns.Body, "metadata", "labels", podSecurityPrefix+mode+"-version")
			return namespaceLevel{level: level, version: version, source: "the supplied Namespace manifest", visible: true, unpinned: version == "" && a.State == facts.Unknown}
		}
	}
	out := namespaceLevel{answer: a, source: "the target namespace"}
	if policy != nil && a.State == facts.Present {
		out.level, out.version = policy.PodSecurity[mode], policy.PodSecurity[mode+"-version"]
		out.visible = out.level != ""
	}
	return out
}

func advisoryLevels(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		if r, ok := advisoryResult(ctx, w); ok {
			out = append(out, r)
		}
	}
	return out
}

func advisoryResult(ctx *rules.Context, w *graph.Workload) (rules.Result, bool) {
	ns := w.Object.Key.Namespace
	var broken, uncertain rules.Result
	var fits []string
	for _, mode := range []string{"warn", "audit"} {
		policy := modeLevel(ctx, ns, mode)
		if !policy.visible {
			continue
		}
		label := podSecurityPrefix + mode + "=" + policy.level
		if !validLevel(policy.level) {
			uncertain = rules.Unknown(rules.Information, w.Object, w.MetaField, "%s has an unrecognised %s level.", rules.SentenceCase(policy.source), mode).With(policy.answer)
			uncertain.Missing = append(uncertain.Missing, "podSecurity: unrecognised level")
			uncertain.Remediation = "Correct the " + mode + " label."
			continue
		}
		oldest, newest := policyMinors(ctx, policy)
		found, mixed := violations(w, Level(policy.level), oldest, newest)
		switch {
		case mixed:
			uncertain = rules.Unknown(rules.Information, w.Object, w.MetaField, "The pod template fits some versions of the %s level %q only, and the version is unknown.", mode, policy.level).With(policy.answer)
			uncertain.Missing = append(uncertain.Missing, "podSecurity: policy version")
			uncertain.Remediation = "Collect the server version, or set the " + mode + "-version label."
		case len(found) == 0:
			fits = append(fits, label)
		case broken.Object == nil:
			severity, effect := rules.Warning, "The API server returns a warning and accepts the Pod."
			if mode == "audit" {
				severity, effect = rules.Information, "The violation is recorded in the audit log only."
			}
			broken = rules.Fail(severity, w.Object, w.MetaField, "Pods from this template violate %s set by %s: %s. %s", label, policy.source, strings.Join(found, ", "), effect).With(policy.answer)
			broken.Conditions = found
			broken.Remediation = "Change the listed settings before the namespace enforces this level."
		}
	}
	r := broken
	switch {
	case broken.Object != nil:
	case uncertain.Object != nil:
		r = uncertain
	case len(fits) > 0:
		_, a := ctx.Target.Namespace(ns)
		a.Missing = nil
		r = rules.Pass(w.Object, w.MetaField, "The pod template fits %s.", strings.Join(fits, " and ")).With(a)
	default:
		return rules.Result{}, false
	}
	r.Requirement = "Pod Security warn and audit levels of Namespace/" + ns
	r.Paths = ctx.Graph.Paths(w.Object, r.Requirement)
	return r, true
}
