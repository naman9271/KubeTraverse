package remediate

import (
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/patch"
	"github.com/naman9271/kubetraverse/internal/rules/api"
	"github.com/naman9271/kubetraverse/internal/rules/networking"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func (b *builder) suggest(f contract.Finding) (*contract.Suggestion, string) {
	switch f.RuleID {
	case "KT-STOR-001":
		return b.storageClass(f)
	case "KT-NET-001":
		return b.ingressClass(f)
	case "KT-NET-002":
		return b.annotation(f)
	case "KT-API-001", "KT-API-003":
		return b.version(f)
	case "KT-COMP-005":
		return b.nodeLabel(f)
	case "KT-ADM-001":
		return b.podSecurity(f)
	case "KT-GRAPH-001", "KT-ID-002":
		return nil, "The content of the missing object is not known, so it cannot be written for you."
	case "KT-ID-001", "KT-ID-003":
		return nil, "Identity settings have no mechanical equivalent on another platform. The permissions must be created again."
	}
	return nil, "No safe mechanical change is known for this kind of problem."
}

func suggestion(f contract.Finding, ops ...contract.PatchOperation) *contract.Suggestion {
	return &contract.Suggestion{
		RuleID: f.RuleID, FindingIDs: []string{f.ID}, Resource: f.Resource, Field: f.Field, Problem: f.Message, Simulation: NotSimulated,
		Preconditions: []string{}, SideEffects: []string{}, Unsupported: []string{},
		Changes: []contract.Change{{Resource: selector(f.Resource), Patch: ops}},
	}
}

func (b *builder) object(f contract.Finding) *input.Object {
	k := f.Resource
	k.Group = input.CanonicalGroup(k.Group, k.Kind)
	if o := b.objects[k.Identity()]; o != nil {
		return o
	}
	if k.Namespace != "" {
		k.Namespace = ""
		return b.objects[k.Identity()]
	}
	return nil
}

func at(body any, pointer string) (any, bool) {
	path, err := patch.Pointer(pointer)
	if err != nil {
		return nil, false
	}
	for _, p := range path {
		switch t := body.(type) {
		case map[string]any:
			v, ok := t[p]
			if !ok {
				return nil, false
			}
			body = v
		case []any:
			i, err := strconv.Atoi(p)
			if err != nil || i < 0 || i >= len(t) {
				return nil, false
			}
			body = t[i]
		default:
			return nil, false
		}
	}
	return body, true
}

func (b *builder) onlyReadWriteOnce(f contract.Finding) bool {
	o := b.object(f)
	if o == nil {
		return false
	}
	path := "/spec/accessModes"
	if i := strings.LastIndex(f.Field, "/spec/storageClassName"); i > 0 {
		path = f.Field[:i] + path
	}
	v, _ := at(o.Body, path)
	modes, _ := v.([]any)
	return len(modes) == 1 && input.SameString(modes[0], "ReadWriteOnce")
}

func (b *builder) storageClass(f contract.Finding) (*contract.Suggestion, string) {
	from := named(b.causes[f.ID], "StorageClass")
	if f.Outcome != contract.OutcomeFail || from == "" || !strings.HasSuffix(f.Field, "/storageClassName") {
		return nil, "The missing class cannot be determined from this finding."
	}
	to, chosen := b.opts.StorageClasses[from]
	if !chosen {
		if b.opts.Profile == nil {
			return nil, "Supply the target profile, or name the replacement with --map-storage-class " + from + "=NAME."
		}
		var defaults []string
		for _, c := range b.opts.Profile.Capabilities.StorageClasses.Value {
			if c.Default {
				defaults = append(defaults, c.Name)
			}
		}
		if len(defaults) != 1 {
			return nil, "The target has no single default StorageClass. Name the replacement with --map-storage-class " + from + "=NAME."
		}
		if b.object(f) == nil {
			return nil, "Supply the manifests to check the access mode, or name the replacement with --map-storage-class " + from + "=NAME."
		}
		if !b.onlyReadWriteOnce(f) {
			return nil, "Only claims that ask for ReadWriteOnce alone are mapped to the default class. Name the replacement with --map-storage-class " + from + "=NAME."
		}
		to = defaults[0]
	}
	s := suggestion(f, contract.PatchOperation{Op: "replace", Path: f.Field, Value: to})
	s.Replaces, s.ReplacedBy = evidence.SafeText(from), evidence.SafeText(to)
	s.Rationale = "StorageClass " + evidence.SafeText(to) + " replaces " + evidence.SafeText(from) + ", which the target does not have."
	s.Preconditions = []string{"The replacement offers the access mode, the size and the performance that the application needs.", "The data is copied separately. A new claim starts empty."}
	s.SideEffects = []string{"The class of an existing claim cannot be changed. The claim, and a StatefulSet with claim templates, must be created again."}
	s.Unsupported = []string{"Performance, encryption, snapshots and zones of the two classes were not compared."}
	if !chosen {
		s.Unsupported = append(s.Unsupported, "The default class of the target was taken as the replacement, because no mapping was given.")
	}
	s.Expected = "The claim names a class that exists on the target."
	return s, ""
}

func (b *builder) ingressClass(f contract.Finding) (*contract.Suggestion, string) {
	from := named(b.causes[f.ID], "IngressClass")
	if f.Outcome != contract.OutcomeFail || from == "" || f.Field != "/spec/ingressClassName" {
		return nil, "The missing class cannot be determined from this finding."
	}
	to, chosen := b.opts.IngressClasses[from]
	if !chosen {
		o := b.object(f)
		if b.opts.Profile == nil || o == nil {
			return nil, "Supply the manifests and the target profile, or name the replacement with --map-ingress-class " + from + "=NAME."
		}
		classes := b.opts.Profile.Capabilities.IngressClasses.Value
		if len(classes) != 1 {
			return nil, "The target does not have exactly one IngressClass. Name the replacement with --map-ingress-class " + from + "=NAME."
		}
		for key := range input.Map(o.Body, "metadata", "annotations") {
			if _, _, ok := networking.Integration("Ingress", key); ok {
				return nil, "The Ingress has settings for its present controller. Translate them first, then name the replacement with --map-ingress-class " + from + "=NAME."
			}
		}
		to = classes[0].Name
	}
	s := suggestion(f, contract.PatchOperation{Op: "replace", Path: f.Field, Value: to})
	s.Replaces, s.ReplacedBy = evidence.SafeText(from), evidence.SafeText(to)
	s.Rationale = "IngressClass " + evidence.SafeText(to) + " replaces " + evidence.SafeText(from) + ", which the target does not have."
	s.Preconditions = []string{"The controller of the replacement supports the path types and the TLS settings that the Ingress uses."}
	s.SideEffects = []string{"Traffic goes through another controller, so its address, defaults and logs differ."}
	s.Unsupported = []string{"Annotations for the earlier controller are not translated."}
	s.Expected = "The Ingress names a class that exists on the target."
	return s, ""
}

var sensitive = []string{"internal", "scheme", "source-range", "whitelist", "allowlist", "denylist", "inbound", "security-group", "auth", "ssl", "tls", "cert", "waf", "shield", "acl", "subnet", "allowed", "backend-config", "armor", "private"}

func (b *builder) annotation(f contract.Finding) (*contract.Suggestion, string) {
	key, ok := strings.CutPrefix(f.Field, "/metadata/annotations/")
	if f.Outcome != contract.OutcomeFail || !ok {
		return nil, "Whether the target reads this annotation is not known."
	}
	for _, word := range sensitive {
		if strings.Contains(strings.ToLower(key), word) {
			return nil, "The annotation can limit who reaches the service, so removing it can expose the service. Translate it by hand."
		}
	}
	s := suggestion(f, contract.PatchOperation{Op: "remove", Path: f.Field})
	s.Rationale = "The target ignores this annotation. Removing it makes the manifest show what really applies."
	s.Preconditions = []string{"Nobody relies on the setting, or its equivalent for the target was added."}
	s.SideEffects = []string{"The setting is lost on clusters that do read it. Keep the change in an overlay for this target."}
	s.Unsupported = []string{"The equivalent setting of the target controller is not known to this tool."}
	s.Expected = "The manifest has no setting that the target ignores. The behaviour on the target does not change."
	return s, ""
}

var sameSchema = map[string]string{
	"batch/v1beta1/CronJob":                       "batch/v1",
	"autoscaling/v2beta2/HorizontalPodAutoscaler": "autoscaling/v2",
	"policy/v1beta1/PodDisruptionBudget":          "policy/v1",
	"rbac.authorization.k8s.io/v1beta1/Role":      "rbac.authorization.k8s.io/v1", "rbac.authorization.k8s.io/v1beta1/RoleBinding": "rbac.authorization.k8s.io/v1",
	"rbac.authorization.k8s.io/v1beta1/ClusterRole": "rbac.authorization.k8s.io/v1", "rbac.authorization.k8s.io/v1beta1/ClusterRoleBinding": "rbac.authorization.k8s.io/v1",
	"storage.k8s.io/v1beta1/StorageClass": "storage.k8s.io/v1", "storage.k8s.io/v1beta1/CSIDriver": "storage.k8s.io/v1",
	"scheduling.k8s.io/v1beta1/PriorityClass": "scheduling.k8s.io/v1", "networking.k8s.io/v1beta1/IngressClass": "networking.k8s.io/v1",
	"apps/v1beta1/Deployment": "apps/v1", "apps/v1beta2/Deployment": "apps/v1", "extensions/v1beta1/Deployment": "apps/v1",
	"apps/v1beta1/StatefulSet": "apps/v1", "apps/v1beta2/StatefulSet": "apps/v1",
	"apps/v1beta2/DaemonSet": "apps/v1", "extensions/v1beta1/DaemonSet": "apps/v1",
	"apps/v1beta2/ReplicaSet": "apps/v1", "extensions/v1beta1/ReplicaSet": "apps/v1",
	"extensions/v1beta1/NetworkPolicy": "networking.k8s.io/v1",
}

func (b *builder) version(f contract.Finding) (*contract.Suggestion, string) {
	k := f.Resource
	id := k.Group + "/" + k.Version + "/" + k.Kind
	if id == "networking.k8s.io/v1beta1/Ingress" || id == "extensions/v1beta1/Ingress" {
		return b.ingressVersion(f)
	}
	to, ok := sameSchema[id]
	if !ok {
		if replacement := api.Replacement(k.Group, k.Version, k.Kind); replacement != "" {
			return nil, "The fields of the replacement " + replacement + " differ. Rewrite the object by hand."
		}
		return nil, "No replacement version is known."
	}
	if strings.HasPrefix(to, "apps/") {
		o := b.object(f)
		if o == nil {
			return nil, "The replacement needs a selector. Supply the manifests to check that the object has one."
		}
		if input.Map(o.Body, "spec", "selector") == nil {
			return nil, "The replacement needs a selector, and the object has none. Add the selector by hand."
		}
	}
	s := suggestion(f, contract.PatchOperation{Op: "replace", Path: "/apiVersion", Value: to})
	s.Field = "/apiVersion"
	s.Rationale = to + " has the same fields for " + k.Kind + "."
	s.Preconditions = []string{"Every cluster that still uses this manifest serves " + to + "."}
	s.Unsupported = []string{"Defaults of the two versions can differ."}
	if k.Kind == "PodDisruptionBudget" {
		s.SideEffects = []string{"An empty selector selects no Pods in policy/v1beta1 and every Pod of the namespace in policy/v1."}
	}
	if strings.HasPrefix(to, "apps/") {
		s.SideEffects = []string{"Defaults such as the update strategy and the revision history limit differ from the old versions."}
	}
	s.Expected = "The object uses a version that current releases serve."
	return s, ""
}

func (b *builder) ingressVersion(f contract.Finding) (*contract.Suggestion, string) {
	o := b.object(f)
	if o == nil {
		return nil, "The fields of networking.k8s.io/v1 differ. Supply the manifests so that they can be converted."
	}
	ops := []contract.PatchOperation{{Op: "replace", Path: "/apiVersion", Value: "networking.k8s.io/v1"}}
	backend := func(from any) (map[string]any, bool) {
		m, _ := from.(map[string]any)
		name, _ := m["serviceName"].(string)
		if name == "" || len(m) != 2 {
			return nil, false
		}
		port := map[string]any{}
		switch p := m["servicePort"].(type) {
		case string:
			port["name"] = p
		case int64:
			port["number"] = p
		default:
			return nil, false
		}
		return map[string]any{"service": map[string]any{"name": name, "port": port}}, true
	}
	const why = "A backend of this Ingress cannot be converted mechanically."
	if old, ok := at(o.Body, "/spec/backend"); ok {
		next, ok := backend(old)
		if !ok {
			return nil, why
		}
		ops = append(ops, contract.PatchOperation{Op: "remove", Path: "/spec/backend"}, contract.PatchOperation{Op: "add", Path: "/spec/defaultBackend", Value: next})
	}
	for i, rule := range input.List(o.Body, "spec", "rules") {
		for j, path := range input.List(rule, "http", "paths") {
			base := "/spec/rules/" + strconv.Itoa(i) + "/http/paths/" + strconv.Itoa(j)
			old, _ := input.Lookup(path, "backend")
			next, ok := backend(old)
			if !ok {
				return nil, why
			}
			ops = append(ops, contract.PatchOperation{Op: "replace", Path: base + "/backend", Value: next})
			if input.String(path, "pathType") == "" {
				ops = append(ops, contract.PatchOperation{Op: "add", Path: base + "/pathType", Value: "ImplementationSpecific"})
			}
		}
	}
	s := suggestion(f, ops...)
	s.Field = "/apiVersion"
	s.Rationale = "networking.k8s.io/v1 has other backend fields and needs a path type. The change converts them."
	s.Preconditions = []string{"Every cluster that still uses this manifest serves networking.k8s.io/v1."}
	s.SideEffects = []string{"The path type ImplementationSpecific keeps the earlier matching of the controller. Another controller can match paths in another way."}
	s.Unsupported = []string{"Annotations are not converted."}
	s.Expected = "The Ingress uses the version that current releases serve."
	return s, ""
}

var renamedLabels = map[string]string{
	"beta.kubernetes.io/arch":                  "kubernetes.io/arch",
	"beta.kubernetes.io/os":                    "kubernetes.io/os",
	"beta.kubernetes.io/instance-type":         "node.kubernetes.io/instance-type",
	"failure-domain.beta.kubernetes.io/zone":   "topology.kubernetes.io/zone",
	"failure-domain.beta.kubernetes.io/region": "topology.kubernetes.io/region",
}

func (b *builder) selects(f contract.Finding, label string) bool {
	o := b.objects[f.Resource.Identity()]
	if o == nil {
		return false
	}
	w := b.graph.WorkloadOf(o)
	if w == nil {
		return false
	}
	_, ok := input.Map(w.Spec, "nodeSelector")[label]
	return ok
}

func (b *builder) nodeLabel(f contract.Finding) (*contract.Suggestion, string) {
	i := strings.LastIndex(f.Field, "/nodeSelector/")
	if i < 0 {
		return nil, "Affinity rules can combine several conditions. Change them by hand."
	}
	key := strings.ReplaceAll(strings.ReplaceAll(f.Field[i+len("/nodeSelector/"):], "~1", "/"), "~0", "~")
	if to, ok := renamedLabels[key]; ok {
		if b.selects(f, to) {
			return nil, "The selector already names " + to + " as well. Remove one of the two labels by hand."
		}
		s := suggestion(f, contract.PatchOperation{Op: "move", From: f.Field, Path: f.Field[:i] + "/nodeSelector/" + input.Escape(to)})
		s.Rationale = "Kubernetes replaced the label " + key + " with " + to + ", which has the same values."
		s.Preconditions = []string{"The nodes of every cluster that uses this manifest have the new label."}
		s.Unsupported = []string{"The value itself is not translated."}
		s.Expected = "The selector uses the label that current nodes have."
		return s, ""
	}
	if f.Outcome == contract.OutcomeFail && evidence.ZoneKey(key) {
		s := suggestion(f, contract.PatchOperation{Op: "remove", Path: f.Field})
		s.Rationale = "The zone in the selector belongs to another cluster. Without the selector the scheduler can use every zone of the target."
		s.Preconditions = []string{"The workload does not have to run in a certain zone."}
		s.SideEffects = []string{"Pods can run in another zone than the services that they use."}
		s.Unsupported = []string{"Volumes that are bound to a zone still limit where the Pod can run."}
		s.Expected = "The selector no longer excludes every node."
		return s, ""
	}
	return nil, "What the label stands for on the old cluster is not known. Choose a label of the target nodes by hand."
}

var hardening = map[string]bool{
	"runAsNonRoot is not true": true, "allowPrivilegeEscalation is not false": true, "capabilities do not drop ALL": true, "seccompProfile is not RuntimeDefault or Localhost": true,
}

func opposite(c map[string]any) bool {
	nonRoot, stated := input.Bool(c, "runAsNonRoot")
	user, numbered := input.Int(c, "runAsUser")
	more, _ := input.Bool(c, "allowPrivilegeEscalation")
	return stated && !nonRoot || numbered && user == 0 || more || input.String(c, "seccompProfile", "type") == "Unconfined"
}

func (b *builder) podSecurity(f contract.Finding) (*contract.Suggestion, string) {
	for _, c := range f.Conditions {
		if !hardening[c] {
			return nil, "The Pod asks for access that the namespace level does not allow. Decide whether it needs that access."
		}
	}
	o := b.object(f)
	if o == nil || len(f.Conditions) == 0 {
		return nil, "Supply the manifests so that the settings can be added to each container."
	}
	w, ok := graph.WorkloadOf(o)
	if !ok {
		return nil, "The Pod template cannot be read."
	}
	contexts := []map[string]any{input.Map(w.Spec, "securityContext")}
	for _, c := range w.Containers {
		contexts = append(contexts, input.Map(c.Body, "securityContext"))
	}
	for _, c := range contexts {
		if opposite(c) {
			return nil, "The template asks for root, for more privileges or for no seccomp profile on purpose. Decide whether it needs that."
		}
	}
	merge := map[string]any{}
	want := map[string]bool{}
	for _, c := range f.Conditions {
		want[c] = true
	}
	ops := []contract.PatchOperation{}
	set := func(base string, have map[string]any, values map[string]any) {
		if len(values) == 0 {
			return
		}
		if have == nil {
			ops = append(ops, contract.PatchOperation{Op: "add", Path: base + "/securityContext", Value: values})
			return
		}
		for _, k := range []string{"allowPrivilegeEscalation", "capabilities", "runAsNonRoot", "seccompProfile"} {
			if v, ok := values[k]; ok {
				ops = append(ops, contract.PatchOperation{Op: "add", Path: base + "/securityContext/" + k, Value: v})
			}
		}
	}
	if want["runAsNonRoot is not true"] {
		merge["runAsNonRoot"] = true
	}
	if want["seccompProfile is not RuntimeDefault or Localhost"] {
		merge["seccompProfile"] = map[string]any{"type": "RuntimeDefault"}
	}
	set(w.Field, input.Map(w.Spec, "securityContext"), merge)
	for _, c := range w.Containers {
		if c.Kind == "ephemeralContainers" {
			return nil, "Ephemeral containers cannot be changed in a manifest."
		}
		have := input.Map(c.Body, "securityContext")
		values := map[string]any{}
		if want["allowPrivilegeEscalation is not false"] {
			values["allowPrivilegeEscalation"] = false
		}
		if want["capabilities do not drop ALL"] {
			caps := map[string]any{"drop": []any{"ALL"}}
			if add := input.List(have, "capabilities", "add"); len(add) > 0 {
				caps["add"] = add
			}
			values["capabilities"] = caps
		}
		set(c.Field, have, values)
	}
	s := suggestion(f, ops...)
	s.Rationale = "The level of the namespace needs these settings, and the template does not state them."
	if f.Outcome == contract.OutcomeUnknown {
		s.Rationale = "The level of the namespace is not known. With these settings the template fits every level."
	}
	s.Preconditions = []string{"The image runs as a user other than root.", "The process needs no Linux capability and no change of user."}
	s.SideEffects = []string{"An image that starts as root no longer starts.", "Every Pod of the workload is replaced."}
	s.Unsupported = []string{"The user and the file permissions inside the image were not checked."}
	s.Expected = "The Pod template fits the level restricted, so it fits every level."
	return s, ""
}
