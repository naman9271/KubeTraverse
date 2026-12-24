package graph

import (
	"sort"
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	maxPathDepth = 8
	maxPaths     = 256

	MaxSelectorEdges = 20_000

	ConfidenceExact     = "exact"
	ConfidenceHeuristic = "heuristic"

	ResolvedBundle     = "bundle"
	ResolvedExternal   = "external"
	ResolvedCapability = "capability"
)

type Relation string

const (
	RelServiceAccount Relation = "uses-service-account"
	RelClaim          Relation = "mounts-claim"
	RelClaimTemplate  Relation = "declares-claim-template"
	RelStorageClass   Relation = "requests-storage-class"
	RelCSIDriver      Relation = "provisioned-by"
	RelConfigMap      Relation = "reads-config-map"
	RelSecret         Relation = "reads-secret"
	RelPullSecret     Relation = "pulls-with-secret"
	RelIngressClass   Relation = "requests-ingress-class"
	RelBackend        Relation = "routes-to-service"
	RelSelects        Relation = "selects-workload"
	RelRuntimeClass   Relation = "requests-runtime-class"
	RelPriorityClass  Relation = "requests-priority-class"
	RelGoverning      Relation = "governed-by-service"
	RelScales         Relation = "scales-workload"
	RelOwner          Relation = "owned-by"
	RelGatewayClass   Relation = "requests-gateway-class"
	RelParentGateway  Relation = "attached-to-gateway"
	RelSnapshotClass  Relation = "requests-snapshot-class"
	RelSnapshotSource Relation = "snapshots-claim"
	RelDataSource     Relation = "restores-from"
	RelCustomAPI      Relation = "requires-api"
	RelAttributes     Relation = "requests-attributes-class"
	RelDeviceClass    Relation = "requests-device-class"
	RelResourceClaim  Relation = "uses-resource-claim"
	RelVolume         Relation = "binds-volume"
	RelSecretStore    Relation = "reads-secret-store"
	RelProducer       Relation = "secret-produced-by"
)

type Edge struct {
	From       *input.Object
	To         contract.ResourceKey
	Target     *input.Object
	Relation   Relation
	Field      string
	Via        string
	Optional   bool
	Confidence string
	Port       any
	Ref        any
}

func (e Edge) Resolution() string {
	if e.Target != nil {
		return ResolvedBundle
	}
	switch e.Relation {
	case RelStorageClass, RelIngressClass, RelRuntimeClass, RelGatewayClass, RelSnapshotClass, RelCustomAPI, RelCSIDriver:
		return ResolvedCapability
	}
	return ResolvedExternal
}

type Graph struct {
	Objects   []*input.Object
	Workloads []*Workload
	Claims    []Claim
	Edges     []Edge

	SelectorsTruncated bool

	index    map[string]*input.Object
	kinds    map[string][]*input.Object
	incoming map[*input.Object][]int
	outgoing map[*input.Object][]int
	workload map[*input.Object]*Workload
	producer map[string]*input.Object
}

func Build(b *input.Bundle) *Graph {
	g := &Graph{
		index:    make(map[string]*input.Object, len(b.Objects)),
		kinds:    map[string][]*input.Object{},
		incoming: map[*input.Object][]int{},
		outgoing: map[*input.Object][]int{},
		workload: map[*input.Object]*Workload{},
		producer: map[string]*input.Object{},
	}
	g.Objects = append(g.Objects, b.Objects...)
	sort.SliceStable(g.Objects, func(i, j int) bool {
		a, c := g.Objects[i], g.Objects[j]
		if a.Identity() != c.Identity() {
			return a.Identity() < c.Identity()
		}
		return a.Key.Version < c.Key.Version
	})
	for _, o := range g.Objects {
		g.index[o.Identity()] = o
		if secret := producedSecret(o); secret != "" {
			g.producer[key("", "Secret", o.Key.Namespace, secret).Identity()] = o
		}
		group := input.CanonicalGroup(o.Key.Group, o.Key.Kind)
		g.kinds[group+"|"+o.Key.Kind] = append(g.kinds[group+"|"+o.Key.Kind], o)
		if w, ok := WorkloadOf(o); ok {
			g.Workloads = append(g.Workloads, w)
			g.workload[o] = w
		}
	}
	for _, o := range g.Objects {
		w := g.workload[o]
		claims := claimsOf(o, w)
		g.Claims = append(g.Claims, claims...)
		for _, c := range claims {
			g.claimEdges(c)
		}
		if w != nil {
			g.workloadEdges(w)
		}
		g.objectEdges(o)
		g.customEdges(o)
		g.ownerEdges(o)
	}
	g.selectorEdges()
	sort.SliceStable(g.Edges, func(i, j int) bool {
		a, c := g.Edges[i], g.Edges[j]
		if x, y := a.From.Identity(), c.From.Identity(); x != y {
			return x < y
		}
		if a.Field != c.Field {
			return a.Field < c.Field
		}
		return a.To.Identity() < c.To.Identity()
	})
	for i, e := range g.Edges {
		g.outgoing[e.From] = append(g.outgoing[e.From], i)
		if e.Target != nil {
			g.incoming[e.Target] = append(g.incoming[e.Target], i)
		}
	}
	return g
}

