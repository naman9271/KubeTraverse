package admission

import (
	"regexp"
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
	enforceLabel        = "pod-security.kubernetes.io/enforce"
	enforceVersionLabel = "pod-security.kubernetes.io/enforce-version"

	LatestMinor = 38
	firstMinor  = 22

	podLevelAlpha   = 32
	podLevelDefault = 34

	standardsRef = "https://kubernetes.io/docs/concepts/security/pod-security-standards/"
	dryRunRef    = "https://kubernetes.io/docs/reference/using-api/api-concepts/#dry-run"
	quotaRef     = "https://kubernetes.io/docs/concepts/policy/resource-quotas/"
)

var pinnedVersion = regexp.MustCompile(`^v1\.(\d{1,3})$`)

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-ADM-001", Version: "2", Category: "admission", Priority: "P0",
			Title: "Pod template fits the namespace Pod Security level",
			Doc: rules.Doc{
				Problem:     "A Deployment is accepted while its Pods are rejected when the namespace enforces a stricter Pod Security level.",
				AppliesTo:   "Pod, Deployment, StatefulSet, DaemonSet, ReplicaSet, ReplicationController, Job and CronJob templates.",
				Fields:      []string{"pod template spec"},
				Evidence:    "The enforce and enforce-version labels of the namespace, from the bundle or the target profile, declarations about exemptions and the cluster-wide default, and the Pod Security Standards.",
				Semantics:   "Fails with a blocker when the template violates the enforced level and a declaration states that no other exemption exists. Unknown with blocker severity, a potential blocker, when the template violates the enforced level and exemptions are unknown, because the API does not show them. Passes when the template fits, when it satisfies every version of the restricted level, or when a declared exemption covers its namespace or RuntimeClass. A declared cluster-wide default applies to a namespace without a level, and to one that does not exist yet. Unknown when no enforced level is visible, or when the policy version is unknown and changes the result.",
				Limitations: []string{"Exemptions and the cluster-wide default live in a file on the control plane, so they are known only from declarations.", "Exempt users matter for the user that creates the Pod, which is a controller for every workload except a bare Pod.", "Other admission controllers and OpenShift SCCs are not evaluated."},
				Remediation: "Adjust the security context, or agree on a namespace level with the target operator.",
				References:  []string{standardsRef, "https://kubernetes.io/docs/concepts/security/pod-security-admission/"},
			},
			Evaluate: podSecurity,
		},
		{
			ID: "KT-ADM-005", Version: "1", Category: "admission", Priority: "P1",
			Title: "Pod template fits the warn and audit levels",
			Doc: rules.Doc{
				Problem:     "A namespace that warns or audits today is often about to enforce the same level.",
				AppliesTo:   "Pod templates in namespaces with a warn or audit label.",
				Fields:      []string{"pod template metadata"},
				Evidence:    "The warn and audit labels of the namespace and the Pod Security Standards.",
				Semantics:   "Fails with a warning when the template violates the warn level, and with information severity when it violates only the audit level. Neither rejects a Pod. Passes when it fits both. Unknown when a policy version that is not known changes the result, or when a level is not recognised.",
				Limitations: []string{"Exemptions are not visible."},
				Remediation: "Adjust the security context before the level is enforced.",
				References:  []string{standardsRef},
			},
			Evaluate: advisoryLevels,
		},
		{
			ID: "KT-ADM-006", Version: "1", Category: "admission", Priority: "P1",
			Title: "Admission webhooks and policies that apply to the object",
			Doc: rules.Doc{
				Problem:     "Validating and mutating webhooks and admission policies on the target can reject an object that is valid everywhere else, and a webhook without a running backend rejects everything that it matches.",
				AppliesTo:   "Every object, and the Pods that workloads create.",
				Fields:      []string{"/", "pod template"},
				Evidence:    "Rules, selectors and failure policies of webhook configurations and bound ValidatingAdmissionPolicies, the state of webhook backends when controllers were collected, and dry-run results.",
				Semantics:   "Fails with a blocker when a webhook with failurePolicy Fail certainly matches and its Service had no ready endpoint. Unknown with a warning when a webhook or policy matches or may match, because its decision cannot be computed offline. It may match when it names another served version of the kind, or a label that only the controller of the Pods adds. Passes when no collected configuration matches, or when a dry run of the same content was accepted. Unknown once, with information severity, when the configurations were not collected.",
				Limitations: []string{"Expressions and webhook code are not evaluated.", "Webhooks that are part of the supplied manifests, MutatingAdmissionPolicies and compiled-in admission plugins are not considered.", "A dry run covers the object, not the Pods that its controller creates later."},
				Remediation: "Run kubetraverse validate against a disposable namespace, or check the policy with its owner.",
				References:  []string{"https://kubernetes.io/docs/reference/access-authn-authz/extensible-admission-controllers/", "https://kubernetes.io/docs/reference/access-authn-authz/validating-admission-policy/"},
			},
			Evaluate: webhooks,
		},
		{
			ID: "KT-ADM-002", Version: "1", Category: "admission", Priority: "P1", NeedsDryRun: true,
			Title: "API server accepted the object in a dry run",
			Doc: rules.Doc{
				Problem:     "Only the target API server can evaluate its own admission configuration.",
				AppliesTo:   "Objects that have a result in the supplied validation report.",
				Fields:      []string{"whole object"},
				Evidence:    "A validation report created by kubetraverse validate for the same profile ID and the same object content.",
				Semantics:   "Fails with a blocker when the request was denied. Passes when it was accepted. Unknown when the result is a conflict, an authorization problem, an error or belongs to different object content.",
				Limitations: []string{"The result covers one request with one credential at one time. It does not cover scheduling, image pulls, traffic or storage."},
				Remediation: "Fix the reported field or policy and repeat the dry run.",
				References:  []string{dryRunRef},
			},
			Evaluate: dryRun,
		},
		{
			ID: "KT-ADM-003", Version: "1", Category: "admission", Priority: "P1", NeedsDryRun: true,
			Title: "Object is changed by the API server during admission",
			Doc: rules.Doc{
				Problem:     "Defaulting and mutating admission can change a workload in ways the author did not expect.",
				AppliesTo:   "Objects accepted in a dry run.",
				Fields:      []string{"changed field paths"},
				Evidence:    "Redacted field paths from the validation report.",
				Semantics:   "Passes when only known API defaults were added. Unknown with information severity when other fields changed, because a change is not automatically an error, or when the response could not be read.",
				Limitations: []string{"Values are not recorded. Defaulting and mutation cannot always be told apart."},
				Remediation: "Review the listed fields together with the owner of the admission configuration.",
				References:  []string{dryRunRef},
			},
			Evaluate: mutations,
		},
		{
			ID: "KT-ADM-004", Version: "1", Category: "admission", Priority: "P1",
			Title: "Containers state the resources that a quota requires",
			Doc: rules.Doc{
				Problem:     "A ResourceQuota on CPU or memory rejects every Pod that does not state the matching request or limit.",
				AppliesTo:   "Pod templates in namespaces whose quotas were collected or supplied.",
				Fields:      []string{"containers/*/resources"},
				Evidence:    "ResourceQuota hard limits of the namespace, from the target profile and the supplied manifests.",
				Semantics:   "Fails with a warning when a required request or limit is missing. Passes when everything required is stated or when no quota applies. Unknown when quotas could not be read, when only a quota with scopes would require the missing statement, or when the statement is made at Pod level and the target release may ignore it.",
				Limitations: []string{"A LimitRange can add defaults that satisfy the quota; LimitRanges are not collected.", "Remaining quota is not evaluated.", "A supplied quota that replaces one on the target is evaluated in addition to it."},
				Remediation: "State requests and limits for every container.",
				References:  []string{quotaRef},
			},
			Evaluate: quotas,
		},
	}
}

