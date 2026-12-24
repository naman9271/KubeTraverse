package discovery

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"

	"github.com/naman9271/kubetraverse/internal/cluster"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type meta struct {
	Name        string            `json:"name"`
	Labels      map[string]string `json:"labels"`
	Annotations map[string]string `json:"annotations"`
}

type page struct {
	Kind     string `json:"kind"`
	Metadata struct {
		Continue string `json:"continue"`
	} `json:"metadata"`
	Items []json.RawMessage `json:"items"`
}

type outcome struct {
	coverage contract.Coverage
	reason   string
	err      error
}

func classify(err error) outcome {
	switch {
	case err == nil:
		return outcome{coverage: contract.CoverageComplete}
	case apierrors.IsForbidden(err):
		return outcome{coverage: contract.CoverageForbidden, reason: cluster.Describe(err), err: err}
	case apierrors.IsNotFound(err):
		return outcome{coverage: contract.CoverageNotServed, reason: cluster.Describe(err)}
	}
	return outcome{coverage: contract.CoverageUnavailable, reason: cluster.Describe(err), err: err}
}

var (
	errTooMany    = errors.New("inventory limit reached")
	errUnexpected = errors.New("unexpected response")
)

func (c *collector) list(ctx context.Context, path string, visit func(json.RawMessage) error) outcome {
	token := ""
	seen := 0
	for n := 0; ; n++ {
		req := c.client.Discovery.RESTClient().Get().AbsPath(path).Param("limit", itoa(c.opts.PageSize))
		if token != "" {
			req = req.Param("continue", token)
		}
		raw, err := req.Do(ctx).Raw()
		var p page
		if err == nil {
			err = json.Unmarshal(raw, &p)
		}
		if err == nil && !strings.HasSuffix(p.Kind, "List") {
			err = errUnexpected
		}
		if err == nil {
			for _, item := range p.Items {
				if seen >= c.opts.MaxItems {
					err = errTooMany
					break
				}
				if err = visit(item); err != nil {
					break
				}
				seen++
			}
		}
		if err == nil && p.Metadata.Continue == "" {
			return outcome{coverage: contract.CoverageComplete}
		}
		if err == nil && n+1 >= c.opts.MaxPages {
			err = errTooMany
		}
		if err != nil {
			if n == 0 && seen == 0 {
				return classify(err)
			}
			reason := "the listing stopped before it was complete: " + cluster.Describe(err)
			if errors.Is(err, errTooMany) {
				reason = "the listing reached the configured item or page limit"
			}
			return outcome{coverage: contract.CoveragePartial, reason: reason, err: err}
		}
		token = p.Metadata.Continue
	}
}

func fill[T any](ctx context.Context, c *collector, path, evidenceID string, convert func(json.RawMessage) (T, error), less func(a, b T) bool) (contract.Capability[[]T], outcome) {
	items := []T{}
	out := c.list(ctx, path, func(raw json.RawMessage) error {
		item, err := convert(raw)
		if err != nil {
			return errors.New("malformed item")
		}
		items = append(items, item)
		return nil
	})
	if out.coverage == contract.CoverageNotServed {
		out = outcome{coverage: contract.CoverageUnavailable, reason: "the listing was not found, although discovery did not rule this API out"}
	}
	sort.SliceStable(items, func(i, j int) bool { return less(items[i], items[j]) })
	return capability(items, evidenceID, out), out
}

func capability[T any](items []T, evidenceID string, out outcome) contract.Capability[[]T] {
	switch out.coverage {
	case contract.CoverageComplete, contract.CoverageNotServed, contract.CoveragePartial:
		return contract.Capability[[]T]{Status: contract.StatusObserved, EvidenceID: evidenceID, Value: items, Reason: out.reason}
	}
	return contract.Capability[[]T]{Status: contract.StatusUnknown, EvidenceID: evidenceID, Reason: out.reason}
}

func clean(s string) string { return evidence.SafeText(s) }

func cleanAll(in []string) []string {
	out := append([]string{}, in...)
	for i := range out {
		out[i] = clean(out[i])
	}
	sort.Strings(out)
	return out
}

func truthy(m map[string]string, keys ...string) bool {
	for _, k := range keys {
		if m[k] == "true" {
			return true
		}
	}
	return false
}