func (g *Graph) Find(key contract.ResourceKey) *input.Object {
	key.Group = input.CanonicalGroup(key.Group, key.Kind)
	return g.index[key.Identity()]
}

func (g *Graph) OfKind(group, kind string) []*input.Object { return g.kinds[group+"|"+kind] }

func (g *Graph) WorkloadOf(o *input.Object) *Workload { return g.workload[o] }

func (g *Graph) From(o *input.Object) []Edge { return g.pick(g.outgoing[o]) }

func (g *Graph) pick(ids []int) []Edge {
	out := make([]Edge, len(ids))
	for i, id := range ids {
		out[i] = g.Edges[id]
	}
	return out
}

func (g *Graph) add(e Edge) {
	if e.Confidence == "" {
		e.Confidence = ConfidenceExact
	}
	if e.Target == nil {
		e.Target = g.Find(e.To)
	}
	if e.Target == e.From {
		return
	}
	g.Edges = append(g.Edges, e)
}

func key(group, kind, namespace, name string) contract.ResourceKey {
	return contract.ResourceKey{Group: group, Kind: kind, Namespace: namespace, Name: name}
}

func producedSecret(o *input.Object) string {
	name := ""
	switch o.Key.Group + "/" + o.Key.Kind {
	case "external-secrets.io/ExternalSecret":
		name = input.String(o.Body, "spec", "target", "name")
	case "bitnami.com/SealedSecret":
	case "cert-manager.io/Certificate":
		return input.String(o.Body, "spec", "secretName")
	default:
		return ""
	}
	if name == "" {
		name = o.Key.Name
	}
	return name
}

func (g *Graph) Producer(k contract.ResourceKey) *input.Object { return g.producer[k.Identity()] }

func (g *Graph) customEdges(o *input.Object) {
	if o.Key.Group != "external-secrets.io" || o.Key.Kind != "ExternalSecret" {
		return
	}
	name := input.String(o.Body, "spec", "secretStoreRef", "name")
	if name == "" {
		return
	}
	kind, namespace := input.String(o.Body, "spec", "secretStoreRef", "kind"), o.Key.Namespace
	if kind == "ClusterSecretStore" {
		namespace = ""
	} else {
		kind = "SecretStore"
	}
	g.add(Edge{From: o, To: key("external-secrets.io", kind, namespace, name), Relation: RelSecretStore, Field: "/spec/secretStoreRef"})
}

