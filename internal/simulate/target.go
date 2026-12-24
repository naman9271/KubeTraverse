package simulate

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/rules/api"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func into[T any](from map[string]any, out *T) error {
	raw, err := json.Marshal(from)
	if err != nil {
		return errors.New("the capability cannot be encoded")
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(out); err != nil {
		return errors.New("the capability has the wrong shape for its section, or a field that does not exist")
	}
	return nil
}

func editList[T any](c *contract.Capability[[]T], t *contract.TargetChange, id string, name func(T) string) (bool, error) {
	if t.Set != nil {
		return false, errors.New("this section takes add or remove")
	}
	incomplete := c.Status == contract.StatusUnknown || c.Status == ""
	wanted := t.Remove
	var item T
	if t.Add != nil {
		if err := into(t.Add, &item); err != nil {
			return false, err
		}
		if wanted = name(item); wanted == "" {
			return false, errors.New("the capability needs a name")
		}
	}
	kept := make([]T, 0, len(c.Value)+1)
	found := false
	for _, old := range c.Value {
		if name(old) == wanted {
			found = true
			continue
		}
		kept = append(kept, old)
	}
	if t.Add != nil {
		kept = append(kept, item)
	} else if !found {
		return false, fmt.Errorf("the target has no %q in this section", evidence.SafeText(wanted))
	}
	c.Value, c.EvidenceID = kept, id
	c.Status, c.Reason = contract.StatusDeclared, ""
	return incomplete, nil
}

func changeTarget(p *contract.Profile, x contract.Change) (string, error) {
	t := x.Target
	c := &p.Capabilities
	id := evidence.SimulationPrefix + string(t.Section)
	var incomplete bool
	var err error
	switch t.Section {
	case contract.SectionStorageClasses:
		incomplete, err = editList(&c.StorageClasses, t, id, func(v contract.StorageClass) string { return v.Name })
	case contract.SectionCSIDrivers:
		incomplete, err = editList(&c.CSIDrivers, t, id, func(v contract.CSIDriver) string { return v.Name })
	case contract.SectionVolumeSnapshotClasses:
		incomplete, err = editList(&c.VolumeSnapshotClasses, t, id, func(v contract.VolumeSnapshotClass) string { return v.Name })
	case contract.SectionIngressClasses:
		incomplete, err = editList(&c.IngressClasses, t, id, func(v contract.IngressClass) string { return v.Name })
	case contract.SectionGatewayClasses:
		incomplete, err = editList(&c.GatewayClasses, t, id, func(v contract.GatewayClass) string { return v.Name })
	case contract.SectionRuntimeClasses:
		incomplete, err = editList(&c.RuntimeClasses, t, id, func(v contract.RuntimeClass) string { return v.Name })
	case contract.SectionPriorityClasses:
		incomplete, err = editList(&c.PriorityClasses, t, id, func(v contract.PriorityClass) string { return v.Name })
	case contract.SectionControllers:
		incomplete, err = editList(&c.Controllers, t, id, func(v contract.Controller) string { return v.Name })
	case contract.SectionNamespacePolicies:
		incomplete, err = editList(&c.NamespacePolicies, t, id, func(v contract.NamespacePolicy) string { return v.Name })
	case contract.SectionAdmissionPolicies:
		incomplete, err = editList(&c.AdmissionPolicies, t, id, func(v contract.AdmissionControl) string { return v.Name })
	case contract.SectionAPIDiscovery:
		err = editAPIs(&c.APIResources, t, id)
	case contract.SectionServerVersion:
		if t.Set == nil {
			return "", errors.New("the server version takes set")
		}
		err = editVersion(c, t, id)
	case contract.SectionNodePlatforms:
		incomplete, err = editNodes(&c.NodePlatforms, t, id)
	default:
		return "", errors.New("this section cannot be simulated")
	}
	if err != nil {
		return "", err
	}
	if incomplete {
		p.Coverage[t.Section] = contract.CoveragePartial
	} else if state := p.Coverage[t.Section]; state == contract.CoverageNotServed || t.Set != nil {
		p.Coverage[t.Section] = contract.CoverageComplete
	}
	recorded := false
	for i := range p.Evidence {
		recorded = recorded || p.Evidence[i].ID == id
	}
	if !recorded {
		p.Evidence = append(p.Evidence, contract.EvidenceRecord{ID: id, Source: contract.SourceSimulation, Locator: "change set: " + string(t.Section), Scope: "assumed, not observed"})
	}
	p.Origin = contract.OriginDeclared
	what := "add to"
	if t.Remove != "" {
		what = "remove " + t.Remove + " from"
	} else if t.Set != nil {
		what = "set"
	} else if name, ok := t.Add["name"].(string); ok {
		what = "add " + name + " to"
	}
	return what + " target " + string(t.Section), nil
}

