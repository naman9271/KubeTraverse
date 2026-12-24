package graph

import (
	"strconv"

	"github.com/naman9271/kubetraverse/internal/input"
)

type Workload struct {
	Object     *input.Object
	Meta       map[string]any
	MetaField  string
	Spec       map[string]any
	Field      string
	Containers []Container
}

type Container struct {
	Name  string
	Kind  string
	Field string
	Body  map[string]any
}

var templatePaths = map[string][]string{
	"|Pod":                   {},
	"|ReplicationController": {"spec", "template"},
	"apps|Deployment":        {"spec", "template"},
	"apps|StatefulSet":       {"spec", "template"},
	"apps|DaemonSet":         {"spec", "template"},
	"apps|ReplicaSet":        {"spec", "template"},
	"batch|Job":              {"spec", "template"},
	"batch|CronJob":          {"spec", "jobTemplate", "spec", "template"},
}

func IsWorkload(o *input.Object) bool {
	_, ok := templatePaths[workloadKey(o)]
	return ok
}

func workloadKey(o *input.Object) string {
	return input.CanonicalGroup(o.Key.Group, o.Key.Kind) + "|" + o.Key.Kind
}

func WorkloadOf(o *input.Object) (*Workload, bool) {
	path, ok := templatePaths[workloadKey(o)]
	if !ok {
		return nil, false
	}
	template := o.Body
	field := ""
	if len(path) > 0 {
		template = input.Map(o.Body, path...)
		for _, p := range path {
			field += "/" + p
		}
	}
	spec := input.Map(template, "spec")
	if spec == nil {
		return nil, false
	}
	w := &Workload{Object: o, Meta: input.Map(template, "metadata"), MetaField: field + "/metadata", Spec: spec, Field: field + "/spec"}
	for _, kind := range []string{"initContainers", "containers", "ephemeralContainers"} {
		for i, raw := range input.List(spec, kind) {
			body, ok := raw.(map[string]any)
			if !ok {
				continue
			}
			w.Containers = append(w.Containers, Container{
				Name:  input.String(body, "name"),
				Kind:  kind,
				Field: w.Field + "/" + kind + "/" + strconv.Itoa(i),
				Body:  body,
			})
		}
	}
	return w, true
}

func (w *Workload) Labels() map[string]any {
	return input.Map(w.Meta, "labels")
}

func (w *Workload) Volumes() []Volume {
	replaced := map[string]bool{}
	if w.Object.Key.Kind == "StatefulSet" {
		for _, raw := range input.List(w.Object.Body, "spec", "volumeClaimTemplates") {
			replaced[input.String(raw, "metadata", "name")] = true
		}
	}
	var out []Volume
	for i, raw := range input.List(w.Spec, "volumes") {
		if body, ok := raw.(map[string]any); ok && !replaced[input.String(body, "name")] {
			out = append(out, Volume{Name: input.String(body, "name"), Field: w.Field + "/volumes/" + strconv.Itoa(i), Body: body})
		}
	}
	return out
}

type Volume struct {
	Name  string
	Field string
	Body  map[string]any
}