func (g *Graph) claimEdges(c Claim) {
	if c.VolumeName != "" {
		g.add(Edge{From: c.Object, To: key("", "PersistentVolume", "", c.VolumeName), Relation: RelVolume, Field: strings.TrimSuffix(c.Field, "/spec") + "/spec/volumeName", Via: c.Label})
	}
	if c.Mode == ClassNamed {
		g.add(Edge{From: c.Object, To: key("storage.k8s.io", "StorageClass", "", c.Class), Relation: RelStorageClass, Field: c.ClassField, Via: c.Label})
	}
	if name := input.String(c.Spec, "volumeAttributesClassName"); name != "" {
		g.add(Edge{From: c.Object, To: key("storage.k8s.io", "VolumeAttributesClass", "", name), Relation: RelAttributes, Field: strings.TrimSuffix(c.Field, "/spec") + "/spec/volumeAttributesClassName", Via: c.Label})
	}
	for _, source := range []string{"dataSource", "dataSourceRef"} {
		ref := input.Map(c.Spec, source)
		name := input.String(ref, "name")
		if name == "" {
			continue
		}
		namespace := input.String(ref, "namespace")
		if namespace == "" {
			namespace = c.Object.Key.Namespace
		}
		field := c.Field
		if c.Kind != ClaimObject {
			field += "/spec"
		}
		g.add(Edge{From: c.Object, To: key(input.String(ref, "apiGroup"), input.String(ref, "kind"), namespace, name), Relation: RelDataSource, Field: field + "/" + source, Via: c.Label})
		return
	}
}

func (g *Graph) workloadEdges(w *Workload) {
	o, ns := w.Object, w.Object.Key.Namespace
	for _, name := range []string{"serviceAccountName", "serviceAccount"} {
		if sa := input.String(w.Spec, name); sa != "" {
			g.add(Edge{From: o, To: key("", "ServiceAccount", ns, sa), Relation: RelServiceAccount, Field: w.Field + "/" + name})
			break
		}
	}
	if rc := input.String(w.Spec, "runtimeClassName"); rc != "" {
		g.add(Edge{From: o, To: key("node.k8s.io", "RuntimeClass", "", rc), Relation: RelRuntimeClass, Field: w.Field + "/runtimeClassName"})
	}
	if pc := input.String(w.Spec, "priorityClassName"); pc != "" {
		g.add(Edge{From: o, To: key("scheduling.k8s.io", "PriorityClass", "", pc), Relation: RelPriorityClass, Field: w.Field + "/priorityClassName"})
	}
	g.pullSecretEdges(o, ns, w.Spec, w.Field)
	for i, raw := range input.List(w.Spec, "resourceClaims") {
		for member, kind := range map[string]string{"resourceClaimName": "ResourceClaim", "resourceClaimTemplateName": "ResourceClaimTemplate"} {
			if name := input.String(raw, member); name != "" {
				g.add(Edge{From: o, To: key("resource.k8s.io", kind, ns, name), Relation: RelResourceClaim, Field: w.Field + "/resourceClaims/" + strconv.Itoa(i) + "/" + member})
			}
		}
	}
	for _, v := range w.Volumes() {
		g.volumeEdges(o, ns, v)
	}
	for _, c := range w.Containers {
		for i, raw := range input.List(c.Body, "envFrom") {
			at := c.Field + "/envFrom/" + strconv.Itoa(i)
			g.reference(o, ns, raw, "configMapRef", "name", "ConfigMap", RelConfigMap, at)
			g.reference(o, ns, raw, "secretRef", "name", "Secret", RelSecret, at)
		}
		for i, raw := range input.List(c.Body, "env") {
			from := input.Map(raw, "valueFrom")
			at := c.Field + "/env/" + strconv.Itoa(i) + "/valueFrom"
			g.reference(o, ns, from, "configMapKeyRef", "name", "ConfigMap", RelConfigMap, at)
			g.reference(o, ns, from, "secretKeyRef", "name", "Secret", RelSecret, at)
		}
	}
}

func (g *Graph) pullSecretEdges(o *input.Object, ns string, holder any, field string) {
	for i, raw := range input.List(holder, "imagePullSecrets") {
		if name := input.String(raw, "name"); name != "" {
			g.add(Edge{From: o, To: key("", "Secret", ns, name), Relation: RelPullSecret, Field: field + "/imagePullSecrets/" + strconv.Itoa(i) + "/name"})
		}
	}
}

func (g *Graph) reference(o *input.Object, ns string, holder any, member, nameKey, kind string, rel Relation, field string) {
	ref := input.Map(holder, member)
	name := input.String(ref, nameKey)
	if name == "" {
		return
	}
	optional, _ := input.Bool(ref, "optional")
	g.add(Edge{From: o, To: key("", kind, ns, name), Relation: rel, Field: field + "/" + member + "/" + nameKey, Optional: optional})
}

