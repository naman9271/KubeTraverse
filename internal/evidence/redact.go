package evidence

import (
	"strings"
)

const (
	Marker           = "<redacted>"
	SimulationPrefix = "simulation-"
)

const (
	AnnotationIngressClass        = "kubernetes.io/ingress.class"
	AnnotationStorageClass        = "volume.beta.kubernetes.io/storage-class"
	AnnotationDefaultStorageClass = "storageclass.kubernetes.io/is-default-class"
	AnnotationDefaultStorageBeta  = "storageclass.beta.kubernetes.io/is-default-class"
	AnnotationDefaultIngressClass = "ingressclass.kubernetes.io/is-default-class"
	AnnotationDefaultSnapshot     = "snapshot.storage.kubernetes.io/is-default-class"

	AnnotationAppArmorPrefix = "container.apparmor.security.beta.kubernetes.io/"

	AnnotationLastApplied = "kubectl.kubernetes.io/last-applied-configuration"
)

var readableAnnotations = map[string]bool{
	AnnotationIngressClass:        true,
	AnnotationStorageClass:        true,
	AnnotationDefaultStorageClass: true,
	AnnotationDefaultStorageBeta:  true,
	AnnotationDefaultIngressClass: true,
	AnnotationDefaultSnapshot:     true,
}

var builtinGroups = map[string]bool{
	"":                             true,
	"admissionregistration.k8s.io": true,
	"apiextensions.k8s.io":         true,
	"apiregistration.k8s.io":       true,
	"apps":                         true,
	"authentication.k8s.io":        true,
	"authorization.k8s.io":         true,
	"autoscaling":                  true,
	"batch":                        true,
	"certificates.k8s.io":          true,
	"coordination.k8s.io":          true,
	"discovery.k8s.io":             true,
	"events.k8s.io":                true,
	"extensions":                   true,
	"flowcontrol.apiserver.k8s.io": true,
	"internal.apiserver.k8s.io":    true,
	"networking.k8s.io":            true,
	"node.k8s.io":                  true,
	"policy":                       true,
	"rbac.authorization.k8s.io":    true,
	"resource.k8s.io":              true,
	"scheduling.k8s.io":            true,
	"settings.k8s.io":              true,
	"storage.k8s.io":               true,
	"storagemigration.k8s.io":      true,
}

func BuiltinGroup(group string) bool {
	return builtinGroups[group]
}

func Sanitize(group, kind string, body map[string]any) map[string]any {
	out := make(map[string]any, len(body))
	for k, v := range body {
		out[k] = v
	}
	delete(out, "status")
	if meta, ok := out["metadata"].(map[string]any); ok {
		out["metadata"] = sanitizeMeta(meta)
	}
	switch {
	case group == "" && kind == "Secret":
		return retain(out, "apiVersion", "kind", "metadata", "type")
	case group == "" && kind == "ConfigMap":
		out["data"] = maskValues(out["data"])
		out["binaryData"] = maskValues(out["binaryData"])
		dropNil(out)
		return out
	case group == "apiextensions.k8s.io" && kind == "CustomResourceDefinition":
		out["spec"] = summarizeCRD(out["spec"])
		dropNil(out)
		return out
	case group == "storage.k8s.io" && kind == "StorageClass":
		delete(out, "parameters")
		delete(out, "mountOptions")
		return out
	case BuiltinGroup(group), group == "gateway.networking.k8s.io", group == "snapshot.storage.k8s.io":
		for k, v := range out {
			if k != "metadata" {
				out[k] = scrub(k, v)
			}
		}
		return out
	}
	kept := retain(out, "apiVersion", "kind", "metadata")
	if spec := secretSource(group, kind, out["spec"]); len(spec) > 0 {
		kept["spec"] = spec
	}
	return kept
}

