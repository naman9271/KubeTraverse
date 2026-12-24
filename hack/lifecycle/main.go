package main

import (
	"encoding/json"
	"fmt"
	"os"
	"runtime/debug"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/client-go/kubernetes/scheme"
)

type entry struct {
	Group        string `json:"group"`
	Version      string `json:"version"`
	Kind         string `json:"kind"`
	Introduced   string `json:"introduced,omitempty"`
	Deprecated   string `json:"deprecated,omitempty"`
	Removed      string `json:"removed,omitempty"`
	Replacement  string `json:"replacement,omitempty"`
	Supplemented bool   `json:"supplemented,omitempty"`
}

type table struct {
	Source  string  `json:"source"`
	Entries []entry `json:"entries"`
}

type introduced interface{ APILifecycleIntroduced() (int, int) }
type deprecated interface{ APILifecycleDeprecated() (int, int) }
type removed interface{ APILifecycleRemoved() (int, int) }
type replaced interface {
	APILifecycleReplacement() schema.GroupVersionKind
}

func pair(major, minor int) string {
	if major == 0 && minor == 0 {
		return ""
	}
	return fmt.Sprintf("%d.%d", major, minor)
}

func supplement() []entry {
	guide := []entry{
		{Group: "admissionregistration.k8s.io", Version: "v1beta1", Kind: "MutatingWebhookConfiguration", Deprecated: "1.16", Removed: "1.22", Replacement: "admissionregistration.k8s.io/v1/MutatingWebhookConfiguration"},
		{Group: "admissionregistration.k8s.io", Version: "v1beta1", Kind: "ValidatingWebhookConfiguration", Deprecated: "1.16", Removed: "1.22", Replacement: "admissionregistration.k8s.io/v1/ValidatingWebhookConfiguration"},
		{Group: "apiextensions.k8s.io", Version: "v1beta1", Kind: "CustomResourceDefinition", Deprecated: "1.16", Removed: "1.22", Replacement: "apiextensions.k8s.io/v1/CustomResourceDefinition"},
		{Group: "apiregistration.k8s.io", Version: "v1beta1", Kind: "APIService", Deprecated: "1.19", Removed: "1.22", Replacement: "apiregistration.k8s.io/v1/APIService"},
		{Group: "autoscaling", Version: "v2beta1", Kind: "HorizontalPodAutoscaler", Deprecated: "1.22", Removed: "1.25", Replacement: "autoscaling/v2/HorizontalPodAutoscaler"},
		{Group: "autoscaling", Version: "v2beta2", Kind: "HorizontalPodAutoscaler", Deprecated: "1.23", Removed: "1.26", Replacement: "autoscaling/v2/HorizontalPodAutoscaler"},
		{Group: "batch", Version: "v1beta1", Kind: "CronJob", Deprecated: "1.21", Removed: "1.25", Replacement: "batch/v1/CronJob"},
		{Group: "discovery.k8s.io", Version: "v1beta1", Kind: "EndpointSlice", Deprecated: "1.21", Removed: "1.25", Replacement: "discovery.k8s.io/v1/EndpointSlice"},
		{Group: "events.k8s.io", Version: "v1beta1", Kind: "Event", Deprecated: "1.22", Removed: "1.25", Replacement: "events.k8s.io/v1/Event"},
		{Group: "extensions", Version: "v1beta1", Kind: "DaemonSet", Deprecated: "1.8", Removed: "1.16", Replacement: "apps/v1/DaemonSet"},
		{Group: "extensions", Version: "v1beta1", Kind: "Deployment", Deprecated: "1.8", Removed: "1.16", Replacement: "apps/v1/Deployment"},
		{Group: "extensions", Version: "v1beta1", Kind: "Ingress", Deprecated: "1.14", Removed: "1.22", Replacement: "networking.k8s.io/v1/Ingress"},
		{Group: "extensions", Version: "v1beta1", Kind: "NetworkPolicy", Deprecated: "1.9", Removed: "1.16", Replacement: "networking.k8s.io/v1/NetworkPolicy"},
		{Group: "extensions", Version: "v1beta1", Kind: "PodSecurityPolicy", Deprecated: "1.10", Removed: "1.16"},
		{Group: "extensions", Version: "v1beta1", Kind: "ReplicaSet", Deprecated: "1.8", Removed: "1.16", Replacement: "apps/v1/ReplicaSet"},
		{Group: "networking.k8s.io", Version: "v1beta1", Kind: "Ingress", Deprecated: "1.19", Removed: "1.22", Replacement: "networking.k8s.io/v1/Ingress"},
		{Group: "networking.k8s.io", Version: "v1beta1", Kind: "IngressClass", Deprecated: "1.19", Removed: "1.22", Replacement: "networking.k8s.io/v1/IngressClass"},
		{Group: "node.k8s.io", Version: "v1beta1", Kind: "RuntimeClass", Deprecated: "1.22", Removed: "1.25", Replacement: "node.k8s.io/v1/RuntimeClass"},
		{Group: "policy", Version: "v1beta1", Kind: "PodDisruptionBudget", Deprecated: "1.21", Removed: "1.25", Replacement: "policy/v1/PodDisruptionBudget"},
		{Group: "policy", Version: "v1beta1", Kind: "PodSecurityPolicy", Deprecated: "1.21", Removed: "1.25"},
		{Group: "storage.k8s.io", Version: "v1beta1", Kind: "CSIStorageCapacity", Deprecated: "1.24", Removed: "1.27", Replacement: "storage.k8s.io/v1/CSIStorageCapacity"},
	}
	for i := range guide {
		guide[i].Supplemented = true
	}
	return guide
}

