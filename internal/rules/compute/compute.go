package compute

import (
	"sort"
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	limitCapacity = "Free capacity, taints and scheduling were not evaluated."
	assignRef     = "https://kubernetes.io/docs/concepts/scheduling-eviction/assign-pod-node/"
)

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-COMP-001", Version: "2", Category: "compute", Priority: "P1",
			Title: "Named RuntimeClass exists on the target",
			Doc: rules.Doc{
				Problem:     "Pods that name a missing RuntimeClass are rejected at creation.",
				AppliesTo:   "Pod templates that set runtimeClassName.",
				Fields:      []string{"spec/runtimeClassName"},
				Evidence:    "Complete RuntimeClass inventory of the target.",
				Semantics:   "Passes when the class exists. Fails with a blocker when the class is confirmed absent. Unknown when the inventory is incomplete or the class is only planned. Fails with a warning when a planned class limits its Pods to nodes that do not exist.",
				Limitations: []string{"The handler has to be configured on the nodes, which is not checked.", "The scheduling constraints and overhead of an installed class are not collected."},
				Remediation: "Install the runtime and its class, or remove the requirement.",
				References:  []string{"https://kubernetes.io/docs/concepts/containers/runtime-class/"},
			},
			Evaluate: runtimeClass,
		},
		{
			ID: "KT-COMP-002", Version: "1", Category: "compute", Priority: "P1",
			Title: "Required operating system and architecture are available",
			Doc: rules.Doc{
				Problem:     "A workload pinned to one architecture stays Pending where no such node exists.",
				AppliesTo:   "Pod templates that restrict kubernetes.io/os or kubernetes.io/arch, or set spec.os.",
				Fields:      []string{"spec/nodeSelector", "spec/affinity/nodeAffinity", "spec/os/name"},
				Evidence:    "The optional aggregated set of node platforms.",
				Semantics:   "Passes when at least one observed node platform satisfies every constraint of the template together. Fails with a warning when no observed node does. It is not a blocker, because node pools can change. Unknown when node platforms were not collected.",
				Limitations: []string{"Image architecture is not inspected.", "Other node labels in the same affinity term are judged separately by KT-COMP-005."},
				Remediation: "Add matching nodes, or publish and select an image for the target architecture.",
				References:  []string{assignRef},
			},
			Evaluate: platforms,
		},
		{
			ID: "KT-COMP-003", Version: "2", Category: "compute", Priority: "P2",
			Title: "Extended device resources are available",
			Doc: rules.Doc{
				Problem:     "GPU and other device resources exist only where a device plugin advertises them.",
				AppliesTo:   "Containers that request a non-zero amount of a resource with a domain prefix, or huge pages.",
				Fields:      []string{"containers/*/resources/limits", "containers/*/resources/requests"},
				Evidence:    "The optional aggregated set of extended resource names, or a declaration.",
				Semantics:   "Passes when a node advertises the resource or it is declared available. Fails with a warning when complete evidence does not contain the resource. Unknown without hardware or plugin evidence, when a supplied DeviceClass provides the resource, or when a target from Kubernetes 1.36 serves DeviceClasses, because they can provide it and are not collected. Huge pages are always unknown unless declared.",
				Limitations: []string{"Quantity, model and driver version are not compared."},
				Remediation: "Install the device plugin and matching nodes, or change the request.",
				References:  []string{"https://kubernetes.io/docs/concepts/extend-kubernetes/compute-storage-net/device-plugins/"},
			},
			Evaluate: devices,
		},
		{
			ID: "KT-COMP-004", Version: "1", Category: "compute", Priority: "P2",
			Title: "Topology keys exist on the target nodes",
			Doc: rules.Doc{
				Problem:     "Spread constraints and affinity rules use node labels that a single-zone or self-hosted cluster often lacks.",
				AppliesTo:   "Topology spread constraints and required pod affinity terms.",
				Fields:      []string{"spec/topologySpreadConstraints/*/topologyKey", "spec/affinity/podAffinity", "spec/affinity/podAntiAffinity"},
				Evidence:    "The optional aggregated count of values for well-known topology labels.",
				Semantics:   "Passes when at least one node carries the label. Fails with a warning when a hard constraint uses a label that no node carries, and with information severity for a soft constraint. Unknown for labels outside the collected set.",
				Limitations: []string{"This is advisory and cannot predict placement."},
				Remediation: "Label the nodes, or relax the constraint for the target.",
				References:  []string{"https://kubernetes.io/docs/concepts/scheduling-eviction/topology-spread-constraints/"},
			},
			Evaluate: topology,
		},
		{
			ID: "KT-COMP-005", Version: "2", Category: "compute", Priority: "P1",
			Title: "Required node labels exist on the target",
			Doc: rules.Doc{
				Problem:     "A workload that selects a node pool, zone or instance type of the original platform stays Pending where no node has that label.",
				AppliesTo:   "Pod templates with a nodeSelector or required node affinity on labels other than operating system and architecture, on node fields, or with nodeName.",
				Fields:      []string{"spec/nodeSelector", "spec/affinity/nodeAffinity", "spec/nodeName"},
				Evidence:    "The optional node groups with platform, zone and region, and the count of values for well-known topology labels.",
				Semantics:   "Passes when an observed node group, or the counted labels and platforms, prove that one alternative can be met. Fails with a warning when no observed node group can meet any alternative. Unknown with a warning for labels outside the collected set, node names, and combinations that are not known to occur on one node.",
				Limitations: []string{"Only platform, zone and region values are collected, so a node pool name is never confirmed.", "Nodes that an autoscaler could add are not considered.", "Preferred node affinity is ignored."},
				Remediation: "Label matching nodes on the target, or change the constraint for the target.",
				References:  []string{assignRef},
			},
			Evaluate: labels,
		},
		{
			ID: "KT-COMP-006", Version: "1", Category: "compute", Priority: "P1",
			Title: "Workload tolerates the taints of suitable nodes",
			Doc: rules.Doc{
				Problem:     "Pods stay Pending when every node that fits them has a taint that they do not tolerate.",
				AppliesTo:   "Pod templates without nodeName, when node groups were collected.",
				Fields:      []string{"spec/tolerations"},
				Evidence:    "The optional node groups with their NoSchedule and NoExecute taints.",
				Semantics:   "Passes when an observed node group fits the node constraints and all of its taints are tolerated. Fails with a warning when no observed node group fits, or when every one that fits has a taint that is not tolerated. Unknown when the inventory is incomplete, or when a fitting group depends on a label that is not collected.",
				Limitations: []string{"Taints that Kubernetes sets for node conditions are ignored.", "Nodes that an autoscaler could add are not considered."},
				Remediation: "Add a toleration, or provide nodes without the taint.",
				References:  []string{"https://kubernetes.io/docs/concepts/scheduling-eviction/taint-and-toleration/"},
			},
			Evaluate: taints,
		},
		{
			ID: "KT-COMP-007", Version: "1", Category: "compute", Priority: "P1",
			Title: "Pod requests fit on a suitable node",
			Doc: rules.Doc{
				Problem:     "A Pod that asks for more CPU or memory than the largest node offers is never scheduled.",
				AppliesTo:   "Pod templates that state CPU or memory requests or limits, when node groups were collected.",
				Fields:      []string{"containers/*/resources"},
				Evidence:    "Allocatable CPU and memory of the optional node groups.",
				Semantics:   "Passes when one Pod fits on an empty observed node that meets the node constraints and tolerated taints. Fails with a warning when it fits on none. Unknown when the inventory is incomplete, a quantity cannot be read, or the only fitting group depends on a label that is not collected.",
				Limitations: []string{"Free capacity, replicas and DaemonSet overhead are not considered."},
				Remediation: "Lower the requests, or provide larger nodes.",
				References:  []string{"https://kubernetes.io/docs/concepts/configuration/manage-resources-containers/"},
			},
			Evaluate: sizes,
		},
		{
			ID: "KT-COMP-008", Version: "1", Category: "compute", Priority: "P1",
			Title: "Metrics API behind an autoscaler is served",
			Doc: rules.Doc{
				Problem:     "A HorizontalPodAutoscaler is accepted everywhere, and does nothing where its metrics API is missing.",
				AppliesTo:   "Metrics of HorizontalPodAutoscalers.",
				Fields:      []string{"/spec/metrics/*", "/spec/targetCPUUtilizationPercentage"},
				Evidence:    "API discovery of metrics.k8s.io, custom.metrics.k8s.io and external.metrics.k8s.io.",
				Semantics:   "Passes when the API group is served. Fails with a warning when discovery is complete and the group is absent. Unknown when discovery is incomplete, when the server behind a registered group did not answer, or when the supplied manifests register it.",
				Limitations: []string{"Whether one specific custom or external metric exists is not checked."},
				Remediation: "Install a metrics server or the matching adapter on the target.",
				References:  []string{"https://kubernetes.io/docs/tasks/run-application/horizontal-pod-autoscale/"},
			},
			Evaluate: metrics,
		},
	}
}

