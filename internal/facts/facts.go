package facts

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type State string

const (
	Present  State = "present"
	Absent   State = "absent"
	Unknown  State = "unknown"
	Conflict State = "conflict"
)

type Answer struct {
	State       State
	Status      contract.FactStatus
	Evidence    []string
	Missing     []string
	Reason      string
	Limitations []string
}

func (a Answer) Known() bool { return a.State == Present || a.State == Absent }

type Target struct {
	Profile *contract.Profile
	Now     time.Time
	MaxAge  time.Duration

	stale       bool
	staleReason string
	expired     map[string]bool
}

const clockSkew = 5 * time.Minute

const (
	limitDeclared = "This fact was declared by an operator and was not observed on the target."
	limitExample  = "The target profile is an illustrative example, not an observation of a real cluster."
)

func New(p *contract.Profile, now time.Time, maxAge time.Duration) *Target {
	t := &Target{Profile: p, Now: now, MaxAge: maxAge, expired: map[string]bool{}}
	collected, err := time.Parse(time.RFC3339, p.CollectedAt)
	switch {
	case err != nil:
		t.stale, t.staleReason = true, "the collection time is missing or invalid"
	case collected.After(now.Add(clockSkew)):
		t.stale, t.staleReason = true, "the collection time is in the future"
	case maxAge > 0 && now.Sub(collected) > maxAge:
		t.stale, t.staleReason = true, fmt.Sprintf("the evidence is older than the allowed maximum age of %s", maxAge)
	}
	for _, d := range p.Declarations {
		if d.ExpiresAt == "" {
			continue
		}
		if at, err := time.Parse(time.RFC3339, d.ExpiresAt); err != nil || !at.After(now) {
			t.expired[d.ID] = true
		}
	}
	return t
}

func (t *Target) ID() string { return t.Profile.ProfileID }

func (t *Target) Stale() (bool, string) { return t.stale, t.staleReason }

func (t *Target) Expired(recordedAt string) bool {
	at, err := time.Parse(time.RFC3339, recordedAt)
	return err != nil || at.After(t.Now.Add(clockSkew)) || t.MaxAge > 0 && t.Now.Sub(at) > t.MaxAge
}

func (t *Target) Digest() string {
	if t.Profile.Integrity == nil {
		return ""
	}
	return t.Profile.Integrity.Digest
}

func (t *Target) limitations() []string {
	if t.Profile.Origin == contract.OriginExample {
		return []string{limitExample}
	}
	return nil
}

func (t *Target) CoverageOf(s contract.Section) contract.Coverage {
	if c, ok := t.Profile.Coverage[s]; ok {
		return c
	}
	return contract.CoverageNotCollected
}

func (t *Target) section(s contract.Section, status contract.FactStatus, evidenceID, reason string) (Answer, bool) {
	coverage := t.CoverageOf(s)
	a := Answer{State: Unknown, Status: status, Limitations: t.limitations()}
	if evidenceID != "" {
		a.Evidence = []string{evidenceID}
	}
	if t.stale {
		a.Status = contract.StatusUnknown
		a.Missing = []string{string(s) + ": stale"}
		a.Reason = t.staleReason
		return a, false
	}
	if !coverage.Conclusive() || status == contract.StatusUnknown || status == "" {
		a.Status = contract.StatusUnknown
		a.Missing = []string{string(s) + ": " + string(coverage)}
		a.Reason = describe(coverage)
		if coverage.Conclusive() {
			a.Missing = []string{string(s) + ": unknown"}
			a.Reason = "the profile does not state this fact"
		}
		if reason != "" && coverage == contract.CoverageComplete {
			a.Reason = reason
		}
		return a, coverage == contract.CoveragePartial
	}
	return a, true
}

func describe(c contract.Coverage) string {
	switch c {
	case contract.CoverageForbidden:
		return "the collector was not permitted to read this inventory"
	case contract.CoveragePartial:
		return "the inventory is incomplete"
	case contract.CoverageUnavailable:
		return "the inventory could not be read"
	case contract.CoverageNotCollected:
		return "the inventory was not collected"
	}
	return "the profile does not state this fact"
}

