package compute

import (
	"math"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type Fit int

const (
	FitNo Fit = iota
	FitMaybe
	FitYes
)

func both(a, b Fit) Fit { return min(a, b) }

func groupLabel(g contract.NodeGroup, key string) (value string, present, known bool) {
	switch key {
	case "kubernetes.io/os", "beta.kubernetes.io/os":
		return g.OS, true, true
	case "kubernetes.io/arch", "beta.kubernetes.io/arch":
		return g.Architecture, true, true
	case evidence.LabelZone:
		return g.Zone, g.Zone != "", true
	case evidence.LabelRegion:
		return g.Region, g.Region != "", true
	}
	return "", false, false
}

func MatchExpression(g contract.NodeGroup, key, operator string, values []string) Fit {
	value, present, known := groupLabel(g, key)
	if !known {
		return FitMaybe
	}
	matched := false
	switch operator {
	case "In":
		matched = present && contains(values, value)
	case "NotIn":
		matched = !present || !contains(values, value)
	case "Exists":
		matched = present
	case "DoesNotExist":
		matched = !present
	default:
		return FitMaybe
	}
	if matched {
		return FitYes
	}
	return FitNo
}

func MatchTerm(g contract.NodeGroup, term any) Fit {
	fit := FitYes
	for _, e := range input.List(term, "matchExpressions") {
		fit = both(fit, MatchExpression(g, input.String(e, "key"), input.String(e, "operator"), input.Strings(e, "values")))
	}
	if len(input.List(term, "matchFields")) > 0 {
		fit = both(fit, FitMaybe)
	}
	return fit
}

func MatchTerms(g contract.NodeGroup, terms []any) Fit {
	fit := FitNo
	for _, term := range terms {
		if len(input.List(term, "matchExpressions")) == 0 && len(input.List(term, "matchFields")) == 0 {
			continue
		}
		fit = max(fit, MatchTerm(g, term))
	}
	return fit
}

func Selects(w *graph.Workload, g contract.NodeGroup) Fit {
	fit := FitYes
	for k, v := range input.Map(w.Spec, "nodeSelector") {
		s, _ := v.(string)
		fit = both(fit, MatchExpression(g, k, "In", []string{s}))
	}
	if name := input.String(w.Spec, "os", "name"); name != "" && name != g.OS {
		return FitNo
	}
	if terms := input.List(w.Spec, "affinity", "nodeAffinity", "requiredDuringSchedulingIgnoredDuringExecution", "nodeSelectorTerms"); len(terms) > 0 {
		fit = both(fit, MatchTerms(g, terms))
	}
	return fit
}

func tolerates(toleration any, t contract.Taint) bool {
	if effect := input.String(toleration, "effect"); effect != "" && effect != t.Effect {
		return false
	}
	key, operator := input.String(toleration, "key"), input.String(toleration, "operator")
	if key == "" {
		return operator == "Exists"
	}
	if key != t.Key {
		return false
	}
	if operator == "Exists" {
		return true
	}
	return (operator == "" || operator == "Equal") && input.String(toleration, "value") == t.Value
}

func numericToleration(tolerations []any, t contract.Taint) bool {
	for _, raw := range tolerations {
		operator := input.String(raw, "operator")
		if (operator == "Gt" || operator == "Lt") && input.String(raw, "key") == t.Key {
			return true
		}
	}
	return false
}

func blockingTaints(w *graph.Workload, g contract.NodeGroup) (blocking []string, uncertain bool) {
	tolerations := input.List(w.Spec, "tolerations")
	for _, t := range g.Taints {
		tolerated := false
		for _, raw := range tolerations {
			tolerated = tolerated || tolerates(raw, t)
		}
		if tolerated {
			continue
		}
		uncertain = uncertain || numericToleration(tolerations, t)
		text := t.Key
		if t.Value != "" {
			text += "=" + t.Value
		}
		blocking = append(blocking, text+":"+t.Effect)
	}
	return blocking, uncertain
}

type demand struct {
	cpuMillis int64
	memory    int64
	stated    bool
	broken    bool
}

func amount(v any) (resource.Quantity, bool) {
	var text string
	switch q := v.(type) {
	case nil:
		return resource.Quantity{}, true
	case string:
		text = q
	case int64:
		text = strconv.FormatInt(q, 10)
	case float64:
		text = strconv.FormatFloat(q, 'f', -1, 64)
	default:
		return resource.Quantity{}, false
	}
	parsed, err := resource.ParseQuantity(strings.TrimSpace(text))
	return parsed, err == nil && parsed.Sign() >= 0
}

func requested(holder any) demand {
	var d demand
	pick := func(name string) (resource.Quantity, bool) {
		for _, section := range []string{"requests", "limits"} {
			if v, ok := input.Lookup(holder, "resources", section, name); ok {
				q, valid := amount(v)
				d.stated = true
				d.broken = d.broken || !valid
				return q, valid
			}
		}
		return resource.Quantity{}, false
	}
	if q, ok := pick("cpu"); ok {
		d.cpuMillis = q.MilliValue()
	}
	if q, ok := pick("memory"); ok {
		d.memory = q.Value()
	}
	return d
}

func sum(a, b int64) int64 {
	if a > math.MaxInt64-b {
		return math.MaxInt64
	}
	return a + b
}

func (d *demand) plus(o demand) {
	d.cpuMillis = sum(d.cpuMillis, o.cpuMillis)
	d.memory = sum(d.memory, o.memory)
	d.stated = d.stated || o.stated
	d.broken = d.broken || o.broken
}

func (d *demand) atLeast(o demand) {
	d.cpuMillis = max(d.cpuMillis, o.cpuMillis)
	d.memory = max(d.memory, o.memory)
	d.stated = d.stated || o.stated
	d.broken = d.broken || o.broken
}

func (d *demand) atPodLevel(spec map[string]any) {
	pod := requested(map[string]any{"resources": input.Map(spec, "resources")})
	if !pod.stated {
		return
	}
	if _, ok := input.Lookup(spec, "resources", "requests", "cpu"); !ok && d.cpuMillis > 0 {
		pod.cpuMillis = 0
	}
	if _, ok := input.Lookup(spec, "resources", "requests", "memory"); !ok && d.memory > 0 {
		pod.memory = 0
	}
	d.atLeast(pod)
}

func withRuntimeClass(ctx *rules.Context, w *graph.Workload) *graph.Workload {
	name := input.String(w.Spec, "runtimeClassName")
	if name == "" {
		return w
	}
	class := ctx.Graph.Find(contract.ResourceKey{Group: "node.k8s.io", Kind: "RuntimeClass", Name: name})
	if class == nil {
		return w
	}
	spec := make(map[string]any, len(w.Spec)+3)
	for k, v := range w.Spec {
		spec[k] = v
	}
	if selector := input.Map(class.Body, "scheduling", "nodeSelector"); len(selector) > 0 {
		merged := make(map[string]any, len(selector))
		for k, v := range input.Map(w.Spec, "nodeSelector") {
			merged[k] = v
		}
		for k, v := range selector {
			merged[k] = v
		}
		spec["nodeSelector"] = merged
	}
	if more := input.List(class.Body, "scheduling", "tolerations"); len(more) > 0 {
		spec["tolerations"] = append(append([]any{}, input.List(w.Spec, "tolerations")...), more...)
	}
	if overhead := input.Map(class.Body, "overhead", "podFixed"); len(overhead) > 0 && len(input.Map(w.Spec, "overhead")) == 0 {
		spec["overhead"] = overhead
	}
	out := *w
	out.Spec = spec
	return &out
}

func demandOf(w *graph.Workload) demand {
	var running, sidecars, starting demand
	for _, c := range w.Containers {
		r := requested(c.Body)
		switch {
		case c.Kind == "containers":
			running.plus(r)
		case c.Kind == "initContainers" && input.String(c.Body, "restartPolicy") == "Always":
			sidecars.plus(r)
			starting.atLeast(sidecars)
		case c.Kind == "initContainers":
			step := sidecars
			step.plus(r)
			starting.atLeast(step)
		}
	}
	running.plus(sidecars)
	running.atLeast(starting)
	running.atPodLevel(w.Spec)
	overhead := requested(map[string]any{"resources": map[string]any{"requests": input.Map(w.Spec, "overhead")}})
	running.plus(overhead)
	return running
}

func mebibytes(n int64) int64 { return sum(n, 1<<20-1) >> 20 }

func (d demand) fits(g contract.NodeGroup) bool {
	return d.cpuMillis <= g.CPUMillis && mebibytes(d.memory) <= g.MemoryMiB+1
}