func runtimeClass(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, e := range ctx.Graph.Edges {
		if e.Relation != graph.RelRuntimeClass {
			continue
		}
		name := e.To.Name
		_, a := ctx.Target.RuntimeClass(name)
		var r rules.Result
		switch {
		case a.State == facts.Present:
			r = rules.Pass(e.From, e.Field, "RuntimeClass %q is present on the target.", name).Limit("Node constraints and tolerations of an installed class are not collected.")
		case e.Target != nil:
			r = rules.Planned(e.From, e.Field, "RuntimeClass %q is planned in the supplied manifests.", name)
			r.Remediation = "Apply the class first and confirm that nodes support its handler."
			r = classNodes(ctx, e, r)
		case a.State == facts.Absent:
			r = rules.Fail(rules.Blocker, e.From, e.Field, "RuntimeClass %q is not present on the target.", name)
			r.Remediation = "Install the runtime and its class, or remove the requirement."
		default:
			r = rules.Unknown(rules.Warning, e.From, e.Field, "Whether RuntimeClass %q exists on the target is unknown: %s.", name, a.Reason)
			r.Remediation = "Collect the RuntimeClass inventory."
		}
		r.Requirement = rules.Requirement("RuntimeClass", name)
		r.Paths = ctx.Graph.Paths(e.From, r.Requirement)
		out = append(out, r.With(a).Limit("Node support for the runtime handler was not checked."))
	}
	return out
}

