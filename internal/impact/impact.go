package impact

import (
	"fmt"
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/controllers"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules/external"
	"github.com/naman9271/kubetraverse/internal/rules/identity"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	Confirmed = "confirmed"
	Inferred  = "inferred"
	Optional  = "optional"
	Potential = "potential"

	MaxAffected = 1000
	MaxRanked   = 200
	maxCycles   = 50
)

type link struct {
	from, to  int
	relation  string
	field     string
	certainty string
}

type Graph struct {
	nodes  []contract.GraphNode
	index  map[string]int
	links  []link
	in     [][]int
	out    [][]int
	digest string
	target string
}

func ref(k contract.ResourceKey) string {
	k = k.Unversioned()
	return evidence.SafeText(k.String())
}

func (g *Graph) node(id, kind string, supplied, workload bool) int {
	if i, ok := g.index[id]; ok {
		g.nodes[i].Supplied = g.nodes[i].Supplied || supplied
		g.nodes[i].Workload = g.nodes[i].Workload || workload
		return i
	}
	g.index[id] = len(g.nodes)
	g.nodes = append(g.nodes, contract.GraphNode{ID: id, Kind: kind, Supplied: supplied, Workload: workload})
	return len(g.nodes) - 1
}

func (g *Graph) link(from, to int, relation, field, certainty string) {
	if from != to {
		g.links = append(g.links, link{from, to, relation, evidence.SafeText(field), certainty})
	}
}

func Build(source *graph.Graph, target *facts.Target, digest string) *Graph {
	g := &Graph{index: map[string]int{}, digest: digest}
	if target != nil {
		g.target = target.ID()
	}
	names := map[*input.Object]string{}
	taken := map[string]bool{}
	for _, o := range source.Objects {
		id := ref(o.Canonical())
		if taken[id] && o.Key.Group != "" {
			id += " (" + evidence.SafeText(o.Canonical().Group) + ")"
		}
		taken[id] = true
		names[o] = id
		g.node(id, o.Key.Kind, true, source.WorkloadOf(o) != nil)
	}
	object := func(o *input.Object) int { return g.index[names[o]] }
	for _, e := range source.Edges {
		if e.Relation == graph.RelOwner || e.Relation == graph.RelCustomAPI {
			continue
		}
		var to int
		if e.Target != nil {
			to = object(e.Target)
		} else {
			to = g.node(ref(e.To), e.To.Kind, false, false)
		}
		certainty := Confirmed
		switch {
		case e.Optional:
			certainty = Optional
		case e.Confidence == graph.ConfidenceHeuristic || e.Relation == graph.RelGoverning:
			certainty = Inferred
		}
		from := object(e.From)
		if e.Relation == graph.RelScales {
			from, to = to, from
			certainty = Inferred
		}
		g.link(from, to, string(e.Relation), e.Field, certainty)
		if producer := source.Producer(e.To); producer != nil && e.Target == nil {
			g.link(to, object(producer), string(graph.RelProducer), "", Confirmed)
		}
	}
	for _, o := range source.Objects {
		g.external(source, o, object(o))
	}
	g.capabilities(source, target)
	g.finish()
	return g
}

func (g *Graph) external(source *graph.Graph, o *input.Object, id int) {
	w := source.WorkloadOf(o)
	var meta map[string]any
	field := ""
	if w != nil {
		meta, field = w.Meta, w.MetaField
		for _, c := range w.Containers {
			if image := input.String(c.Body, "image"); image != "" {
				g.link(id, g.node("ImageRegistry/"+evidence.SafeText(external.Registry(image)), "ImageRegistry", false, false), "pulls-from", c.Field+"/image", Confirmed)
			}
		}
		for _, v := range w.Volumes() {
			if d := input.String(v.Body, "csi", "driver"); d != "" {
				g.link(id, g.node("CSIDriver/"+evidence.SafeText(d), "CSIDriver", false, false), "mounts-with", v.Field+"/csi/driver", Confirmed)
			}
		}
	}
	for _, u := range identity.Integrations(o, meta, field) {
		g.link(id, g.node("Identity/"+evidence.SafeText(u.Provider), "Identity", false, false), "authenticates-with", u.Field, Confirmed)
	}
	switch {
	case o.Key.Kind == "StorageClass" && o.Key.Group == "storage.k8s.io":
		g.driver(id, input.String(o.Body, "provisioner"), "/provisioner", Confirmed)
	case o.Key.Kind == "PersistentVolume" && o.Key.Group == "":
		g.driver(id, input.String(o.Body, "spec", "csi", "driver"), "/spec/csi/driver", Confirmed)
	case o.Key.Kind == "VolumeSnapshotClass":
		g.driver(id, input.String(o.Body, "driver"), "/driver", Confirmed)
	case o.Key.Kind == "IngressClass" && o.Key.Group == "networking.k8s.io":
		g.controller(id, input.String(o.Body, "spec", "controller"), "/spec/controller", Confirmed)
	case o.Key.Kind == "GatewayClass":
		g.controller(id, input.String(o.Body, "spec", "controllerName"), "/spec/controllerName", Confirmed)
	}
	if !evidence.BuiltinGroup(o.Key.Group) && o.Key.Group != "gateway.networking.k8s.io" {
		api := g.node("API/"+evidence.SafeText(o.Key.Group+"/"+o.Key.Kind), "API", false, false)
		g.link(id, api, "requires-api", "/apiVersion", Confirmed)
		if k, ok := controllers.ByAPI(o.Key.Group, o.Key.Kind); ok {
			g.link(api, g.node("Controller/"+k.Name, "Controller", false, false), "served-by", "", Inferred)
		}
	}
}