type namespaceLevel struct {
	level    string
	version  string
	source   string
	answer   facts.Answer
	visible  bool
	unpinned bool
}

func levelFor(ctx *rules.Context, namespace string) namespaceLevel {
	policy, a := ctx.Target.Namespace(namespace)
	if ns := ctx.Graph.Find(contract.ResourceKey{Kind: "Namespace", Name: namespace}); ns != nil {
		if level := input.String(ns.Body, "metadata", "labels", enforceLabel); level != "" {
			out := namespaceLevel{level: level, version: input.String(ns.Body, "metadata", "labels", enforceVersionLabel), source: "the supplied Namespace manifest", visible: true}
			switch {
			case out.version != "":
			case policy != nil && a.State == facts.Present:
				out.version = policy.PodSecurity["enforce-version"]
			case a.State == facts.Unknown:
				out.unpinned = true
			}
			return out
		}
	}
	out := namespaceLevel{answer: a, source: "the target namespace"}
	if policy == nil || !a.Known() {
		return out
	}
	if a.State == facts.Present {
		out.level, out.version = policy.PodSecurity["enforce"], policy.PodSecurity["enforce-version"]
	}
	out.visible = out.level != ""
	if declared, d := ctx.Target.DefaultPodSecurity(); !out.visible && d.State == facts.Present {
		return namespaceLevel{level: declared, source: "the declared cluster-wide default", answer: d, visible: true}
	}
	return out
}