func classNodes(ctx *rules.Context, e graph.Edge, r rules.Result) rules.Result {
	w := ctx.Graph.WorkloadOf(e.From)
	nodes, ok := groupsOf(ctx)
	if w == nil || !ok || !nodes.whole || len(input.Map(e.Target.Body, "scheduling", "nodeSelector")) == 0 {
		return r
	}
	with, without := FitNo, FitNo
	merged := withRuntimeClass(ctx, w)
	for _, g := range nodes.items {
		with, without = max(with, Selects(merged, g)), max(without, Selects(w, g))
	}
	switch with {
	case without:
	case FitNo:
		r = rules.Fail(rules.Warning, e.From, e.Field, "RuntimeClass %q in the supplied manifests limits its Pods to nodes with certain labels, and no observed node matches.", e.To.Name)
		r.Remediation = "Add matching nodes, or change the scheduling constraints of the class."
	default:
		r = rules.Unknown(rules.Warning, e.From, e.Field, "RuntimeClass %q in the supplied manifests limits its Pods to nodes with certain labels, and whether a target node has them is unknown.", e.To.Name)
		r.Missing = append(r.Missing, "node labels: only platform, zone and region values are collected")
		r.Remediation = "Confirm the node labels with the target operator."
	}
	return r
}

type selector struct {
	fields []string
	text   []string
	match  []func(contract.Platform) bool
}

func (s *selector) add(field, text string, match func(contract.Platform) bool) {
	s.fields, s.text, s.match = append(s.fields, field), append(s.text, text), append(s.match, match)
}

