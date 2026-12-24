package contract

import "strings"

type ResourceKey struct {
	Group     string `json:"group"`
	Version   string `json:"version,omitempty"`
	Kind      string `json:"kind"`
	Namespace string `json:"namespace,omitempty"`
	Name      string `json:"name"`
}

func (k ResourceKey) Identity() string {
	return strings.Join([]string{k.Group, k.Kind, k.Namespace, k.Name}, "|")
}

func (k ResourceKey) Unversioned() ResourceKey {
	k.Version = ""
	return k
}

func (k ResourceKey) String() string {
	if k.Namespace == "" {
		return k.Kind + "/" + k.Name
	}
	return k.Kind + "/" + k.Namespace + "/" + k.Name
}

func (k ResourceKey) GVK() string {
	if k.Group == "" {
		return k.Version + "/" + k.Kind
	}
	return k.Group + "/" + k.Version + "/" + k.Kind
}

type ResourceOrigin struct {
	Path          string `json:"path"`
	DocumentIndex int    `json:"documentIndex"`
	ItemPath      string `json:"itemPath,omitempty"`
	Line          int    `json:"line,omitempty"`
	Template      string `json:"template,omitempty"`
}

type Scope string

const (
	ScopeNamespaced Scope = "namespaced"
	ScopeCluster    Scope = "cluster"
	ScopeUnknown    Scope = "unknown"
)