func (t *Target) inventory(s contract.Section, status contract.FactStatus, evidenceID, reason string, found bool) Answer {
	a, usable := t.section(s, status, evidenceID, reason)
	if !usable {
		return a
	}
	if found {
		a.State = Present
		a.Missing, a.Reason = nil, ""
		if a.Status == contract.StatusUnknown {
			a.Status = contract.StatusObserved
		}
		return a
	}
	if t.CoverageOf(s).Conclusive() {
		a.State = Absent
	}
	return a
}

func find[T any](items []T, match func(T) bool) *T {
	for i := range items {
		if match(items[i]) {
			return &items[i]
		}
	}
	return nil
}

func (t *Target) StorageClass(name string) (*contract.StorageClass, Answer) {
	c := t.Profile.Capabilities.StorageClasses
	hit := find(c.Value, func(s contract.StorageClass) bool { return s.Name == name })
	a := t.inventory(contract.SectionStorageClasses, c.Status, c.EvidenceID, c.Reason, hit != nil)
	return hit, t.overlay(a, contract.DeclareStorageClass, name)
}

func (t *Target) DefaultStorageClasses() ([]contract.StorageClass, Answer) {
	c := t.Profile.Capabilities.StorageClasses
	a, _ := t.section(contract.SectionStorageClasses, c.Status, c.EvidenceID, c.Reason)
	if !t.CoverageOf(contract.SectionStorageClasses).Conclusive() || a.Missing != nil {
		return nil, a
	}
	var out []contract.StorageClass
	for _, s := range c.Value {
		if !s.Default {
			continue
		}
		if own := t.overlay(Answer{State: Present, Status: a.Status, Evidence: a.Evidence}, contract.DeclareStorageClass, s.Name); own.State != Present {
			return nil, own
		}
		out = append(out, s)
	}
	a.State = Absent
	if len(out) > 0 {
		a.State = Present
	}
	return out, a
}

func (t *Target) StorageSupport(class string) (accessModes, volumeModes []string, a Answer) {
	a = Answer{State: Unknown, Status: contract.StatusUnknown, Missing: []string{"storageClass support for " + class + ": not declared"}, Reason: "no authoritative statement of supported access and volume modes was supplied"}
	for _, d := range t.active(contract.DeclareStorageClass, class) {
		if !d.Available || len(d.AccessModes) == 0 && len(d.VolumeModes) == 0 {
			continue
		}
		a = Answer{State: Present, Status: contract.StatusDeclared, Evidence: []string{d.ID}, Limitations: append(t.limitations(), limitDeclared)}
		return d.AccessModes, d.VolumeModes, a
	}
	return nil, nil, a
}

func (t *Target) CSIDriver(name string) Answer {
	c := t.Profile.Capabilities.CSIDrivers
	hit := find(c.Value, func(s contract.CSIDriver) bool { return s.Name == name })
	return t.inventory(contract.SectionCSIDrivers, c.Status, c.EvidenceID, c.Reason, hit != nil)
}

func (t *Target) VolumeSnapshotClass(name string) (*contract.VolumeSnapshotClass, Answer) {
	c := t.Profile.Capabilities.VolumeSnapshotClasses
	hit := find(c.Value, func(s contract.VolumeSnapshotClass) bool { return s.Name == name })
	return hit, t.inventory(contract.SectionVolumeSnapshotClasses, c.Status, c.EvidenceID, c.Reason, hit != nil)
}

func (t *Target) IngressClass(name string) (*contract.IngressClass, Answer) {
	c := t.Profile.Capabilities.IngressClasses
	hit := find(c.Value, func(s contract.IngressClass) bool { return s.Name == name })
	a := t.inventory(contract.SectionIngressClasses, c.Status, c.EvidenceID, c.Reason, hit != nil)
	return hit, t.overlay(a, contract.DeclareIngressClass, name)
}

func (t *Target) IngressControllers() ([]contract.IngressClass, Answer) {
	c := t.Profile.Capabilities.IngressClasses
	a := t.inventory(contract.SectionIngressClasses, c.Status, c.EvidenceID, c.Reason, len(c.Value) > 0)
	return c.Value, a
}