func (s *selector) allows(p contract.Platform) bool {
	for _, match := range s.match {
		if !match(p) {
			return false
		}
	}
	return true
}

func platformLabel(k string) string {
	switch k {
	case "kubernetes.io/os", "beta.kubernetes.io/os":
		return "os"
	case "kubernetes.io/arch", "beta.kubernetes.io/arch":
		return "arch"
	}
	return ""
}

func value(label string, p contract.Platform) string {
	if label == "os" {
		return p.OS
	}
	return p.Architecture
}

func selectorOf(w *graph.Workload) *selector {
	s := fixedPlatform(w)
	s.affinity(w)
	return s
}

func fixedPlatform(w *graph.Workload) *selector {
	s := &selector{}
	required := input.Map(w.Spec, "nodeSelector")
	keys := make([]string, 0, len(required))
	for k := range required {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		label := platformLabel(k)
		want, ok := required[k].(string)
		if label == "" || !ok {
			continue
		}
		s.add(w.Field+"/nodeSelector/"+input.Escape(k), want, func(p contract.Platform) bool { return value(label, p) == want })
	}
	if name := input.String(w.Spec, "os", "name"); name != "" {
		s.add(w.Field+"/os/name", name, func(p contract.Platform) bool { return p.OS == name })
	}
	return s
}

func platformTerm(raw any, field string) *selector {
	term := &selector{}
	for j, e := range input.List(raw, "matchExpressions") {
		label := platformLabel(input.String(e, "key"))
		if label == "" {
			continue
		}
		at := field + "/matchExpressions/" + strconv.Itoa(j)
		values := input.Strings(e, "values")
		text := strings.Join(values, " or ")
		switch input.String(e, "operator") {
		case "In":
			term.add(at, text, func(p contract.Platform) bool { return contains(values, value(label, p)) })
		case "NotIn":
			term.add(at, "not "+text, func(p contract.Platform) bool { return !contains(values, value(label, p)) })
		case "DoesNotExist":
			term.add(at, "no "+input.String(e, "key")+" label", func(contract.Platform) bool { return false })
		}
	}
	return term
}

type affinityTerm struct {
	raw   any
	field string
}

const affinityField = "/affinity/nodeAffinity/requiredDuringSchedulingIgnoredDuringExecution/nodeSelectorTerms"

func affinityTerms(w *graph.Workload) []affinityTerm {
	var out []affinityTerm
	for i, raw := range input.List(w.Spec, "affinity", "nodeAffinity", "requiredDuringSchedulingIgnoredDuringExecution", "nodeSelectorTerms") {
		if len(input.List(raw, "matchExpressions")) > 0 || len(input.List(raw, "matchFields")) > 0 {
			out = append(out, affinityTerm{raw: raw, field: w.Field + affinityField + "/" + strconv.Itoa(i)})
		}
	}
	return out
}

func (s *selector) affinity(w *graph.Workload) {
	var terms []*selector
	for _, t := range affinityTerms(w) {
		term := platformTerm(t.raw, t.field)
		if len(term.match) == 0 {
			return
		}
		terms = append(terms, term)
	}
	if len(terms) == 0 {
		return
	}
	at := w.Field + affinityField
	if len(terms) == 1 {
		at = common(terms[0].fields)
	}
	texts := make([]string, len(terms))
	for i, term := range terms {
		texts[i] = strings.Join(term.text, " and ")
	}
	s.add(at, strings.Join(texts, ", or "), func(p contract.Platform) bool {
		for _, term := range terms {
			if term.allows(p) {
				return true
			}
		}
		return false
	})
}

func common(fields []string) string {
	first := strings.Split(fields[0], "/")
	n := len(first)
	for _, f := range fields[1:] {
		parts := strings.Split(f, "/")
		i := 0
		for i < n && i < len(parts) && parts[i] == first[i] {
			i++
		}
		n = i
	}
	return strings.Join(first[:n], "/")
}