func storageClass(raw json.RawMessage) (contract.StorageClass, error) {
	var v struct {
		Metadata             meta   `json:"metadata"`
		Provisioner          string `json:"provisioner"`
		ReclaimPolicy        string `json:"reclaimPolicy"`
		VolumeBindingMode    string `json:"volumeBindingMode"`
		AllowVolumeExpansion bool   `json:"allowVolumeExpansion"`
		AllowedTopologies    []struct {
			MatchLabelExpressions []struct {
				Key    string   `json:"key"`
				Values []string `json:"values"`
			} `json:"matchLabelExpressions"`
		} `json:"allowedTopologies"`
	}
	err := json.Unmarshal(raw, &v)
	zones := map[string]bool{}
	open := false
	for _, term := range v.AllowedTopologies {
		limited := false
		for _, e := range term.MatchLabelExpressions {
			if evidence.ZoneKey(e.Key) {
				limited = true
				for _, zone := range e.Values {
					zones[zone] = true
				}
			}
		}
		open = open || !limited
	}
	if open {
		zones = nil
	}
	return contract.StorageClass{
		Zones:                cleanSet(zones),
		Name:                 clean(v.Metadata.Name),
		Provisioner:          clean(v.Provisioner),
		Default:              truthy(v.Metadata.Annotations, evidence.AnnotationDefaultStorageClass, evidence.AnnotationDefaultStorageBeta),
		VolumeBindingMode:    clean(v.VolumeBindingMode),
		ReclaimPolicy:        clean(v.ReclaimPolicy),
		AllowVolumeExpansion: v.AllowVolumeExpansion,
	}, err
}

func csiDriver(raw json.RawMessage) (contract.CSIDriver, error) {
	var v struct {
		Metadata meta `json:"metadata"`
		Spec     struct {
			AttachRequired       *bool    `json:"attachRequired"`
			StorageCapacity      bool     `json:"storageCapacity"`
			VolumeLifecycleModes []string `json:"volumeLifecycleModes"`
		} `json:"spec"`
	}
	err := json.Unmarshal(raw, &v)
	return contract.CSIDriver{
		Name:                 clean(v.Metadata.Name),
		AttachRequired:       v.Spec.AttachRequired == nil || *v.Spec.AttachRequired,
		StorageCapacity:      v.Spec.StorageCapacity,
		VolumeLifecycleModes: cleanAll(v.Spec.VolumeLifecycleModes),
	}, err
}

func snapshotClass(raw json.RawMessage) (contract.VolumeSnapshotClass, error) {
	var v struct {
		Metadata       meta   `json:"metadata"`
		Driver         string `json:"driver"`
		DeletionPolicy string `json:"deletionPolicy"`
	}
	err := json.Unmarshal(raw, &v)
	return contract.VolumeSnapshotClass{
		Name:           clean(v.Metadata.Name),
		Driver:         clean(v.Driver),
		Default:        truthy(v.Metadata.Annotations, evidence.AnnotationDefaultSnapshot),
		DeletionPolicy: clean(v.DeletionPolicy),
	}, err
}

func ingressClass(raw json.RawMessage) (contract.IngressClass, error) {
	var v struct {
		Metadata meta `json:"metadata"`
		Spec     struct {
			Controller string `json:"controller"`
		} `json:"spec"`
	}
	err := json.Unmarshal(raw, &v)
	return contract.IngressClass{
		Name:       clean(v.Metadata.Name),
		Controller: clean(v.Spec.Controller),
		Default:    truthy(v.Metadata.Annotations, evidence.AnnotationDefaultIngressClass),
	}, err
}

type feature string

func (f *feature) UnmarshalJSON(raw []byte) error {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		*f = feature(s)
		return nil
	}
	var o struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &o); err != nil {
		return err
	}
	*f = feature(o.Name)
	return nil
}