func (t *Target) DefaultIngressClasses() ([]contract.IngressClass, Answer) {
	c := t.Profile.Capabilities.IngressClasses
	a, _ := t.section(contract.SectionIngressClasses, c.Status, c.EvidenceID, c.Reason)
	if !t.CoverageOf(contract.SectionIngressClasses).Conclusive() || a.Missing != nil {
		return nil, a
	}
	var out []contract.IngressClass
	for _, s := range c.Value {
		if !s.Default {
			continue
		}
		if own := t.overlay(Answer{State: Present, Status: a.Status, Evidence: a.Evidence}, contract.DeclareIngressClass, s.Name); own.State != Present {
			return nil, own
		}
		out = append(out, s)
	}
	a.State = Absent
	if len(out) > 0 {
		a.State = Present
	}
	return out, a
}

func (t *Target) GatewayClass(name string) (*contract.GatewayClass, Answer) {
	c := t.Profile.Capabilities.GatewayClasses
	hit := find(c.Value, func(s contract.GatewayClass) bool { return s.Name == name })
	a := t.inventory(contract.SectionGatewayClasses, c.Status, c.EvidenceID, c.Reason, hit != nil)
	return hit, t.overlay(a, contract.DeclareGatewayClass, name)
}

func (t *Target) RuntimeClass(name string) (*contract.RuntimeClass, Answer) {
	c := t.Profile.Capabilities.RuntimeClasses
	hit := find(c.Value, func(s contract.RuntimeClass) bool { return s.Name == name })
	a := t.inventory(contract.SectionRuntimeClasses, c.Status, c.EvidenceID, c.Reason, hit != nil)
	return hit, t.overlay(a, contract.DeclareRuntimeClass, name)
}

func (t *Target) Namespace(name string) (*contract.NamespacePolicy, Answer) {
	c := t.Profile.Capabilities.NamespacePolicies
	hit := find(c.Value, func(s contract.NamespacePolicy) bool { return s.Name == name })
	a, _ := t.section(contract.SectionNamespacePolicies, c.Status, c.EvidenceID, c.Reason)
	if t.stale {
		return nil, a
	}
	if hit == nil {
		a.State, a.Status = Unknown, contract.StatusUnknown
		if len(a.Missing) == 0 {
			a.Missing = []string{"namespacePolicies: namespace outside the collected scope"}
			a.Reason = "the namespace was not part of the collection scope"
		}
		return nil, a
	}
	a.Missing, a.Reason = nil, ""
	a.Status = contract.StatusObserved
	a.State = Absent
	if hit.Present {
		a.State = Present
	}
	return hit, a
}

func (t *Target) Quotas(namespace string) ([]contract.ResourceQuota, Answer) {
	c := t.Profile.Capabilities.ResourceQuotas
	a, _ := t.section(contract.SectionResourceQuotas, c.Status, c.EvidenceID, c.Reason)
	if len(a.Missing) > 0 {
		return nil, a
	}
	inScope := false
	for _, ns := range t.Profile.Scope.Namespaces {
		inScope = inScope || ns == namespace
	}
	if !inScope {
		a.Status = contract.StatusUnknown
		a.Missing = []string{"resourceQuotas: namespace outside the collected scope"}
		a.Reason = "the namespace was not part of the collection scope"
		return nil, a
	}
	var out []contract.ResourceQuota
	for _, q := range c.Value {
		if q.Namespace == namespace {
			out = append(out, q)
		}
	}
	a.State = Absent
	if len(out) > 0 {
		a.State = Present
	}
	return out, a
}

func (t *Target) Nodes() (contract.NodePlatforms, Answer) {
	c := t.Profile.Capabilities.NodePlatforms
	return c.Value, t.inventory(contract.SectionNodePlatforms, c.Status, c.EvidenceID, c.Reason, true)
}

func (t *Target) DeviceResource(name string) Answer {
	c := t.Profile.Capabilities.NodePlatforms
	hit := find(c.Value.ExtendedResources, func(s string) bool { return s == name })
	a := t.inventory(contract.SectionNodePlatforms, c.Status, c.EvidenceID, c.Reason, hit != nil)
	if a.State == Absent && strings.HasPrefix(name, evidence.HugePages) {
		a.State, a.Status = Unknown, contract.StatusUnknown
		a.Missing, a.Reason = []string{"nodePlatforms: huge pages are not collected"}, "huge pages of the nodes are not collected"
	}
	return t.overlay(a, contract.DeclareDeviceResource, name)
}