func (g *Graph) volumeEdges(o *input.Object, ns string, v Volume) {
	if name := input.String(v.Body, "persistentVolumeClaim", "claimName"); name != "" {
		g.add(Edge{From: o, To: key("", "PersistentVolumeClaim", ns, name), Relation: RelClaim, Field: v.Field + "/persistentVolumeClaim/claimName"})
	}
	g.reference(o, ns, v.Body, "configMap", "name", "ConfigMap", RelConfigMap, v.Field)
	g.reference(o, ns, v.Body, "secret", "secretName", "Secret", RelSecret, v.Field)
	g.reference(o, ns, v.Body, "azureFile", "secretName", "Secret", RelSecret, v.Field)
	g.reference(o, ns, input.Map(v.Body, "csi"), "nodePublishSecretRef", "name", "Secret", RelSecret, v.Field+"/csi")
	for _, source := range []string{"cephfs", "flexVolume", "iscsi", "rbd", "scaleIO", "storageos"} {
		g.reference(o, ns, input.Map(v.Body, source), "secretRef", "name", "Secret", RelSecret, v.Field+"/"+source)
	}
	for i, raw := range input.List(v.Body, "projected", "sources") {
		at := v.Field + "/projected/sources/" + strconv.Itoa(i)
		g.reference(o, ns, raw, "configMap", "name", "ConfigMap", RelConfigMap, at)
		g.reference(o, ns, raw, "secret", "name", "Secret", RelSecret, at)
	}
}

func (g *Graph) objectEdges(o *input.Object) {
	ns := o.Key.Namespace
	switch input.CanonicalGroup(o.Key.Group, o.Key.Kind) + "|" + o.Key.Kind {
	case "|ServiceAccount":
		g.pullSecretEdges(o, ns, o.Body, "")
	case "networking.k8s.io|Ingress":
		if class := input.String(o.Body, "spec", "ingressClassName"); class != "" {
			g.add(Edge{From: o, To: key("networking.k8s.io", "IngressClass", "", class), Relation: RelIngressClass, Field: "/spec/ingressClassName"})
		}
		for _, name := range []string{"defaultBackend", "backend"} {
			g.backendEdge(o, ns, input.Map(o.Body, "spec", name), "/spec/"+name)
		}
		for i, rule := range input.List(o.Body, "spec", "rules") {
			for j, p := range input.List(rule, "http", "paths") {
				g.backendEdge(o, ns, input.Map(p, "backend"), "/spec/rules/"+strconv.Itoa(i)+"/http/paths/"+strconv.Itoa(j)+"/backend")
			}
		}
		for i, tls := range input.List(o.Body, "spec", "tls") {
			if name := input.String(tls, "secretName"); name != "" {
				g.add(Edge{From: o, To: key("", "Secret", ns, name), Relation: RelSecret, Field: "/spec/tls/" + strconv.Itoa(i) + "/secretName"})
			}
		}
	case "apps|StatefulSet":
		if svc := input.String(o.Body, "spec", "serviceName"); svc != "" {
			g.add(Edge{From: o, To: key("", "Service", ns, svc), Relation: RelGoverning, Field: "/spec/serviceName"})
		}
	case "autoscaling|HorizontalPodAutoscaler":
		ref := input.Map(o.Body, "spec", "scaleTargetRef")
		if name := input.String(ref, "name"); name != "" {
			group, _, found := strings.Cut(input.String(ref, "apiVersion"), "/")
			if !found {
				group = ""
			}
			g.add(Edge{From: o, To: key(group, input.String(ref, "kind"), ns, name), Relation: RelScales, Field: "/spec/scaleTargetRef"})
		}
	case "storage.k8s.io|StorageClass":
		if driver := input.String(o.Body, "provisioner"); driver != "" {
			g.add(Edge{From: o, To: key("storage.k8s.io", "CSIDriver", "", driver), Relation: RelCSIDriver, Field: "/provisioner"})
		}
	case "resource.k8s.io|ResourceClaim":
		g.deviceEdges(o, input.Map(o.Body, "spec"), "/spec")
	case "resource.k8s.io|ResourceClaimTemplate":
		g.deviceEdges(o, input.Map(o.Body, "spec", "spec"), "/spec/spec")
	case "gateway.networking.k8s.io|Gateway":
		if class := input.String(o.Body, "spec", "gatewayClassName"); class != "" {
			g.add(Edge{From: o, To: key("gateway.networking.k8s.io", "GatewayClass", "", class), Relation: RelGatewayClass, Field: "/spec/gatewayClassName"})
		}
	case "snapshot.storage.k8s.io|VolumeSnapshot":
		if class := input.String(o.Body, "spec", "volumeSnapshotClassName"); class != "" {
			g.add(Edge{From: o, To: key("snapshot.storage.k8s.io", "VolumeSnapshotClass", "", class), Relation: RelSnapshotClass, Field: "/spec/volumeSnapshotClassName"})
		}
		if claim := input.String(o.Body, "spec", "source", "persistentVolumeClaimName"); claim != "" {
			g.add(Edge{From: o, To: key("", "PersistentVolumeClaim", ns, claim), Relation: RelSnapshotSource, Field: "/spec/source/persistentVolumeClaimName"})
		}
	}
	if o.Key.Group == "gateway.networking.k8s.io" && strings.HasSuffix(o.Key.Kind, "Route") {
		g.routeEdges(o, ns)
	}
}