func gatewayClass(raw json.RawMessage) (contract.GatewayClass, error) {
	var v struct {
		Metadata meta `json:"metadata"`
		Spec     struct {
			ControllerName string `json:"controllerName"`
		} `json:"spec"`
		Status struct {
			Conditions []struct {
				Type   string `json:"type"`
				Status string `json:"status"`
			} `json:"conditions"`
			SupportedFeatures []feature `json:"supportedFeatures"`
		} `json:"status"`
	}
	err := json.Unmarshal(raw, &v)
	accepted := "Unknown"
	for _, c := range v.Status.Conditions {
		if c.Type == "Accepted" && (c.Status == "True" || c.Status == "False") {
			accepted = c.Status
		}
	}
	features := make([]string, 0, len(v.Status.SupportedFeatures))
	for _, f := range v.Status.SupportedFeatures {
		features = append(features, string(f))
	}
	return contract.GatewayClass{Name: clean(v.Metadata.Name), Controller: clean(v.Spec.ControllerName), Accepted: accepted, SupportedFeatures: cleanAll(features)}, err
}

func runtimeClass(raw json.RawMessage) (contract.RuntimeClass, error) {
	var v struct {
		Metadata meta   `json:"metadata"`
		Handler  string `json:"handler"`
	}
	err := json.Unmarshal(raw, &v)
	return contract.RuntimeClass{Name: clean(v.Metadata.Name), Handler: clean(v.Handler)}, err
}

type nodeFacts struct {
	platforms map[contract.Platform]bool
	resources map[string]bool
	topology  map[string]map[string]bool
	groups    map[string]contract.NodeGroup
	truncated bool
}

func (n *nodeFacts) visit(raw json.RawMessage) error {
	var v struct {
		Metadata struct {
			Labels map[string]string `json:"labels"`
		} `json:"metadata"`
		Spec struct {
			Taints []contract.Taint `json:"taints"`
		} `json:"spec"`
		Status struct {
			Allocatable map[string]any `json:"allocatable"`
			NodeInfo    struct {
				OperatingSystem string `json:"operatingSystem"`
				Architecture    string `json:"architecture"`
			} `json:"nodeInfo"`
		} `json:"status"`
	}
	if err := json.Unmarshal(raw, &v); err != nil {
		return errors.New("malformed item")
	}
	n.platforms[contract.Platform{OS: clean(v.Status.NodeInfo.OperatingSystem), Architecture: clean(v.Status.NodeInfo.Architecture)}] = true
	for name, quantity := range v.Status.Allocatable {
		domain, _, extended := strings.Cut(name, "/")
		if extended && !strings.HasSuffix(domain, "kubernetes.io") && quantity != "0" {
			n.resources[clean(name)] = true
		}
	}
	n.group(v.Metadata.Labels, v.Spec.Taints, v.Status.NodeInfo.OperatingSystem, v.Status.NodeInfo.Architecture, v.Status.Allocatable)
	for _, key := range evidence.TopologyKeys() {
		if value, ok := v.Metadata.Labels[key]; ok {
			if n.topology[key] == nil {
				n.topology[key] = map[string]bool{}
			}
			n.topology[key][value] = true
		}
	}
	return nil
}

func (n *nodeFacts) summary() contract.NodePlatforms {
	out := contract.NodePlatforms{Platforms: []contract.Platform{}}
	for p := range n.platforms {
		out.Platforms = append(out.Platforms, p)
	}
	sort.Slice(out.Platforms, func(i, j int) bool {
		a, b := out.Platforms[i], out.Platforms[j]
		return a.OS+"/"+a.Architecture < b.OS+"/"+b.Architecture
	})
	for r := range n.resources {
		out.ExtendedResources = append(out.ExtendedResources, r)
	}
	sort.Strings(out.ExtendedResources)
	for _, key := range evidence.TopologyKeys() {
		if values := n.topology[key]; len(values) > 0 {
			out.TopologyKeys = append(out.TopologyKeys, contract.TopologyFact{Key: key, DistinctValues: len(values)})
		}
	}
	out.Groups, out.GroupsTruncated = n.largest(), n.truncated
	return out
}

const podSecurityPrefix = "pod-security.kubernetes.io/"

var podSecurityModes = []string{"enforce", "enforce-version", "audit", "audit-version", "warn", "warn-version"}

func podSecurity(labels map[string]string) map[string]string {
	out := map[string]string{}
	for _, mode := range podSecurityModes {
		if v, ok := labels[podSecurityPrefix+mode]; ok {
			out[mode] = clean(v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