func release(v contract.ServerVersion) (major, minor int, ok bool) {
	major, first := strconv.Atoi(v.Major)
	minor, second := strconv.Atoi(strings.TrimRight(v.Minor, "+"))
	return major, minor, first == nil && second == nil
}

func editVersion(c *contract.Capabilities, t *contract.TargetChange, id string) error {
	var next contract.ServerVersion
	if err := into(t.Set, &next); err != nil {
		return err
	}
	major, minor, ok := release(next)
	if !ok {
		return errors.New("the server version needs a major and a minor number")
	}
	oldMajor, oldMinor, known := release(c.ServerVersion.Value)
	if known && (major < oldMajor || major == oldMajor && minor < oldMinor) {
		return errors.New("an older release cannot be simulated, because the APIs that it lacks are unknown; collect a profile from such a cluster")
	}
	if c.APIResources.Status != contract.StatusUnknown && c.APIResources.Status != "" && (!known || major != oldMajor || minor != oldMinor) {
		list := &c.APIResources.Value
		kept := make([]contract.APIGroupVersion, 0, len(list.GroupVersions))
		for _, gv := range list.GroupVersions {
			gv.Resources = slices.DeleteFunc(slices.Clone(gv.Resources), func(r contract.APIResource) bool {
				return api.Removed(gv.Group, gv.Version, r.Kind, major, minor)
			})
			kept = append(kept, gv)
		}
		list.GroupVersions = kept
	}
	c.ServerVersion.Value = next
	c.ServerVersion.Status, c.ServerVersion.EvidenceID, c.ServerVersion.Reason = contract.StatusDeclared, id, ""
	return nil
}

func editAPIs(c *contract.Capability[contract.APIResources], t *contract.TargetChange, id string) error {
	if c.Status == contract.StatusUnknown || c.Status == "" {
		return errors.New("the API list of the target is unknown, so it cannot be changed")
	}
	if t.Set != nil {
		return errors.New("this section takes add or remove")
	}
	if t.Remove != "" {
		kept := c.Value.GroupVersions[:0:0]
		for _, gv := range c.Value.GroupVersions {
			if gv.Group != t.Remove && gv.Group+"/"+gv.Version != t.Remove {
				kept = append(kept, gv)
			}
		}
		if len(kept) == len(c.Value.GroupVersions) {
			return errors.New("the target does not serve this API group")
		}
		c.Value.GroupVersions = kept
	} else {
		var gv contract.APIGroupVersion
		if err := into(t.Add, &gv); err != nil {
			return err
		}
		if gv.Version == "" || len(gv.Resources) == 0 {
			return errors.New("an API needs a group, a version and resources")
		}
		name := strings.TrimPrefix(gv.Group+"/"+gv.Version, "/")
		c.Value.FailedGroupVersions = slices.DeleteFunc(slices.Clone(c.Value.FailedGroupVersions), func(failed string) bool { return failed == name })
		merged := false
		for i := range c.Value.GroupVersions {
			if old := &c.Value.GroupVersions[i]; old.Group == gv.Group && old.Version == gv.Version {
				old.Resources = append(append([]contract.APIResource{}, old.Resources...), gv.Resources...)
				merged = true
			}
		}
		if !merged {
			c.Value.GroupVersions = append(c.Value.GroupVersions, gv)
		}
	}
	c.Status, c.EvidenceID, c.Reason = contract.StatusDeclared, id, ""
	return nil
}

func editNodes(c *contract.Capability[contract.NodePlatforms], t *contract.TargetChange, id string) (bool, error) {
	incomplete := c.Status == contract.StatusUnknown || c.Status == ""
	v := &c.Value
	switch {
	case t.Set != nil:
		var next contract.NodePlatforms
		if err := into(t.Set, &next); err != nil {
			return false, err
		}
		if len(next.Platforms) == 0 {
			return false, errors.New("the node platforms must not be empty")
		}
		*v, incomplete = next, false
	case t.Add != nil:
		var g contract.NodeGroup
		if err := into(t.Add, &g); err != nil {
			return false, err
		}
		if g.OS == "" || g.Architecture == "" {
			return false, errors.New("a node group needs an operating system and an architecture")
		}
		known := false
		for _, p := range v.Platforms {
			known = known || p.OS == g.OS && p.Architecture == g.Architecture
		}
		if !known {
			v.Platforms = append(append([]contract.Platform{}, v.Platforms...), contract.Platform{OS: g.OS, Architecture: g.Architecture})
		}
		v.Groups = append(append([]contract.NodeGroup{}, v.Groups...), g)
	default:
		return false, errors.New("node platforms take add or set")
	}
	c.Status, c.EvidenceID, c.Reason = contract.StatusDeclared, id, ""
	return incomplete, nil
}