func exemption(ctx *rules.Context, w *graph.Workload) (facts.Answer, string) {
	subjects := []string{"namespace/" + w.Object.Key.Namespace}
	if class := input.String(w.Spec, "runtimeClassName"); class != "" {
		subjects = append(subjects, "runtimeClass/"+class)
	}
	for _, s := range subjects {
		if a := ctx.Target.PodSecurityExemption(s); a.State == facts.Present {
			return a, s
		}
	}
	return facts.Answer{State: facts.Absent}, ""
}

func policyMinors(ctx *rules.Context, policy namespaceLevel) (oldest, newest int) {
	pinned := -1
	if m := pinnedVersion.FindStringSubmatch(policy.version); m != nil {
		pinned, _ = strconv.Atoi(m[1])
	}
	_, server, a := ctx.Target.ServerVersion()
	known := a.State == facts.Present
	newest = LatestMinor
	if known {
		newest = server
	}
	if pinned >= 0 {
		newest = min(newest, pinned)
	}
	if known && policy.visible && !policy.unpinned {
		return newest, newest
	}
	return min(firstMinor, newest), newest
}

func violations(w *graph.Workload, level Level, oldest, newest int) (latest []string, mixed bool) {
	latest = Violations(w, level, newest)
	for minor := oldest; minor < newest; minor++ {
		if (len(Violations(w, level, minor)) == 0) != (len(latest) == 0) {
			return latest, true
		}
	}
	return latest, false
}

func podSecurity(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		ns := w.Object.Key.Namespace
		policy := levelFor(ctx, ns)
		requirement := "Pod Security level of Namespace/" + ns
		if ns == "" {
			requirement = "Pod Security level of the deployment namespace"
		}
		var r rules.Result
		switch {
		case policy.visible && !validLevel(policy.level):
			r = rules.Unknown(rules.Warning, w.Object, w.Field, "%s enforces an unrecognised Pod Security level.", rules.SentenceCase(policy.source))
			r.Missing = append(r.Missing, "podSecurity: unrecognised level")
			r.Remediation = "Correct the enforce label; the API server treats an invalid level as restricted."
		case policy.visible:
			r = visibleLevel(ctx, w, policy)
		default:
			r = hiddenLevel(ctx, w, &policy)
		}
		r.Requirement = requirement
		r.Paths = ctx.Graph.Paths(w.Object, requirement)
		out = append(out, r.With(policy.answer).Limit("Computed from the Pod Security Standards; other admission controllers are not part of this check."))
	}
	return out
}

