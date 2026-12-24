package discovery

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const maxNodeGroups = 256

func cleanSet(in map[string]bool) []string {
	out := make([]string, 0, len(in))
	for s := range in {
		out = append(out, clean(s))
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

func quantity(v any) resource.Quantity {
	text, _ := v.(string)
	if text == "" {
		text = fmt.Sprint(v)
	}
	q, err := resource.ParseQuantity(text)
	if err != nil {
		return resource.Quantity{}
	}
	return q
}

func (n *nodeFacts) group(labels map[string]string, taints []contract.Taint, os, arch string, allocatable map[string]any) {
	g := contract.NodeGroup{
		OS:           clean(os),
		Architecture: clean(arch),
		Zone:         clean(labels[evidence.LabelZone]),
		Region:       clean(labels[evidence.LabelRegion]),
	}
	for _, t := range taints {
		if strings.HasPrefix(t.Key, "node.kubernetes.io/") || t.Effect != "NoSchedule" && t.Effect != "NoExecute" {
			continue
		}
		g.Taints = append(g.Taints, contract.Taint{Key: clean(t.Key), Value: clean(t.Value), Effect: clean(t.Effect)})
	}
	sort.Slice(g.Taints, func(i, j int) bool {
		a, b := g.Taints[i], g.Taints[j]
		return a.Key+"\x00"+a.Value+"\x00"+a.Effect < b.Key+"\x00"+b.Value+"\x00"+b.Effect
	})
	if v, ok := allocatable["cpu"]; ok {
		q := quantity(v)
		g.CPUMillis = max(q.MilliValue(), 0)
	}
	if v, ok := allocatable["memory"]; ok {
		q := quantity(v)
		g.MemoryMiB = max(q.Value()>>20, 0)
	}
	raw, err := json.Marshal(g)
	if err != nil {
		return
	}
	if _, seen := n.groups[string(raw)]; !seen && len(n.groups) >= maxNodeGroups*16 {
		n.truncated = true
		return
	}
	n.groups[string(raw)] = g
}

func shape(g contract.NodeGroup) string {
	g.CPUMillis, g.MemoryMiB = 0, 0
	raw, err := json.Marshal(g)
	if err != nil {
		return ""
	}
	return string(raw)
}

func (n *nodeFacts) largest() []contract.NodeGroup {
	byShape := map[string][]contract.NodeGroup{}
	for _, g := range n.groups {
		byShape[shape(g)] = append(byShape[shape(g)], g)
	}
	keys := make([]string, 0, len(byShape))
	for k := range byShape {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []contract.NodeGroup
	for _, k := range keys {
		list := byShape[k]
		sort.Slice(list, func(i, j int) bool {
			if list[i].CPUMillis != list[j].CPUMillis {
				return list[i].CPUMillis > list[j].CPUMillis
			}
			return list[i].MemoryMiB > list[j].MemoryMiB
		})
		memory := int64(-1)
		for _, g := range list {
			if g.MemoryMiB <= memory {
				continue
			}
			memory = g.MemoryMiB
			if len(out) == maxNodeGroups {
				n.truncated = true
				return out
			}
			out = append(out, g)
		}
	}
	return out
}

func priorityClass(raw json.RawMessage) (contract.PriorityClass, error) {
	var v struct {
		Metadata      meta `json:"metadata"`
		GlobalDefault bool `json:"globalDefault"`
	}
	err := json.Unmarshal(raw, &v)
	return contract.PriorityClass{Name: clean(v.Metadata.Name), Default: v.GlobalDefault}, err
}