func (g *Graph) driver(from int, name, field, certainty string) {
	if name == "" || name == "kubernetes.io/no-provisioner" {
		return
	}
	d := g.node("CSIDriver/"+evidence.SafeText(name), "CSIDriver", false, false)
	g.link(from, d, "provisioned-by", field, certainty)
	if k, ok := controllers.ByImplementation(name); ok {
		g.link(d, g.node("Controller/"+k.Name, "Controller", false, false), "implemented-by", "", Inferred)
	}
}

func (g *Graph) controller(from int, name, field, certainty string) {
	if name == "" {
		return
	}
	id := "Controller/" + evidence.SafeText(name)
	if k, ok := controllers.ByImplementation(name); ok {
		id = "Controller/" + k.Name
	}
	g.link(from, g.node(id, "Controller", false, false), "implemented-by", field, certainty)
}

func (g *Graph) capabilities(source *graph.Graph, t *facts.Target) {
	if t == nil {
		return
	}
	seen := map[string]bool{}
	for _, e := range source.Edges {
		id := ref(e.To)
		if e.Target != nil || seen[id] {
			continue
		}
		seen[id] = true
		i := g.index[id]
		switch e.Relation {
		case graph.RelStorageClass:
			if c, a := t.StorageClass(e.To.Name); c != nil && a.State == facts.Present {
				g.driver(i, c.Provisioner, "", Inferred)
			}
		case graph.RelIngressClass:
			if c, a := t.IngressClass(e.To.Name); c != nil && a.State == facts.Present {
				g.controller(i, c.Controller, "", Inferred)
			}
		case graph.RelGatewayClass:
			if c, a := t.GatewayClass(e.To.Name); c != nil && a.State == facts.Present {
				g.controller(i, c.Controller, "", Inferred)
			}
		}
	}
}

func (g *Graph) finish() {
	order := make([]int, len(g.nodes))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(a, b int) bool { return g.nodes[order[a]].ID < g.nodes[order[b]].ID })
	place := make([]int, len(order))
	nodes := make([]contract.GraphNode, len(order))
	for to, from := range order {
		place[from], nodes[to] = to, g.nodes[from]
		g.index[nodes[to].ID] = to
	}
	g.nodes = nodes
	for i := range g.links {
		g.links[i].from, g.links[i].to = place[g.links[i].from], place[g.links[i].to]
	}
	sort.SliceStable(g.links, func(i, j int) bool {
		a, b := g.links[i], g.links[j]
		if a.from != b.from {
			return a.from < b.from
		}
		if a.to != b.to {
			return a.to < b.to
		}
		if a.relation != b.relation {
			return a.relation < b.relation
		}
		return a.field < b.field
	})
	g.in, g.out = make([][]int, len(nodes)), make([][]int, len(nodes))
	for i, l := range g.links {
		g.out[l.from] = append(g.out[l.from], i)
		g.in[l.to] = append(g.in[l.to], i)
	}
}

type reach struct {
	node   int
	next   int
	direct bool
	sure   bool
}

type walker struct {
	mark  []int
	place []int
	epoch int
}