func visibleLevel(ctx *rules.Context, w *graph.Workload, policy namespaceLevel) rules.Result {
	oldest, newest := policyMinors(ctx, policy)
	found, mixed := violations(w, Level(policy.level), oldest, newest)
	switch {
	case mixed:
		r := rules.Unknown(rules.Warning, w.Object, w.Field, "%s enforces the %q level, and the version of the policy is unknown. The pod template fits some versions of that level only.", rules.SentenceCase(policy.source), policy.level)
		r.Missing = append(r.Missing, "podSecurity: policy version")
		r.Remediation = "Set the enforce-version label, or collect the server version and the namespace labels."
		return r
	case len(found) == 0:
		return rules.Pass(w.Object, w.Field, "The pod template fits the %q level enforced by %s.", policy.level, policy.source)
	}
	if a, subject := exemption(ctx, w); a.State == facts.Present {
		return rules.Pass(w.Object, w.Field, "The pod template violates the %q level enforced by %s, and the declared exemption %s covers it.", policy.level, policy.source, subject).With(a)
	}
	violated := strings.Join(found, ", ")
	complete := ctx.Target.PodSecurityExemption("none")
	users := ctx.Target.ExemptUsers()
	bare := w.Object.Key.Kind == "Pod" && users.State == facts.Present
	var r rules.Result
	if complete.State == facts.Present && !bare {
		r = rules.Fail(rules.Blocker, w.Object, w.Field, "Pods from this template would be rejected: they violate the %q level enforced by %s, and no exemption covers them: %s.", policy.level, policy.source, violated).With(complete)
	} else {
		reason := "exemptions are not visible through the API"
		if bare {
			reason = "an exemption for some users is declared, and the user that creates the Pod is not known"
		}
		r = rules.Unknown(rules.Blocker, w.Object, w.Field, "Potential blocker: Pods from this template violate the %q level enforced by %s, and are rejected unless an exemption covers them; %s. Violations: %s.", policy.level, policy.source, reason, violated).With(users)
		r.Confidence = contract.ConfidenceMedium
		r.Missing = append(r.Missing, "podSecurityExemption: not declared")
	}
	r.Conditions = found
	r.Remediation = "Change the listed settings, agree on a different namespace level with the target operator, or declare which exemptions exist."
	return r
}

func hiddenLevel(ctx *rules.Context, w *graph.Workload, policy *namespaceLevel) rules.Result {
	oldest, newest := policyMinors(ctx, *policy)
	baseline := Violations(w, Baseline, newest)
	restricted, mixed := violations(w, Restricted, oldest, newest)
	if len(restricted) == 0 && !mixed {
		policy.answer.Missing = nil
		return rules.Pass(w.Object, w.Field, "The pod template satisfies the restricted level, so no Pod Security level would reject it.")
	}
	reason := policy.answer.Reason
	switch policy.answer.State {
	case facts.Present:
		reason = "the namespace has no enforce label, and a cluster-wide default would not be visible"
		policy.answer.Missing = append(policy.answer.Missing, "podSecurity: no enforce label")
	case facts.Absent:
		reason = "the namespace does not exist on the target yet"
		policy.answer.Missing = append(policy.answer.Missing, "namespace: absent on the target")
	}
	var r rules.Result
	switch {
	case len(restricted) == 0:
		r = rules.Unknown(rules.Information, w.Object, w.Field, "The enforced level is unknown: %s. The template fits the current restricted level, but not every older version that a namespace can be pinned to.", reason)
	case len(baseline) == 0:
		r = rules.Unknown(rules.Information, w.Object, w.Field, "The enforced level is unknown: %s. The template fits the baseline level but would violate restricted: %s.", reason, strings.Join(restricted, ", "))
		r.Conditions = restricted
	default:
		r = rules.Unknown(rules.Warning, w.Object, w.Field, "The enforced level is unknown: %s. The template would violate even the baseline level: %s.", reason, strings.Join(baseline, ", "))
		r.Conditions = baseline
	}
	r.Remediation = "Collect the namespace labels, or ask the target operator which level applies."
	return r
}

func results(ctx *rules.Context) map[string]contract.ValidationResult {
	out := map[string]contract.ValidationResult{}
	if ctx.Validation == nil {
		return out
	}
	for _, r := range ctx.Validation.Results {
		k := r.Resource
		k.Group = input.CanonicalGroup(k.Group, k.Kind)
		out[k.Identity()] = r
	}
	return out
}

const DryRunEvidenceID = "ev-dry-run"

const limitDryRun = "The result covers one request and one credential, not scheduling, traffic or storage."

func current(o *input.Object, r contract.ValidationResult) bool {
	digest, err := o.Digest()
	return err == nil && digest == r.ObjectDigest
}

