package remediate

import (
	"bytes"
	"encoding/json"

	"go.yaml.in/yaml/v3"

	"github.com/naman9271/kubetraverse/internal/output"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type resourcePatch struct {
	Resource contract.ChangeSelector   `json:"resource"`
	Patch    []contract.PatchOperation `json:"patch"`
}

type kustomizeTarget struct {
	Group     string `yaml:"group,omitempty"`
	Version   string `yaml:"version,omitempty"`
	Kind      string `yaml:"kind"`
	Name      string `yaml:"name"`
	Namespace string `yaml:"namespace,omitempty"`
}

type kustomizePatch struct {
	Target kustomizeTarget `yaml:"target"`
	Patch  string          `yaml:"patch"`
}

type kustomization struct {
	APIVersion string           `yaml:"apiVersion"`
	Kind       string           `yaml:"kind"`
	Resources  []string         `yaml:"resources"`
	Patches    []kustomizePatch `yaml:"patches"`
}

func encode(v any) ([]byte, error) {
	var b bytes.Buffer
	e := yaml.NewEncoder(&b)
	e.SetIndent(2)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	if err := e.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func Render(r *contract.RemediationReport, format string) ([]byte, error) {
	switch format {
	case "json":
		return output.JSON(r)
	case "changes":
		return output.JSON(ChangeSet(r))
	case "patch":
		out := []resourcePatch{}
		for _, s := range r.Suggestions {
			for _, c := range s.Changes {
				out = append(out, resourcePatch{*c.Resource, c.Patch})
			}
		}
		return output.JSON(out)
	case "kustomize":
		k := kustomization{APIVersion: "kustomize.config.k8s.io/v1beta1", Kind: "Kustomization", Resources: []string{"../base"}, Patches: []kustomizePatch{}}
		at := map[string]int{}
		var all [][]contract.PatchOperation
		for _, s := range r.Suggestions {
			id := s.Resource.Identity()
			if _, ok := at[id]; !ok {
				at[id] = len(all)
				all = append(all, nil)
				k.Patches = append(k.Patches, kustomizePatch{Target: kustomizeTarget{Group: s.Resource.Group, Version: s.Resource.Version, Kind: s.Resource.Kind, Name: s.Resource.Name, Namespace: s.NamespaceSelector}})
			}
			for _, c := range s.Changes {
				all[at[id]] = append(all[at[id]], c.Patch...)
			}
		}
		for i, patch := range all {
			ops, err := json.MarshalIndent(patch, "", "  ")
			if err != nil {
				return nil, err
			}
			k.Patches[i].Patch = string(ops) + "\n"
		}
		return encode(k)
	case "velero":
		return velero(r)
	}
	return nil, nil
}

func velero(r *contract.RemediationReport) ([]byte, error) {
	data := map[string]string{}
	for _, s := range r.Suggestions {
		if s.RuleID == "KT-STOR-001" && s.Replaces != "" {
			data[s.Replaces] = s.ReplacedBy
		}
	}
	return encode(map[string]any{
		"apiVersion": "v1", "kind": "ConfigMap",
		"metadata": map[string]any{
			"name": "change-storage-class", "namespace": "velero",
			"labels": map[string]string{"velero.io/plugin-config": "", "velero.io/change-storage-class": "RestoreItemAction"},
		},
		"data": data,
	})
}