func (g *Graph) reach(start int, w *walker) []reach {
	if w.mark == nil {
		w.mark, w.place = make([]int, len(g.nodes)), make([]int, len(g.nodes))
	}
	w.epoch++
	w.mark[start] = w.epoch
	found := []reach{{node: start, next: -1, sure: true}}
	w.place[start] = 0
	visit := func(sure bool, from int) {
		for i := from; i < len(found); i++ {
			for _, id := range g.in[found[i].node] {
				l := g.links[id]
				if w.mark[l.from] == w.epoch || sure && l.certainty != Confirmed {
					continue
				}
				w.mark[l.from], w.place[l.from] = w.epoch, len(found)
				found = append(found, reach{node: l.from, next: i, direct: found[i].node == start, sure: sure})
			}
		}
	}
	visit(true, 0)
	visit(false, 0)
	return found[1:]
}

func (g *Graph) path(start int, all []reach, r reach) []string {
	out := []string{g.nodes[r.node].ID}
	for r.next > 0 {
		r = all[r.next-1]
		out = append(out, g.nodes[r.node].ID)
	}
	return append(out, g.nodes[start].ID)
}

func (g *Graph) impact(start int, w *walker, detailed bool) contract.DependencyImpact {
	n := g.nodes[start]
	d := contract.DependencyImpact{Dependency: n.ID, Kind: n.Kind, Supplied: n.Supplied}
	all := g.reach(start, w)
	for _, r := range all {
		if g.nodes[r.node].Workload {
			d.Workloads++
		}
		certainty := Potential
		if r.sure {
			certainty = Confirmed
			d.Confirmed++
		} else {
			d.Potential++
		}
		if !detailed {
			continue
		}
		if len(d.Affected) == MaxAffected {
			d.Omitted++
			continue
		}
		d.Affected = append(d.Affected, contract.AffectedResource{Resource: g.nodes[r.node].ID, Workload: g.nodes[r.node].Workload, Direct: r.direct, Certainty: certainty, Path: g.path(start, all, r)})
	}
	if detailed {
		sort.SliceStable(d.Affected, func(i, j int) bool {
			a, b := d.Affected[i], d.Affected[j]
			if a.Certainty != b.Certainty {
				return a.Certainty == Confirmed
			}
			if a.Direct != b.Direct {
				return a.Direct
			}
			return a.Resource < b.Resource
		})
		for _, id := range g.out[start] {
			d.DependsOn = append(d.DependsOn, g.nodes[g.links[id].to].ID)
		}
	}
	return d
}

func parse(query string) (kind, name string, err error) {
	kind, name, ok := strings.Cut(query, "/")
	if !ok || kind == "" || name == "" {
		return "", "", fmt.Errorf("the dependency must have the form KIND/NAME or KIND/NAMESPACE/NAME, for example storageclass/gp2")
	}
	return strings.ToLower(kind), name, nil
}

var kindAliases = map[string]string{
	"sc": "storageclass", "pvc": "persistentvolumeclaim", "pv": "persistentvolume", "cm": "configmap", "svc": "service", "sa": "serviceaccount", "ing": "ingress", "ns": "namespace",
	"driver": "csidriver", "operator": "controller", "crd": "api", "registry": "imageregistry", "deploy": "deployment", "sts": "statefulset", "ds": "daemonset",
}

func (g *Graph) Find(query string) ([]int, error) {
	kind, name, err := parse(query)
	if err != nil {
		return nil, err
	}
	if full, ok := kindAliases[kind]; ok {
		kind = full
	}
	var out []int
	for i, n := range g.nodes {
		if strings.ToLower(n.Kind) != kind {
			continue
		}
		_, rest, _ := strings.Cut(n.ID, "/")
		rest, _, _ = strings.Cut(rest, " (")
		if rest == name || strings.HasSuffix(rest, "/"+name) && !strings.Contains(name, "/") && kind != "imageregistry" || kind == "api" && strings.HasPrefix(rest, name+"/") {
			out = append(out, i)
		}
	}
	return out, nil
}

func limitations() []string {
	return []string{
		"Only relations that the supplied manifests state are followed. Calls between applications at run time are not visible.",
		"Confirmed means that every step is stated in a manifest and required. Potential means that a step is optional, inferred or matched by labels.",
	}
}

func (g *Graph) report() *contract.ImpactReport {
	r := &contract.ImpactReport{SchemaVersion: contract.SchemaVersion, Kind: contract.KindImpact, Tool: version.Tool(), InputDigest: g.digest, TargetProfile: g.target, Dependencies: []contract.DependencyImpact{}, Limitations: limitations()}
	for _, n := range g.nodes {
		if n.Workload {
			r.TotalWorkloads++
		}
	}
	return r
}