func (t *Target) LoadBalancer() Answer {
	c := t.Profile.Capabilities.LoadBalancer
	a := Answer{State: Unknown, Status: contract.StatusUnknown, Limitations: t.limitations(), Missing: []string{"loadBalancer: unknown"}, Reason: "no implementation evidence was supplied"}
	if c.Status == contract.StatusObserved || c.Status == contract.StatusDeclared {
		if t.stale {
			a.Missing, a.Reason = []string{"loadBalancer: stale"}, t.staleReason
		} else {
			a.Status, a.Missing, a.Reason = c.Status, nil, ""
			a.State = Absent
			if c.Value.Available {
				a.State = Present
			}
		}
		if c.EvidenceID != "" {
			a.Evidence = []string{c.EvidenceID}
		}
	}
	return t.overlay(a, contract.DeclareLoadBalancer, "")
}

func (t *Target) LoadBalancerProvider() string {
	for _, d := range t.active(contract.DeclareLoadBalancer, "") {
		if d.Available && d.Provider != "" {
			return d.Provider
		}
	}
	return ""
}

func (t *Target) Identity(provider string) Answer {
	a := Answer{State: Unknown, Status: contract.StatusUnknown, Limitations: t.limitations(), Missing: []string{"identityIntegration " + provider + ": not declared"}, Reason: "identity integrations are not discovered and none was declared"}
	return t.overlay(a, contract.DeclareIdentity, provider)
}

func (t *Target) Object(k contract.ResourceKey) Answer {
	a := Answer{State: Unknown, Status: contract.StatusUnknown, Limitations: t.limitations(), Missing: []string{"presence of " + k.String() + " on the target: not collected"}, Reason: "the object is not in the supplied manifests and the collector does not read it"}
	return t.overlay(a, contract.DeclareObject, k.String())
}

func (t *Target) API(group, version, kind string) Answer {
	c := t.Profile.Capabilities.APIResources
	coverage := t.CoverageOf(contract.SectionAPIDiscovery)
	a := Answer{State: Unknown, Status: contract.StatusUnknown, Limitations: t.limitations()}
	if c.EvidenceID != "" {
		a.Evidence = []string{c.EvidenceID}
	}
	if t.stale {
		a.Missing, a.Reason = []string{"apiDiscovery: stale"}, t.staleReason
		return a
	}
	if c.Status != contract.StatusObserved && c.Status != contract.StatusDeclared {
		a.Missing, a.Reason = []string{"apiDiscovery: " + string(coverage)}, describe(coverage)
		return a
	}
	gv := version
	if group != "" {
		gv = group + "/" + version
	}
	for _, failed := range c.Value.FailedGroupVersions {
		if failed == gv {
			a.Missing, a.Reason = []string{"apiDiscovery: " + gv + " failed"}, "discovery of this API group version failed"
			return a
		}
	}
	for _, item := range c.Value.GroupVersions {
		if item.Group != group || item.Version != version {
			continue
		}
		a.Status = c.Status
		a.State = Absent
		for _, r := range item.Resources {
			if r.Kind == kind {
				a.State = Present
			}
		}
		return a
	}
	if !c.Value.GroupListComplete {
		a.Missing, a.Reason = []string{"apiDiscovery: group list incomplete"}, "the list of API groups is incomplete"
		return a
	}
	if evidence.BuiltinGroup(group) && t.Profile.Capabilities.ServerVersion.EvidenceID == evidence.SimulationPrefix+string(contract.SectionServerVersion) {
		a.Missing, a.Reason = []string{"apiDiscovery: APIs added by the simulated release"}, "the simulated release can add APIs that the change set does not list"
		return a
	}
	a.Status, a.State = c.Status, Absent
	return a
}

func (t *Target) ServedVersions(group, kind string) []string {
	var out []string
	for _, item := range t.Profile.Capabilities.APIResources.Value.GroupVersions {
		if item.Group != group {
			continue
		}
		for _, r := range item.Resources {
			if r.Kind == kind {
				out = append(out, item.Version)
				break
			}
		}
	}
	sort.Strings(out)
	return out
}