func dryRun(ctx *rules.Context) []rules.Result {
	byKey := results(ctx)
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		v, ok := byKey[o.Identity()]
		if !ok || v.Outcome == contract.DryRunSkipped {
			continue
		}
		var r rules.Result
		switch {
		case !current(o, v):
			r = rules.Unknown(rules.Warning, o, "/", "The dry-run result was recorded for different object content.")
			r.Missing = append(r.Missing, "dry run: object changed since validation")
			r.Remediation = "Repeat the dry run with the current manifest."
		case v.Outcome == contract.DryRunAccepted:
			r = rules.Pass(o, "/", "The API server accepted this object in a dry run.")
		case v.Outcome == contract.DryRunDenied:
			detail := ""
			if len(v.FieldPaths) > 0 {
				detail = " Reported fields: " + strings.Join(v.FieldPaths, ", ") + "."
			}
			r = rules.Fail(rules.Blocker, o, "/", "The API server denied this object in a dry run (category %s, HTTP %d).%s", v.Category, v.HTTPStatus, detail)
			r.Remediation = "Fix the reported field or policy and repeat the dry run."
		default:
			r = rules.Unknown(rules.Warning, o, "/", "The dry run was inconclusive: %s.", strings.TrimSuffix(v.Reason, "."))
			r.Missing = append(r.Missing, "dry run: "+string(v.Outcome))
			r.Remediation = "Resolve the reported condition and repeat the dry run."
		}
		r.Evidence = append(r.Evidence, DryRunEvidenceID)
		r.Requirement = "admission of " + o.Key.String()
		r.Paths = ctx.Graph.Paths(o)
		out = append(out, r.Limit(limitDryRun))
	}
	return out
}

func mutations(ctx *rules.Context) []rules.Result {
	byKey := results(ctx)
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		v, ok := byKey[o.Identity()]
		if !ok || v.Outcome != contract.DryRunAccepted || !current(o, v) {
			continue
		}
		var changed []string
		for _, m := range v.Mutations {
			if m.Attribution != "api-default" {
				changed = append(changed, m.Path)
			}
		}
		sort.Strings(changed)
		var r rules.Result
		switch {
		case v.MutationsUnknown:
			r = rules.Unknown(rules.Information, o, "/", "The API server accepted the object, but its response could not be read, so changes are unknown.")
			r.Missing = append(r.Missing, "changed fields: response not readable")
			r.Remediation = "Repeat the dry run."
		case len(changed) == 0:
			r = rules.Pass(o, "/", "The dry run added nothing beyond known API defaults.")
		default:
			shown := changed
			if len(shown) > 10 {
				shown = append(append([]string{}, shown[:10]...), "and others")
			}
			r = rules.Unknown(rules.Information, o, "/", "The API server returned %d changed fields that are not known defaults: %s.", len(changed), strings.Join(shown, ", "))
			r.Missing = append(r.Missing, "cause of the change: not reported by the API")
			r.Remediation = "Review the listed fields with the owner of the admission configuration."
		}
		r.Evidence = append(r.Evidence, DryRunEvidenceID)
		r.Requirement = "admission of " + o.Key.String()
		r.Paths = ctx.Graph.Paths(o)
		out = append(out, r.Limit(limitDryRun, "Values are not recorded."))
	}
	return out
}

var quotaNeeds = map[string][2]string{
	"cpu":             {"requests", "cpu"},
	"requests.cpu":    {"requests", "cpu"},
	"memory":          {"requests", "memory"},
	"requests.memory": {"requests", "memory"},
	"limits.cpu":      {"limits", "cpu"},
	"limits.memory":   {"limits", "memory"},
}

func suppliedQuotas(ctx *rules.Context) map[string][]contract.ResourceQuota {
	out := map[string][]contract.ResourceQuota{}
	for _, o := range ctx.Graph.OfKind("", "ResourceQuota") {
		q := contract.ResourceQuota{Namespace: o.Key.Namespace, Hard: map[string]string{}}
		for name := range input.Map(o.Body, "spec", "hard") {
			q.Hard[name] = ""
		}
		q.Scoped = len(input.List(o.Body, "spec", "scopes")) > 0 || len(input.Map(o.Body, "spec", "scopeSelector")) > 0
		out[q.Namespace] = append(out[q.Namespace], q)
	}
	return out
}