func (g *Graph) deviceEdges(o *input.Object, spec any, field string) {
	add := func(request any, at string) {
		if class := input.String(request, "deviceClassName"); class != "" {
			g.add(Edge{From: o, To: key("resource.k8s.io", "DeviceClass", "", class), Relation: RelDeviceClass, Field: at + "/deviceClassName"})
		}
	}
	for i, request := range input.List(spec, "devices", "requests") {
		at := field + "/devices/requests/" + strconv.Itoa(i)
		add(request, at)
		add(input.Map(request, "exactly"), at+"/exactly")
		for j, option := range input.List(request, "firstAvailable") {
			add(option, at+"/firstAvailable/"+strconv.Itoa(j))
		}
	}
}

func (g *Graph) routeEdges(o *input.Object, ns string) {
	for i, ref := range input.List(o.Body, "spec", "parentRefs") {
		group, ok := input.StringOK(ref, "group")
		if !ok {
			group = "gateway.networking.k8s.io"
		}
		kind := input.String(ref, "kind")
		if kind == "" {
			kind = "Gateway"
		}
		namespace := input.String(ref, "namespace")
		if namespace == "" {
			namespace = ns
		}
		if name := input.String(ref, "name"); name != "" {
			g.add(Edge{From: o, To: key(group, kind, namespace, name), Relation: RelParentGateway, Field: "/spec/parentRefs/" + strconv.Itoa(i) + "/name", Ref: ref})
		}
	}
	for i, rule := range input.List(o.Body, "spec", "rules") {
		for j, ref := range input.List(rule, "backendRefs") {
			name := input.String(ref, "name")
			kind := input.String(ref, "kind")
			if name == "" || kind != "" && kind != "Service" || input.String(ref, "group") != "" {
				continue
			}
			namespace := input.String(ref, "namespace")
			if namespace == "" {
				namespace = ns
			}
			port, _ := input.Lookup(ref, "port")
			g.add(Edge{From: o, To: key("", "Service", namespace, name), Relation: RelBackend, Field: "/spec/rules/" + strconv.Itoa(i) + "/backendRefs/" + strconv.Itoa(j) + "/name", Port: port})
		}
	}
}

func (g *Graph) backendEdge(o *input.Object, ns string, backend map[string]any, field string) {
	if name := input.String(backend, "service", "name"); name != "" {
		port, ok := input.Lookup(backend, "service", "port", "number")
		if !ok {
			port, _ = input.Lookup(backend, "service", "port", "name")
		}
		g.add(Edge{From: o, To: key("", "Service", ns, name), Relation: RelBackend, Field: field + "/service/name", Port: port})
		return
	}
	if name := input.String(backend, "serviceName"); name != "" {
		port, _ := input.Lookup(backend, "servicePort")
		g.add(Edge{From: o, To: key("", "Service", ns, name), Relation: RelBackend, Field: field + "/serviceName", Port: port})
	}
}

