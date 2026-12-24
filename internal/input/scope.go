package input

import (
	"sort"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var canonicalGroups = map[string]map[string]string{
	"extensions": {
		"DaemonSet":     "apps",
		"Deployment":    "apps",
		"Ingress":       "networking.k8s.io",
		"NetworkPolicy": "networking.k8s.io",
		"ReplicaSet":    "apps",
	},
	"events.k8s.io": {"Event": ""},
}

func CanonicalGroup(group, kind string) string {
	if to, ok := canonicalGroups[group][kind]; ok {
		return to
	}
	return group
}

var clusterScoped = map[string]map[string]bool{
	"":                             set("ComponentStatus", "Namespace", "Node", "PersistentVolume"),
	"admissionregistration.k8s.io": set("MutatingAdmissionPolicy", "MutatingAdmissionPolicyBinding", "MutatingWebhookConfiguration", "ValidatingAdmissionPolicy", "ValidatingAdmissionPolicyBinding", "ValidatingWebhookConfiguration"),
	"apiextensions.k8s.io":         set("CustomResourceDefinition"),
	"apiregistration.k8s.io":       set("APIService"),
	"certificates.k8s.io":          set("CertificateSigningRequest", "ClusterTrustBundle"),
	"flowcontrol.apiserver.k8s.io": set("FlowSchema", "PriorityLevelConfiguration"),
	"networking.k8s.io":            set("IngressClass", "IPAddress", "ServiceCIDR"),
	"node.k8s.io":                  set("RuntimeClass"),
	"policy":                       set("PodSecurityPolicy"),
	"rbac.authorization.k8s.io":    set("ClusterRole", "ClusterRoleBinding"),
	"resource.k8s.io":              set("DeviceClass", "ResourceSlice"),
	"scheduling.k8s.io":            set("PriorityClass"),
	"storage.k8s.io":               set("CSIDriver", "CSINode", "StorageClass", "VolumeAttachment", "VolumeAttributesClass"),
	"gateway.networking.k8s.io":    set("GatewayClass"),
	"snapshot.storage.k8s.io":      set("VolumeSnapshotClass", "VolumeSnapshotContent"),
	"external-secrets.io":          set("ClusterExternalSecret", "ClusterSecretStore"),
	"cert-manager.io":              set("ClusterIssuer"),
}

var namespaced = map[string]map[string]bool{
	"":                           set("ConfigMap", "Endpoints", "Event", "LimitRange", "PersistentVolumeClaim", "Pod", "PodTemplate", "ReplicationController", "ResourceQuota", "Secret", "Service", "ServiceAccount"),
	"apps":                       set("ControllerRevision", "DaemonSet", "Deployment", "ReplicaSet", "StatefulSet"),
	"autoscaling":                set("HorizontalPodAutoscaler"),
	"batch":                      set("CronJob", "Job"),
	"certificates.k8s.io":        set("PodCertificateRequest"),
	"coordination.k8s.io":        set("Lease", "LeaseCandidate"),
	"discovery.k8s.io":           set("EndpointSlice"),
	"networking.k8s.io":          set("Ingress", "NetworkPolicy"),
	"policy":                     set("PodDisruptionBudget"),
	"rbac.authorization.k8s.io":  set("Role", "RoleBinding"),
	"resource.k8s.io":            set("ResourceClaim", "ResourceClaimTemplate"),
	"storage.k8s.io":             set("CSIStorageCapacity"),
	"gateway.networking.k8s.io":  set("Gateway", "GRPCRoute", "HTTPRoute", "ReferenceGrant", "TCPRoute", "TLSRoute", "UDPRoute"),
	"snapshot.storage.k8s.io":    set("VolumeSnapshot"),
	"bitnami.com":                set("SealedSecret"),
	"cert-manager.io":            set("Certificate", "CertificateRequest", "Issuer"),
	"external-secrets.io":        set("ExternalSecret", "SecretStore"),
	"secrets-store.csi.x-k8s.io": set("SecretProviderClass"),
}

func set(items ...string) map[string]bool {
	out := make(map[string]bool, len(items))
	for _, item := range items {
		out[item] = true
	}
	return out
}

type ScopeResolver func(group, kind string) contract.Scope

func StaticScope(group, kind string) contract.Scope {
	group = CanonicalGroup(group, kind)
	if clusterScoped[group][kind] {
		return contract.ScopeCluster
	}
	if namespaced[group][kind] {
		return contract.ScopeNamespaced
	}
	return contract.ScopeUnknown
}

func (b *Bundle) crdScope(group, kind string) contract.Scope {
	for _, o := range b.Objects {
		if o.Key.Kind != "CustomResourceDefinition" || o.Key.Group != "apiextensions.k8s.io" {
			continue
		}
		if String(o.Body, "spec", "group") != group || String(o.Body, "spec", "names", "kind") != kind {
			continue
		}
		switch String(o.Body, "spec", "scope") {
		case "Namespaced":
			return contract.ScopeNamespaced
		case "Cluster":
			return contract.ScopeCluster
		}
	}
	return contract.ScopeUnknown
}

func (b *Bundle) Normalize(defaultNamespace string, resolvers ...ScopeResolver) error {
	type groupKind struct{ group, kind string }
	cache := map[groupKind]contract.Scope{}
	resolve := func(group, kind string) contract.Scope {
		key := groupKind{group, kind}
		if scope, ok := cache[key]; ok {
			return scope
		}
		scope := StaticScope(group, kind)
		if scope == contract.ScopeUnknown && !evidence.BuiltinGroup(group) {
			scope = b.crdScope(group, kind)
		}
		for _, r := range resolvers {
			if scope != contract.ScopeUnknown {
				break
			}
			if r != nil {
				scope = r(group, kind)
			}
		}
		cache[key] = scope
		return scope
	}

	seen := map[string]*Object{}
	var generated []*Object
	var problems []Diagnostic
	for _, o := range b.Objects {
		o.Scope = resolve(o.Key.Group, o.Key.Kind)
		switch o.Scope {
		case contract.ScopeCluster:
			o.Key.Namespace = ""
		case contract.ScopeNamespaced:
			if o.Key.Namespace == "" {
				o.Key.Namespace = defaultNamespace
			}
		}
		id := o.Identity()
		if o.generated {
			generated = append(generated, o)
			continue
		}
		if first, dup := seen[id]; dup {
			problems = append(problems, Diagnostic{
				Path:     o.Origin.Path,
				Document: o.Origin.DocumentIndex,
				Line:     o.Origin.Line,
				Message:  "duplicate resource identity " + o.Key.String() + " already defined at " + first.Origin.Path + ":" + itoa(first.Origin.Line),
			})
			continue
		}
		seen[id] = o
	}
	if len(problems) > 0 {
		return &Error{Diagnostics: problems}
	}
	if err := orderGenerated(generated); err != nil {
		return err
	}
	next := map[string]int{}
	for _, o := range generated {
		base, id := o.Key.Name, o.Identity()
		n := next[id]
		for {
			n++
			if n > 1 {
				o.Key.Name = base + "#" + itoa(n)
			}
			if _, taken := seen[o.Identity()]; !taken {
				break
			}
		}
		next[id] = n
		seen[o.Identity()] = o
	}
	return nil
}

func orderGenerated(objects []*Object) error {
	keys := make(map[*Object]string, len(objects))
	for _, o := range objects {
		digest, err := o.Digest()
		if err != nil {
			return err
		}
		keys[o] = o.Identity() + "|" + o.Key.Version + "|" + digest
	}
	sort.SliceStable(objects, func(i, j int) bool { return keys[objects[i]] < keys[objects[j]] })
	return nil
}