func (g *Graph) Impact(query string) (*contract.ImpactReport, error) {
	hits, err := g.Find(query)
	if err != nil {
		return nil, err
	}
	if len(hits) == 0 {
		return nil, fmt.Errorf("nothing in the input depends on %s", evidence.SafeText(query))
	}
	r := g.report()
	var w walker
	for _, i := range hits {
		r.Dependencies = append(r.Dependencies, g.impact(i, &w, true))
	}
	if len(hits) > 1 {
		r.Limitations = append(r.Limitations, "The name matches more than one dependency. State the namespace to select one.")
	}
	return r, nil
}

func (g *Graph) Ranking() *contract.ImpactReport {
	r := g.report()
	var w walker
	for i, n := range g.nodes {
		if n.Supplied || len(g.in[i]) == 0 {
			continue
		}
		if d := g.impact(i, &w, false); d.Confirmed+d.Potential > 0 {
			r.Dependencies = append(r.Dependencies, d)
		}
	}
	sort.SliceStable(r.Dependencies, func(i, j int) bool {
		a, b := r.Dependencies[i], r.Dependencies[j]
		if a.Workloads != b.Workloads {
			return a.Workloads > b.Workloads
		}
		if a.Confirmed != b.Confirmed {
			return a.Confirmed > b.Confirmed
		}
		return a.Dependency < b.Dependency
	})
	if len(r.Dependencies) > MaxRanked {
		r.Limitations = append(r.Limitations, fmt.Sprintf("Only the %d dependencies with the most workloads are listed, of %d.", MaxRanked, len(r.Dependencies)))
		r.Dependencies = r.Dependencies[:MaxRanked]
	}
	return r
}

func (g *Graph) Export() *contract.DependencyGraph {
	out := &contract.DependencyGraph{SchemaVersion: contract.SchemaVersion, Kind: contract.KindGraph, Tool: version.Tool(), InputDigest: g.digest, TargetProfile: g.target, Nodes: g.nodes, Edges: make([]contract.GraphLink, 0, len(g.links)), Cycles: g.cycles(), Limitations: limitations()[:1]}
	for _, l := range g.links {
		out.Edges = append(out.Edges, contract.GraphLink{From: g.nodes[l.from].ID, To: g.nodes[l.to].ID, Relation: l.relation, Field: l.field, Certainty: l.certainty})
	}
	return out
}

func (g *Graph) cycles() [][]string {
	out := [][]string{}
	n := len(g.nodes)
	order, low, on := make([]int, n), make([]int, n), make([]bool, n)
	counter := 0
	var stack []int
	type frame struct{ node, edge int }
	for root := range n {
		if order[root] != 0 {
			continue
		}
		counter++
		order[root], low[root], on[root] = counter, counter, true
		stack = append(stack, root)
		frames := []frame{{root, 0}}
		for len(frames) > 0 {
			f := &frames[len(frames)-1]
			if f.edge < len(g.out[f.node]) {
				to := g.links[g.out[f.node][f.edge]].to
				f.edge++
				if order[to] == 0 {
					counter++
					order[to], low[to], on[to] = counter, counter, true
					stack = append(stack, to)
					frames = append(frames, frame{to, 0})
				} else if on[to] {
					low[f.node] = min(low[f.node], order[to])
				}
				continue
			}
			node := f.node
			frames = frames[:len(frames)-1]
			if len(frames) > 0 {
				parent := frames[len(frames)-1].node
				low[parent] = min(low[parent], low[node])
			}
			if low[node] != order[node] {
				continue
			}
			var members []string
			for {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				on[top] = false
				members = append(members, g.nodes[top].ID)
				if top == node {
					break
				}
			}
			if len(members) > 1 && len(out) < maxCycles {
				sort.Strings(members)
				out = append(out, members)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i][0] < out[j][0] })
	return out
}

func quote(s string) string {
	return "\"" + strings.NewReplacer("\\", "\\\\", "\"", "\\\"", "\n", " ").Replace(s) + "\""
}

func DOT(d *contract.DependencyGraph) []byte {
	var b strings.Builder
	b.WriteString("digraph kubetraverse {\n  rankdir=LR;\n  node [shape=box, fontname=\"sans-serif\"];\n")
	for _, n := range d.Nodes {
		style := "dashed"
		if n.Supplied {
			style = "solid"
		}
		if n.Workload {
			style = "bold"
		}
		fmt.Fprintf(&b, "  %s [style=%s];\n", quote(n.ID), style)
	}
	for _, e := range d.Edges {
		style := "solid"
		if e.Certainty != Confirmed {
			style = "dotted"
		}
		fmt.Fprintf(&b, "  %s -> %s [label=%s, style=%s];\n", quote(e.From), quote(e.To), quote(e.Relation), style)
	}
	b.WriteString("}\n")
	return []byte(b.String())
}
