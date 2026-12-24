package admission

import (
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type match int

const (
	matchNo match = iota
	matchMaybe
	matchYes
)

type request struct {
	group         string
	version       string
	served        []string
	resource      string
	generated     bool
	scope         contract.Scope
	namespace     string
	labels        map[string]any
	namespaceTags map[string]any
	namespaceSeen bool
}

func listed(list []string, wanted string) bool {
	for _, item := range list {
		if item == "*" || item == wanted {
			return true
		}
	}
	return false
}

func (q request) rule(r contract.AdmissionRule) match {
	if !listed(r.Operations, "CREATE") || !listed(r.Groups, q.group) {
		return matchNo
	}
	if r.Scope == "Cluster" && q.scope == contract.ScopeNamespaced || r.Scope == "Namespaced" && q.scope == contract.ScopeCluster {
		return matchNo
	}
	return min(q.versionMatch(r.Versions), q.resourceMatch(r.Resources))
}

func (q request) versionMatch(versions []string) match {
	if q.version == "" || len(versions) == 0 || listed(versions, q.version) {
		return matchYes
	}
	for _, v := range versions {
		if len(q.served) == 0 || listed(q.served, v) {
			return matchMaybe
		}
	}
	return matchNo
}

func (q request) resourceMatch(resources []string) match {
	out := matchNo
	for _, item := range resources {
		name, sub, _ := strings.Cut(item, "/")
		switch {
		case sub != "" && sub != "*":
		case name == "*" || name == q.resource:
			return matchYes
		case q.resource == "":
			out = matchMaybe
		}
	}
	return out
}

func generatedLabel(key string) bool {
	switch key {
	case "pod-template-hash", "controller-revision-hash", "pod-template-generation", "controller-uid", "job-name", "batch.kubernetes.io/controller-uid", "batch.kubernetes.io/job-name", "batch.kubernetes.io/job-completion-index", "statefulset.kubernetes.io/pod-name", "apps.kubernetes.io/pod-index":
		return true
	}
	return false
}

func selects(terms []contract.LabelMatch, labels map[string]any, complete func(key string) bool) match {
	out := matchYes
	for _, t := range terms {
		value, present := labels[t.Key].(string)
		if !present && !complete(t.Key) {
			out = min(out, matchMaybe)
			continue
		}
		ok := false
		switch t.Operator {
		case "In":
			ok = present && listed(append([]string{}, t.Values...), value)
		case "NotIn":
			ok = !present || !listed(t.Values, value)
		case "Exists":
			ok = present
		case "DoesNotExist":
			ok = !present
		}
		if !ok {
			return matchNo
		}
	}
	return out
}

func (q request) match(c contract.AdmissionControl) match {
	out := matchNo
	for _, r := range c.Rules {
		out = max(out, q.rule(r))
	}
	if out == matchNo {
		return out
	}
	if q.scope != contract.ScopeCluster || q.resource == "namespaces" {
		out = min(out, selects(c.NamespaceSelector, q.namespaceTags, func(key string) bool {
			return q.namespaceSeen || key == "kubernetes.io/metadata.name" && q.namespace != ""
		}))
	}
	out = min(out, selects(c.ObjectSelector, q.labels, func(key string) bool { return !q.generated || !generatedLabel(key) }))
	if c.Conditional {
		out = min(out, matchMaybe)
	}
	return out
}

func rejects(c contract.AdmissionControl) bool {
	return c.Type != contract.AdmissionPolicy || listed(c.Actions, "Deny")
}

func namespaceTags(ctx *rules.Context, namespace string) (map[string]any, bool) {
	tags, seen := map[string]any{}, false
	if ns := ctx.Graph.Find(contract.ResourceKey{Kind: "Namespace", Name: namespace}); ns != nil {
		for k, v := range input.Map(ns.Body, "metadata", "labels") {
			tags[k] = v
		}
		_, a := ctx.Target.Namespace(namespace)
		seen = a.State == facts.Absent
	}
	if namespace != "" {
		tags["kubernetes.io/metadata.name"] = namespace
	}
	return tags, seen
}

type subject struct {
	object  *input.Object
	field   string
	request request
	pods    bool
}

func subjects(ctx *rules.Context) []subject {
	type tagged struct {
		tags map[string]any
		seen bool
	}
	cache := map[string]tagged{}
	var out []subject
	for _, o := range ctx.Graph.Objects {
		if o.Key.Group == "admissionregistration.k8s.io" {
			continue
		}
		ns, ok := cache[o.Key.Namespace]
		if !ok {
			ns.tags, ns.seen = namespaceTags(ctx, o.Key.Namespace)
			cache[o.Key.Namespace] = ns
		}
		q := request{group: o.Key.Group, version: o.Key.Version, served: ctx.Target.ServedVersions(o.Key.Group, o.Key.Kind), resource: ctx.Target.ResourceName(o.Key.Group, o.Key.Kind), scope: o.Scope, namespace: o.Key.Namespace, labels: input.Map(o.Body, "metadata", "labels"), namespaceTags: ns.tags, namespaceSeen: ns.seen}
		if o.Key.Group == "" && o.Key.Kind == "Namespace" {
			q.namespaceTags, _ = namespaceTags(ctx, o.Key.Name)
			q.namespaceSeen = true
		}
		out = append(out, subject{object: o, field: "/", request: q})
		if w := ctx.Graph.WorkloadOf(o); w != nil && o.Key.Kind != "Pod" {
			q.group, q.version, q.served, q.resource, q.scope, q.labels, q.generated = "", "v1", []string{"v1"}, "pods", contract.ScopeNamespaced, w.Labels(), true
			out = append(out, subject{object: o, field: strings.TrimSuffix(w.Field, "/spec"), request: q, pods: true})
		}
	}
	return out
}

func controlName(c contract.AdmissionControl) string {
	if c.Type == contract.AdmissionPolicy {
		return "ValidatingAdmissionPolicy/" + c.Name
	}
	kind := "ValidatingWebhookConfiguration/"
	if c.Type == contract.AdmissionMutating {
		kind = "MutatingWebhookConfiguration/"
	}
	return kind + c.Configuration
}

func webhooks(ctx *rules.Context) []rules.Result {
	controls, a := ctx.Target.Admission()
	if ctx.Target.CoverageOf(contract.SectionAdmissionPolicies) == contract.CoverageNotCollected {
		if len(ctx.Graph.Objects) == 0 {
			return nil
		}
		r := rules.Unknown(rules.Information, nil, "/coverage/"+string(contract.SectionAdmissionPolicies), "Admission webhooks and policies of the target were not collected, so it is unknown whether one of them would reject these objects.").With(a)
		r.Resource = contract.ResourceKey{Group: "kubetraverse", Version: contract.SchemaVersion, Kind: contract.KindProfile, Name: ctx.Target.ID()}
		r.Remediation = "Collect a new snapshot with the current ClusterRole."
		r.Requirement = "admission configuration of the target"
		return []rules.Result{r}
	}
	validated := results(ctx)
	var out []rules.Result
	for _, s := range subjects(ctx) {
		r := webhookResult(ctx, s, controls, a, validated)
		r.Paths = ctx.Graph.Paths(s.object, r.Requirement)
		out = append(out, r)
	}
	return out
}

func webhookResult(ctx *rules.Context, s subject, controls []contract.AdmissionControl, a facts.Answer, validated map[string]contract.ValidationResult) rules.Result {
	what := "This object"
	if s.pods {
		what = "Pods created from this template"
	}
	var dead, possible []string
	seen := map[string]bool{}
	for _, c := range controls {
		m := s.request.match(c)
		if m == matchNo || !rejects(c) || a.State != facts.Present {
			continue
		}
		name := controlName(c)
		if m == matchYes && c.Backend == contract.BackendUnavailable && c.FailurePolicy == "Fail" && !suppliedService(ctx, c.Service) {
			dead = append(dead, name)
			continue
		}
		if !seen[name] {
			seen[name] = true
			possible = append(possible, name)
		}
	}
	sort.Strings(dead)
	sort.Strings(possible)
	v, tried := validated[s.object.Identity()]
	accepted := tried && !s.pods && v.Outcome == contract.DryRunAccepted && current(s.object, v)
	var r rules.Result
	switch {
	case accepted:
		r = rules.Pass(s.object, s.field, "Admission on the target accepted this object in a dry run.")
		r.Evidence = append(r.Evidence, DryRunEvidenceID)
		r.Requirement = "admission of " + s.object.Key.String()
		a.Missing = nil
	case len(dead) > 0:
		r = rules.Fail(rules.Blocker, s.object, s.field, "%s would be rejected: %s has failurePolicy Fail, and its backend Service had no ready endpoint when the snapshot was taken.", what, strings.Join(dead, ", "))
		r.Conditions = dead
		r.Remediation = "Repair or remove the webhook on the target, then collect a new snapshot."
		r.Requirement = "running backend of " + dead[0]
		a.Missing = nil
	case len(possible) > 0:
		shown := possible
		if len(shown) > 5 {
			shown = append(append([]string{}, shown[:5]...), "and others")
		}
		r = rules.Unknown(rules.Warning, s.object, s.field, "%s can be rejected by admission on the target: %s. The decision cannot be computed offline.", what, strings.Join(shown, ", "))
		r.Conditions = possible
		r.Missing = append(r.Missing, "admission decision: not evaluated")
		r.Remediation = "Run kubetraverse validate against a disposable namespace, or review the listed configuration with its owner."
		r.Requirement = "admission by " + strings.Join(shown, ", ")
	case a.State == facts.Unknown:
		r = rules.Unknown(rules.Warning, s.object, s.field, "Whether an admission webhook or policy applies to %s is unknown: %s.", strings.ToLower(what[:1])+what[1:], a.Reason)
		r.Remediation = "Collect the admission configuration with a role that may list it."
		r.Requirement = "admission configuration of the target"
	default:
		r = rules.Pass(s.object, s.field, "No collected admission webhook or policy that can reject applies to %s.", strings.ToLower(what[:1])+what[1:])
		r.Requirement = "admission configuration of the target"
	}
	return r.With(a).Limit("Compiled-in admission plugins and webhooks installed by the supplied manifests were not considered.")
}

func suppliedService(ctx *rules.Context, service string) bool {
	namespace, name, ok := strings.Cut(service, "/")
	return ok && ctx.Graph.Find(contract.ResourceKey{Kind: "Service", Namespace: namespace, Name: name}) != nil
}
