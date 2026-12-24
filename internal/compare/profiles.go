package compare

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/version"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const (
	Added   = "added"
	Removed = "removed"
	Changed = "changed"
	Unknown = "unknown"
)

type inventory struct {
	section    contract.Section
	name       string
	evidenceID string
	conclusive bool
	readable   bool
	items      map[string]map[string]any
	uncertain  func(subject string) bool
}

func flatten(v any) map[string]any {
	raw, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out map[string]any
	if json.Unmarshal(raw, &out) != nil {
		return nil
	}
	return out
}

func list[T any](p *contract.Profile, s contract.Section, c contract.Capability[[]T], id func(T) string) inventory {
	inv := base(p, s, string(s), c.Status, c.EvidenceID)
	for _, item := range c.Value {
		fields := flatten(item)
		delete(fields, "name")
		inv.items[id(item)] = fields
	}
	return inv
}

func base(p *contract.Profile, s contract.Section, name string, status contract.FactStatus, evidenceID string) inventory {
	coverage := p.Coverage[s]
	return inventory{
		section:    s,
		name:       name,
		evidenceID: evidenceID,
		conclusive: coverage.Conclusive() && status != contract.StatusUnknown && status != "",
		readable:   status != contract.StatusUnknown && status != "",
		items:      map[string]map[string]any{},
	}
}

func apiInventory(p *contract.Profile) inventory {
	c := p.Capabilities.APIResources
	inv := base(p, contract.SectionAPIDiscovery, string(contract.SectionAPIDiscovery), c.Status, c.EvidenceID)
	failed := map[string]bool{}
	for _, gv := range c.Value.FailedGroupVersions {
		failed[gv] = true
	}
	for _, gv := range c.Value.GroupVersions {
		label := gv.Version
		if gv.Group != "" {
			label = gv.Group + "/" + gv.Version
		}
		for _, r := range gv.Resources {
			fields := flatten(r)
			delete(fields, "kind")
			inv.items[label+"/"+r.Kind] = fields
		}
	}
	inv.conclusive = inv.readable && c.Value.GroupListComplete
	inv.uncertain = func(subject string) bool {
		i := strings.LastIndexByte(subject, '/')
		return i >= 0 && failed[subject[:i]]
	}
	return inv
}

func inventories(p *contract.Profile) []inventory {
	c := p.Capabilities
	out := []inventory{}
	server := base(p, contract.SectionServerVersion, "serverVersion", c.ServerVersion.Status, c.ServerVersion.EvidenceID)
	if server.readable {
		server.items["kubernetes"] = flatten(c.ServerVersion.Value)
	}
	out = append(out, server, apiInventory(p),
		list(p, contract.SectionStorageClasses, c.StorageClasses, func(s contract.StorageClass) string { return s.Name }),
		list(p, contract.SectionCSIDrivers, c.CSIDrivers, func(s contract.CSIDriver) string { return s.Name }),
		list(p, contract.SectionVolumeSnapshotClasses, c.VolumeSnapshotClasses, func(s contract.VolumeSnapshotClass) string { return s.Name }),
		list(p, contract.SectionIngressClasses, c.IngressClasses, func(s contract.IngressClass) string { return s.Name }),
		list(p, contract.SectionGatewayClasses, c.GatewayClasses, func(s contract.GatewayClass) string { return s.Name }),
		list(p, contract.SectionRuntimeClasses, c.RuntimeClasses, func(s contract.RuntimeClass) string { return s.Name }),
		namespaces(p), nodes(p), quotas(p),
		list(p, contract.SectionAdmissionPolicies, c.AdmissionPolicies, func(s contract.AdmissionControl) string { return string(s.Type) + " " + s.Configuration + "/" + s.Name }),
		list(p, contract.SectionPriorityClasses, c.PriorityClasses, func(s contract.PriorityClass) string { return s.Name }),
		list(p, contract.SectionControllers, c.Controllers, func(s contract.Controller) string { return s.Name }),
	)
	balancer := base(p, "", "loadBalancer", c.LoadBalancer.Status, c.LoadBalancer.EvidenceID)
	balancer.conclusive = balancer.readable
	if balancer.readable {
		balancer.items["implementation"] = flatten(c.LoadBalancer.Value)
	}
	declared := inventory{name: "declarations", conclusive: true, readable: true, items: map[string]map[string]any{}}
	for _, d := range p.Declarations {
		fields := flatten(d)
		delete(fields, "id")
		declared.items[d.ID] = fields
	}
	return append(out, balancer, declared)
}

func namespaces(p *contract.Profile) inventory {
	inv := list(p, contract.SectionNamespacePolicies, p.Capabilities.NamespacePolicies, func(s contract.NamespacePolicy) string { return s.Name })
	inv.uncertain = func(subject string) bool { return !inScope(p, subject) }
	return inv
}

func inScope(p *contract.Profile, namespace string) bool {
	for _, ns := range p.Scope.Namespaces {
		if ns == namespace {
			return true
		}
	}
	return false
}

func quotas(p *contract.Profile) inventory {
	c := p.Capabilities.ResourceQuotas
	inv := base(p, contract.SectionResourceQuotas, string(contract.SectionResourceQuotas), c.Status, c.EvidenceID)
	counter := map[string]int{}
	for _, q := range c.Value {
		counter[q.Namespace]++
		inv.items[fmt.Sprintf("%s#%d", q.Namespace, counter[q.Namespace])] = flatten(q)
	}
	inv.uncertain = func(subject string) bool {
		ns, _, _ := strings.Cut(subject, "#")
		return !inScope(p, ns)
	}
	return inv
}