func contains(list []string, item string) bool {
	for _, s := range list {
		if s == item {
			return true
		}
	}
	return false
}

func platforms(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		s := selectorOf(w)
		if len(s.match) == 0 {
			continue
		}
		nodes, a := ctx.Target.Nodes()
		matched := false
		for _, p := range nodes.Platforms {
			matched = matched || s.allows(p)
		}
		field, wanted := common(s.fields), strings.Join(s.text, " and ")
		var r rules.Result
		switch {
		case a.State == facts.Present && matched:
			r = rules.Pass(w.Object, field, "At least one observed node platform satisfies the constraint %s.", wanted)
		case a.State == facts.Present && ctx.Target.CoverageOf(contract.SectionNodePlatforms).Conclusive():
			r = rules.Fail(rules.Warning, w.Object, field, "The workload requires %s, and no observed node matches.", wanted)
			r.Remediation = "Add matching nodes, or select an image and constraint for the target platform."
		default:
			if a.State == facts.Present {
				a.Missing, a.Reason = append(a.Missing, "nodePlatforms: partial"), "the node inventory is incomplete"
			}
			r = rules.Unknown(rules.Warning, w.Object, field, "The workload requires %s, and the node platforms of the target are unknown: %s.", wanted, a.Reason)
			r.Remediation = "Collect node platforms with --include-nodes, if the operator permits it."
		}
		r.Requirement = "node platform " + wanted
		r.Paths = ctx.Graph.Paths(w.Object, r.Requirement)
		out = append(out, r.With(a).Limit(limitCapacity))
	}
	return out
}

func none(quantity any) bool {
	switch q := quantity.(type) {
	case nil:
		return true
	case string:
		f, err := strconv.ParseFloat(q, 64)
		return err == nil && f == 0
	case int64:
		return q == 0
	case float64:
		return q == 0
	}
	return false
}

func extended(name string) bool {
	domain, _, ok := strings.Cut(name, "/")
	return ok && !strings.HasSuffix(domain, "kubernetes.io") || strings.HasPrefix(name, evidence.HugePages)
}

type deviceUse struct {
	container string
	name      string
	field     string
}

func deviceUses(w *graph.Workload) []deviceUse {
	var out []deviceUse
	for _, c := range w.Containers {
		fields := map[string]string{}
		for _, section := range []string{"requests", "limits"} {
			for name, quantity := range input.Map(c.Body, "resources", section) {
				if extended(name) && !none(quantity) {
					fields[name] = c.Field + "/resources/" + section + "/" + input.Escape(name)
				}
			}
		}
		names := make([]string, 0, len(fields))
		for name := range fields {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			out = append(out, deviceUse{container: c.Name, name: name, field: fields[name]})
		}
	}
	return out
}

const deviceGroup = "resource.k8s.io"

func suppliedDeviceClass(ctx *rules.Context, name string) bool {
	for _, o := range ctx.Graph.OfKind(deviceGroup, "DeviceClass") {
		if input.String(o.Body, "spec", "extendedResourceName") == name {
			return true
		}
	}
	return false
}

func deviceClassesPossible(ctx *rules.Context) bool {
	if len(ctx.Target.ServedVersions(deviceGroup, "DeviceClass")) == 0 {
		return false
	}
	_, minor, a := ctx.Target.ServerVersion()
	return a.State != facts.Present || minor >= 36
}

func UsesNodes(w *graph.Workload) bool {
	return len(selectorOf(w).match) > 0 || len(deviceUses(w)) > 0 || len(topologyUses(w)) > 0 || len(labelUses(w)) > 0
}