func quotas(ctx *rules.Context) []rules.Result {
	supplied := suppliedQuotas(ctx)
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		ns := w.Object.Key.Namespace
		found, a := ctx.Target.Quotas(ns)
		own := supplied[ns]
		if ns == "" || a.State == facts.Unknown && len(own) == 0 && ctx.Target.CoverageOf(contract.SectionResourceQuotas) == contract.CoverageNotCollected {
			continue
		}
		requirement := "ResourceQuota in Namespace/" + ns
		field := w.Field + "/containers"
		all := append(append([]contract.ResourceQuota{}, found...), own...)
		missing, scoped := missingResources(w, all, false), missingResources(w, all, true)
		support := podLevelSupport(ctx, w)
		if support == podLevelUsed {
			missing, scoped = nil, nil
		}
		var r rules.Result
		switch {
		case len(missing)+len(scoped) > 0 && support == podLevelUncertain:
			r = rules.Unknown(rules.Warning, w.Object, field, "The Pod states resources at Pod level. Whether that satisfies the ResourceQuota depends on a feature that is not enabled by default before Kubernetes 1.34.")
			r.Missing = append(r.Missing, "PodLevelResources: state on the target")
			r.Remediation = "State the requests and limits for every container as well."
		case len(missing) > 0:
			r = rules.Fail(rules.Warning, w.Object, field, "A ResourceQuota requires resource statements that some containers do not make: %s.", strings.Join(missing, ", "))
			r.Conditions = missing
			r.Remediation = "State the missing requests and limits, or confirm that a LimitRange supplies defaults."
			a.Missing = nil
		case len(scoped) > 0:
			r = rules.Unknown(rules.Warning, w.Object, field, "A ResourceQuota with scopes would require resource statements that some containers do not make, if its scopes match these Pods: %s.", strings.Join(scoped, ", "))
			r.Conditions = scoped
			r.Missing = append(r.Missing, "resourceQuotas: scope match not evaluated")
			r.Remediation = "State the requests and limits, or compare the quota scopes with the Pods."
		case a.State == facts.Unknown:
			r = rules.Unknown(rules.Information, w.Object, field, "Whether a ResourceQuota requires resource statements is unknown: %s.", a.Reason)
			r.Remediation = "Collect quotas for this namespace."
		default:
			r = rules.Pass(w.Object, field, "The containers state every resource that the known quotas require.")
		}
		r.Requirement = requirement
		r.Paths = ctx.Graph.Paths(w.Object, requirement)
		out = append(out, r.With(a).Limit("LimitRange defaults and remaining quota were not evaluated."))
	}
	return out
}

const (
	podLevelIgnored = iota
	podLevelUncertain
	podLevelUsed
)

func podLevelSupport(ctx *rules.Context, w *graph.Workload) int {
	stated := false
	for _, section := range []string{"requests", "limits"} {
		for name, v := range input.Map(w.Spec, "resources", section) {
			stated = stated || v != nil && (name == "cpu" || name == "memory" || strings.HasPrefix(name, "hugepages-"))
		}
	}
	_, minor, a := ctx.Target.ServerVersion()
	switch {
	case !stated || a.State == facts.Present && minor < podLevelAlpha:
		return podLevelIgnored
	case a.State == facts.Present && minor >= podLevelDefault:
		return podLevelUsed
	}
	return podLevelUncertain
}

func states(resources map[string]any, need [2]string) bool {
	if v, ok := input.Lookup(resources, need[0], need[1]); ok && v != nil {
		return true
	}
	if need[0] != "requests" {
		return false
	}
	v, ok := input.Lookup(resources, "limits", need[1])
	return ok && v != nil
}

func missingResources(w *graph.Workload, quotas []contract.ResourceQuota, scoped bool) []string {
	needed := map[string][2]string{}
	for _, q := range quotas {
		if q.Scoped != scoped {
			continue
		}
		for name := range q.Hard {
			if need, ok := quotaNeeds[name]; ok {
				needed[need[0]+"."+need[1]] = need
			}
		}
	}
	var out []string
	for label, need := range needed {
		for _, c := range w.Containers {
			if c.Kind != "ephemeralContainers" && !states(input.Map(c.Body, "resources"), need) {
				out = append(out, label)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}