func (g *Graph) ownerEdges(o *input.Object) {
	for i, raw := range input.List(o.Body, "metadata", "ownerReferences") {
		name, kind := input.String(raw, "name"), input.String(raw, "kind")
		if name == "" || kind == "" {
			continue
		}
		group, _, found := strings.Cut(input.String(raw, "apiVersion"), "/")
		if !found {
			group = ""
		}
		target := key(group, kind, o.Key.Namespace, name)
		if g.Find(target) == nil {
			target.Namespace = ""
			if g.Find(target) == nil {
				continue
			}
		}
		g.add(Edge{From: o, To: target, Relation: RelOwner, Field: "/metadata/ownerReferences/" + strconv.Itoa(i)})
	}
}

func (g *Graph) selectorEdges() {
	added := 0
	byLabel := map[string][]*Workload{}
	for _, w := range g.Workloads {
		for k, v := range w.Labels() {
			if s, ok := v.(string); ok {
				byLabel[w.Object.Key.Namespace+"\x00"+k+"\x00"+s] = append(byLabel[w.Object.Key.Namespace+"\x00"+k+"\x00"+s], w)
			}
		}
	}
	for _, o := range g.Objects {
		if o.Key.Group != "" || o.Key.Kind != "Service" {
			continue
		}
		selector := input.Map(o.Body, "spec", "selector")
		if len(selector) == 0 {
			continue
		}
		var candidates []*Workload
		first := true
		for k, v := range selector {
			s, _ := v.(string)
			matches := byLabel[o.Key.Namespace+"\x00"+k+"\x00"+s]
			if first || len(matches) < len(candidates) {
				candidates, first = matches, false
			}
		}
		for _, w := range candidates {
			if matchesAll(selector, w.Labels()) {
				if added == MaxSelectorEdges {
					g.SelectorsTruncated = true
					return
				}
				added++
				g.add(Edge{From: o, To: w.Object.Canonical().Unversioned(), Target: w.Object, Relation: RelSelects, Field: "/spec/selector", Confidence: ConfidenceHeuristic})
			}
		}
	}
}

func matchesAll(selector, labels map[string]any) bool {
	for k, v := range selector {
		if s, ok := v.(string); !ok || !input.SameString(labels[k], s) {
			return false
		}
	}
	return true
}

func upstream(rel Relation) bool {
	return rel != RelOwner && rel != RelSelects && rel != RelGoverning
}

func (g *Graph) Paths(o *input.Object, tail ...string) [][]string {
	type step struct {
		object *input.Object
		path   []string
	}
	own := append([]string{o.Key.String()}, tail...)
	var out [][]string
	queue := []step{{o, own}}
	visited := map[*input.Object]bool{o: true}
	for len(queue) > 0 && len(out) < maxPaths {
		cur := queue[0]
		queue = queue[1:]
		extended := false
		if len(cur.path) < maxPathDepth+len(tail) {
			for _, id := range g.incoming[cur.object] {
				e := g.Edges[id]
				if !upstream(e.Relation) || visited[e.From] {
					continue
				}
				visited[e.From] = true
				extended = true
				queue = append(queue, step{e.From, append([]string{e.From.Key.String()}, cur.path...)})
			}
		}
		if !extended {
			out = append(out, cur.path)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		return strings.Join(out[i], "\x00") < strings.Join(out[j], "\x00")
	})
	return out
}

func (g *Graph) Dependencies() []contract.DependencyEdge {
	out := make([]contract.DependencyEdge, 0, len(g.Edges))
	for _, e := range g.Edges {
		out = append(out, contract.DependencyEdge{
			From:       evidence.SafeText(e.From.Key.String()),
			To:         evidence.SafeText(e.To.String()),
			Relation:   string(e.Relation),
			Field:      evidence.SafeText(e.Field),
			Confidence: e.Confidence,
			Optional:   e.Optional,
			Resolution: e.Resolution(),
			EvidenceID: BundleEvidenceID,
		})
	}
	return out
}

const BundleEvidenceID = "ev-manifests"