func devices(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		for _, use := range deviceUses(w) {
			a := ctx.Target.DeviceResource(use.name)
			var r rules.Result
			switch {
			case a.State == facts.Present:
				r = rules.Pass(w.Object, use.field, "Device resource %q is available on the target.", use.name)
			case suppliedDeviceClass(ctx, use.name):
				r = rules.Planned(w.Object, use.field, "Device resource %q is planned: a DeviceClass in the supplied manifests provides it, and no devices have been observed on the target.", use.name)
				r.Remediation = "Apply the DeviceClass and confirm that a driver publishes matching devices."
			case a.State == facts.Absent && deviceClassesPossible(ctx):
				r = rules.Unknown(rules.Warning, w.Object, use.field, "Container %q requests device resource %q. No observed node advertises it, but a DeviceClass on the target could provide it.", use.container, use.name)
				r.Missing = append(r.Missing, "deviceClasses: not collected")
				r.Remediation = "Check the DeviceClasses of the target for this extended resource name, or declare the device resource."
			case a.State == facts.Absent:
				r = rules.Fail(rules.Warning, w.Object, use.field, "Container %q requests device resource %q, and no observed node advertises it.", use.container, use.name)
				r.Remediation = "Install the device plugin and matching nodes, or change the request."
			default:
				r = rules.Unknown(rules.Warning, w.Object, use.field, "Container %q requests device resource %q, and its availability is unknown: %s.", use.container, use.name, a.Reason)
				r.Remediation = "Collect node resources with --include-nodes, or declare the device resource."
			}
			r.Requirement = "device resource " + use.name
			r.Paths = ctx.Graph.Paths(w.Object, r.Requirement)
			out = append(out, r.With(a).Limit("Quantity, model and driver version were not compared.", limitCapacity))
		}
	}
	return out
}

type topologyUse struct {
	field string
	key   string
	hard  bool
}

func topologyUses(w *graph.Workload) []topologyUse {
	var out []topologyUse
	for i, raw := range input.List(w.Spec, "topologySpreadConstraints") {
		out = append(out, topologyUse{
			field: w.Field + "/topologySpreadConstraints/" + strconv.Itoa(i) + "/topologyKey",
			key:   input.String(raw, "topologyKey"),
			hard:  input.String(raw, "whenUnsatisfiable") != "ScheduleAnyway",
		})
	}
	for _, kind := range []string{"podAffinity", "podAntiAffinity"} {
		for i, raw := range input.List(w.Spec, "affinity", kind, "requiredDuringSchedulingIgnoredDuringExecution") {
			out = append(out, topologyUse{
				field: w.Field + "/affinity/" + kind + "/requiredDuringSchedulingIgnoredDuringExecution/" + strconv.Itoa(i) + "/topologyKey",
				key:   input.String(raw, "topologyKey"),
				hard:  kind == "podAffinity",
			})
		}
	}
	return out
}

func topology(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, w := range ctx.Graph.Workloads {
		for _, use := range topologyUses(w) {
			if use.key == "" {
				continue
			}
			nodes, a := ctx.Target.Nodes()
			complete := ctx.Target.CoverageOf(contract.SectionNodePlatforms).Conclusive()
			count, collected := -1, evidence.CollectedTopologyKey(use.key)
			for _, t := range nodes.TopologyKeys {
				if t.Key == use.key {
					count = t.DistinctValues
				}
			}
			severity := rules.Information
			if use.hard {
				severity = rules.Warning
			}
			var r rules.Result
			switch {
			case a.State == facts.Present && count > 0:
				r = rules.Pass(w.Object, use.field, "Topology key %q is present on observed nodes with %d distinct values.", use.key, count)
			case a.State == facts.Present && complete && collected:
				r = rules.Fail(severity, w.Object, use.field, "Topology key %q is not present on any observed node.", use.key)
				r.Remediation = "Label the nodes, or relax the constraint for the target."
			default:
				if a.State == facts.Present {
					a.Missing, a.Reason = append(a.Missing, "topology key: outside the collected set"), "the label is outside the collected set"
				}
				r = rules.Unknown(rules.Information, w.Object, use.field, "Whether target nodes carry topology key %q is unknown: %s.", use.key, a.Reason)
				r.Remediation = "Confirm the node labels with the target operator."
			}
			r.Requirement = "topology key " + use.key
			r.Paths = ctx.Graph.Paths(w.Object, r.Requirement)
			out = append(out, r.With(a).Limit(limitCapacity))
		}
	}
	return out
}