func nodes(p *contract.Profile) inventory {
	c := p.Capabilities.NodePlatforms
	inv := base(p, contract.SectionNodePlatforms, string(contract.SectionNodePlatforms), c.Status, c.EvidenceID)
	for _, n := range c.Value.Platforms {
		inv.items["platform "+n.OS+"/"+n.Architecture] = map[string]any{}
	}
	for _, r := range c.Value.ExtendedResources {
		inv.items["resource "+r] = map[string]any{}
	}
	zones := map[string]bool{}
	for _, g := range c.Value.Groups {
		if g.Zone != "" && !zones[g.Zone] {
			zones[g.Zone] = true
			inv.items["zone "+g.Zone] = map[string]any{}
		}
	}
	for _, t := range c.Value.TopologyKeys {
		inv.items["topology "+t.Key] = map[string]any{"distinctValues": t.DistinctValues}
	}
	return inv
}

func render(fields map[string]any, names []string) string {
	parts := make([]string, 0, len(names))
	for _, n := range names {
		if fields[n] == nil {
			parts = append(parts, n+"=none")
			continue
		}
		raw, err := json.Marshal(fields[n])
		if err != nil {
			continue
		}
		parts = append(parts, n+"="+string(raw))
	}
	return evidence.SafeText(strings.Join(parts, " "))
}

func diffFields(a, b map[string]any) []string {
	seen := map[string]bool{}
	for k := range a {
		seen[k] = true
	}
	for k := range b {
		seen[k] = true
	}
	var out []string
	for k := range seen {
		if !reflect.DeepEqual(a[k], b[k]) {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

func absent(inv inventory, subject string) bool {
	return inv.conclusive && (inv.uncertain == nil || !inv.uncertain(subject))
}

func capabilityChanges(before, after *contract.Profile) []contract.CapabilityChange {
	out := []contract.CapabilityChange{}
	left, right := inventories(before), inventories(after)
	for i := range left {
		a, b := left[i], right[i]
		seen := map[string]bool{}
		for k := range a.items {
			seen[k] = true
		}
		for k := range b.items {
			seen[k] = true
		}
		subjects := make([]string, 0, len(seen))
		for k := range seen {
			subjects = append(subjects, k)
		}
		sort.Strings(subjects)
		for _, s := range subjects {
			x, inA := a.items[s]
			y, inB := b.items[s]
			change := contract.CapabilityChange{Section: a.name, Subject: evidence.SafeText(s), BeforeEvidence: a.evidenceID, AfterEvidence: b.evidenceID}
			switch {
			case inA && inB:
				fields := diffFields(x, y)
				if len(fields) == 0 {
					continue
				}
				change.Change, change.Fields = Changed, fields
				change.Before, change.After = render(x, fields), render(y, fields)
			case inA && absent(b, s):
				change.Change = Removed
			case inA:
				change.Change, change.Reason = Unknown, "The later profile has no conclusive evidence, so removal cannot be confirmed."
			case absent(a, s):
				change.Change = Added
			default:
				change.Change, change.Reason = Unknown, "The earlier profile has no conclusive evidence, so it is unknown whether this is new."
			}
			out = append(out, change)
		}
	}
	return out
}

func coverageChanges(before, after map[contract.Section]contract.Coverage) []contract.CoverageChange {
	out := []contract.CoverageChange{}
	at := func(m map[contract.Section]contract.Coverage, s contract.Section) contract.Coverage {
		if c, ok := m[s]; ok {
			return c
		}
		return contract.CoverageNotCollected
	}
	for _, s := range contract.Sections() {
		a, b := at(before, s), at(after, s)
		if a != b {
			out = append(out, contract.CoverageChange{Section: string(s), Before: a, After: b})
		}
	}
	return out
}

func Profiles(before, after *profile.Loaded) *contract.ComparisonReport {
	side := func(l *profile.Loaded) contract.ComparisonSide {
		return contract.ComparisonSide{
			Kind: contract.KindProfile, Digest: l.Digest, Timestamp: l.Profile.CollectedAt,
			ProfileIDs: []string{l.Profile.ProfileID}, ToolVersion: evidence.SafeText(l.Profile.CollectorVersion),
		}
	}
	r := &contract.ComparisonReport{
		SchemaVersion:     contract.SchemaVersion,
		Kind:              contract.KindComparison,
		Tool:              version.Tool(),
		Mode:              "profiles",
		Before:            side(before),
		After:             side(after),
		ProfileChanged:    before.Digest != after.Digest,
		CoverageChanges:   coverageChanges(before.Profile.Coverage, after.Profile.Coverage),
		CapabilityChanges: capabilityChanges(before.Profile, after.Profile),
		FindingChanges:    []contract.FindingChange{},
		Summary:           map[string]int{},
		Limitations: []string{
			"A capability is reported as removed only when the later evidence is conclusive.",
			"Equal names do not prove equal behaviour.",
		},
	}
	for _, c := range r.CapabilityChanges {
		r.Summary[c.Change]++
	}
	return r
}