func (t *Target) Scope(group, kind string) contract.Scope {
	for _, item := range t.Profile.Capabilities.APIResources.Value.GroupVersions {
		if item.Group != group {
			continue
		}
		for _, r := range item.Resources {
			if r.Kind == kind {
				if r.Namespaced {
					return contract.ScopeNamespaced
				}
				return contract.ScopeCluster
			}
		}
	}
	return contract.ScopeUnknown
}

func (t *Target) ServerVersion() (major, minor int, a Answer) {
	c := t.Profile.Capabilities.ServerVersion
	a, usable := t.section(contract.SectionServerVersion, c.Status, c.EvidenceID, c.Reason)
	if !usable {
		return 0, 0, a
	}
	major, okMajor := leadingInt(c.Value.Major)
	minor, okMinor := leadingInt(c.Value.Minor)
	if !okMajor || !okMinor {
		a.State, a.Missing, a.Reason = Unknown, []string{"serverVersion: unparseable"}, "the reported server version could not be parsed"
		return 0, 0, a
	}
	a.State = Present
	return major, minor, a
}

func leadingInt(s string) (int, bool) {
	n, digits := 0, 0
	for _, r := range s {
		if r < '0' || r > '9' || digits > 4 {
			break
		}
		n = n*10 + int(r-'0')
		digits++
	}
	return n, digits > 0
}

func (t *Target) active(capability contract.DeclaredCapability, subject string) []contract.Declaration {
	var out []contract.Declaration
	for _, d := range t.Profile.Declarations {
		if d.Capability == capability && d.Subject == subject && !t.expired[d.ID] {
			out = append(out, d)
		}
	}
	return out
}

func (t *Target) overlay(a Answer, capability contract.DeclaredCapability, subject string) Answer {
	declared := t.active(capability, subject)
	if len(declared) == 0 {
		return a
	}
	state := Absent
	if declared[0].Available {
		state = Present
	}
	ids := make([]string, 0, len(declared))
	agree := true
	for _, d := range declared {
		ids = append(ids, d.ID)
		agree = agree && d.Available == declared[0].Available
	}
	merged := Answer{State: state, Status: contract.StatusDeclared, Evidence: ids, Limitations: append(t.limitations(), limitDeclared)}
	if a.Known() {
		merged.Evidence = append(append([]string{}, a.Evidence...), ids...)
		if a.State == state && agree {
			merged.Status = a.Status
			merged.Limitations = a.Limitations
			return merged
		}
		agree = false
	}
	if !agree {
		merged.State = Conflict
		merged.Status = contract.StatusUnknown
		merged.Missing = []string{string(capability) + " " + subject + ": conflicting evidence"}
		merged.Reason = "observed and declared evidence disagree"
		if !a.Known() {
			merged.Reason = "operator declarations disagree with each other"
		}
	}
	return merged
}

type DeclarationStatus struct {
	Index       int
	Declaration contract.Declaration
	Expired     bool
	Answer      Answer
}

func (t *Target) DeclarationStatuses() []DeclarationStatus {
	out := make([]DeclarationStatus, 0, len(t.Profile.Declarations))
	for i, d := range t.Profile.Declarations {
		s := DeclarationStatus{Index: i, Declaration: d, Expired: t.expired[d.ID]}
		if !s.Expired {
			s.Answer = t.resolve(d)
		}
		out = append(out, s)
	}
	return out
}

func (t *Target) resolve(d contract.Declaration) Answer {
	switch d.Capability {
	case contract.DeclareLoadBalancer:
		return t.LoadBalancer()
	case contract.DeclareStorageClass:
		_, a := t.StorageClass(d.Subject)
		return a
	case contract.DeclareIngressClass:
		_, a := t.IngressClass(d.Subject)
		return a
	case contract.DeclareGatewayClass:
		_, a := t.GatewayClass(d.Subject)
		return a
	case contract.DeclareRuntimeClass:
		_, a := t.RuntimeClass(d.Subject)
		return a
	case contract.DeclareDeviceResource:
		return t.DeviceResource(d.Subject)
	case contract.DeclareIdentity:
		return t.Identity(d.Subject)
	}
	return t.overlay(Answer{State: Unknown}, d.Capability, d.Subject)
}

func (t *Target) Resolver() input.ScopeResolver { return t.Scope }