func moduleVersion() string {
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return "unknown"
	}
	for _, dep := range info.Deps {
		if dep.Path == "k8s.io/api" {
			return dep.Version
		}
	}
	return "unknown"
}

func main() {
	entries := map[string]entry{}
	for gvk := range scheme.Scheme.AllKnownTypes() {
		if gvk.Version == "__internal" || strings.HasSuffix(gvk.Kind, "List") || strings.HasSuffix(gvk.Kind, "Options") || gvk.Kind == "WatchEvent" {
			continue
		}
		object, err := scheme.Scheme.New(gvk)
		if err != nil {
			continue
		}
		e := entry{Group: gvk.Group, Version: gvk.Version, Kind: gvk.Kind}
		if v, ok := object.(introduced); ok {
			e.Introduced = pair(v.APILifecycleIntroduced())
		}
		if v, ok := object.(deprecated); ok {
			e.Deprecated = pair(v.APILifecycleDeprecated())
		}
		if v, ok := object.(removed); ok {
			e.Removed = pair(v.APILifecycleRemoved())
		}
		if v, ok := object.(replaced); ok {
			r := v.APILifecycleReplacement()
			e.Replacement = strings.TrimSuffix(strings.Trim(r.Group+"/"+r.Version+"/"+r.Kind, "/"), "List")
		}
		if e.Deprecated == "" && e.Removed == "" {
			continue
		}
		entries[gvk.String()] = e
	}
	for _, e := range supplement() {
		k := schema.GroupVersionKind{Group: e.Group, Version: e.Version, Kind: e.Kind}.String()
		if have, ok := entries[k]; ok {
			if have.Removed != e.Removed || have.Deprecated != e.Deprecated {
				fmt.Fprintf(os.Stderr, "kept generated value for %s: generated %s/%s, guide %s/%s\n", k, have.Deprecated, have.Removed, e.Deprecated, e.Removed)
			}
			continue
		}
		entries[k] = e
	}
	out := table{Source: "k8s.io/api " + moduleVersion() + " lifecycle markers, supplemented from the Kubernetes deprecated API migration guide"}
	for _, e := range entries {
		out.Entries = append(out.Entries, e)
	}
	sort.Slice(out.Entries, func(i, j int) bool {
		a, b := out.Entries[i], out.Entries[j]
		return a.Group+"/"+a.Version+"/"+a.Kind < b.Group+"/"+b.Version+"/"+b.Kind
	})
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