func secretSource(group, kind string, v any) map[string]any {
	spec, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	switch group + "/" + kind {
	case "external-secrets.io/SecretStore", "external-secrets.io/ClusterSecretStore":
		providers, ok := spec["provider"].(map[string]any)
		if !ok {
			return nil
		}
		names := make(map[string]any, len(providers))
		for name := range providers {
			names[name] = Marker
		}
		return map[string]any{"provider": names}
	case "secrets-store.csi.x-k8s.io/SecretProviderClass":
		return retain(spec, "provider")
	case "external-secrets.io/ExternalSecret":
		out := map[string]any{}
		if ref, ok := spec["secretStoreRef"].(map[string]any); ok {
			out["secretStoreRef"] = retain(ref, "name", "kind")
		}
		if target, ok := spec["target"].(map[string]any); ok {
			out["target"] = retain(target, "name")
		}
		return out
	case "cert-manager.io/Certificate":
		return retain(spec, "secretName")
	}
	return nil
}

func retain(in map[string]any, keys ...string) map[string]any {
	out := map[string]any{}
	for _, k := range keys {
		if v, ok := in[k]; ok {
			out[k] = v
		}
	}
	return out
}

func dropNil(m map[string]any) {
	for k, v := range m {
		if v == nil {
			delete(m, k)
		}
	}
}

func sanitizeMeta(meta map[string]any) map[string]any {
	out := make(map[string]any, len(meta))
	for k, v := range meta {
		switch k {
		case "managedFields", "uid", "resourceVersion", "generation", "creationTimestamp", "selfLink":
			continue
		case "annotations":
			annotations, ok := v.(map[string]any)
			if !ok {
				continue
			}
			clean := make(map[string]any, len(annotations))
			for key, value := range annotations {
				if key == AnnotationLastApplied {
					continue
				}
				if readableAnnotations[key] || strings.HasPrefix(key, AnnotationAppArmorPrefix) {
					clean[key] = value
				} else {
					clean[key] = Marker
				}
			}
			out[k] = clean
		default:
			out[k] = v
		}
	}
	return out
}

func maskValues(v any) any {
	m, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]any, len(m))
	for k := range m {
		out[k] = Marker
	}
	return out
}

func summarizeCRD(v any) any {
	spec, ok := v.(map[string]any)
	if !ok {
		return nil
	}
	out := retain(spec, "group", "scope", "version")
	if names, ok := spec["names"].(map[string]any); ok {
		out["names"] = retain(names, "kind", "plural")
	}
	if versions, ok := spec["versions"].([]any); ok {
		list := make([]any, 0, len(versions))
		for _, item := range versions {
			if version, ok := item.(map[string]any); ok {
				list = append(list, retain(version, "name", "served", "storage"))
			}
		}
		out["versions"] = list
	}
	return out
}

func scrub(key string, v any) any {
	switch key {
	case "command", "args":
		return Marker
	case "env":
		if list, ok := v.([]any); ok {
			return scrubEnv(list)
		}
		return Marker
	case "httpHeaders", "caBundle", "externalName", "volumeAttributes":
		return Marker
	case "httpGet":
		if probe, ok := v.(map[string]any); ok {
			return scrubProbe(probe)
		}
		return Marker
	case "flexVolume":
		if volume, ok := v.(map[string]any); ok {
			return retain(volume, "driver", "fsType", "readOnly", "secretRef")
		}
		return Marker
	}
	switch t := v.(type) {
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, item := range t {
			if k == "metadata" {
				if meta, ok := item.(map[string]any); ok {
					out[k] = sanitizeMeta(meta)
					continue
				}
			}
			if strings.EqualFold(k, "password") || strings.EqualFold(k, "token") {
				out[k] = Marker
				continue
			}
			out[k] = scrub(k, item)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, item := range t {
			out[i] = scrub("", item)
		}
		return out
	}
	return v
}

func scrubProbe(probe map[string]any) map[string]any {
	out := retain(probe, "host", "path", "port", "scheme")
	if path, ok := out["path"].(string); ok {
		out["path"], _, _ = strings.Cut(path, "?")
	}
	if _, ok := probe["httpHeaders"]; ok {
		out["httpHeaders"] = Marker
	}
	return out
}

func scrubEnv(list []any) []any {
	out := make([]any, len(list))
	for i, item := range list {
		entry, ok := item.(map[string]any)
		if !ok {
			out[i] = Marker
			continue
		}
		clean := make(map[string]any, len(entry))
		for k, v := range entry {
			if k == "value" {
				clean[k] = Marker
			} else {
				clean[k] = v
			}
		}
		out[i] = clean
	}
	return out
}
