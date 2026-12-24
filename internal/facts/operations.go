package facts

import (
	"strings"

	"github.com/naman9271/kubetraverse/internal/controllers"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func (t *Target) PriorityClass(k contract.ResourceKey) Answer {
	c := t.Profile.Capabilities.PriorityClasses
	hit := find(c.Value, func(p contract.PriorityClass) bool { return p.Name == k.Name })
	a := t.inventory(contract.SectionPriorityClasses, c.Status, c.EvidenceID, c.Reason, hit != nil)
	return t.overlay(a, contract.DeclareObject, k.String())
}

func (t *Target) Admission() ([]contract.AdmissionControl, Answer) {
	c := t.Profile.Capabilities.AdmissionPolicies
	return c.Value, t.inventory(contract.SectionAdmissionPolicies, c.Status, c.EvidenceID, c.Reason, len(c.Value) > 0)
}

func (t *Target) Controller(name string) (*contract.Controller, Answer) {
	c := t.Profile.Capabilities.Controllers
	hit := find(c.Value, func(p contract.Controller) bool { return p.Name == name })
	return hit, t.inventory(contract.SectionControllers, c.Status, c.EvidenceID, c.Reason, hit != nil)
}

func (t *Target) DeclaredController(subject string) Answer {
	return t.overlay(Answer{State: Unknown, Status: contract.StatusUnknown}, contract.DeclareController, subject)
}

func (t *Target) APIGroup(group string) Answer {
	c := t.Profile.Capabilities.APIResources
	a := Answer{State: Unknown, Status: contract.StatusUnknown, Limitations: t.limitations()}
	if c.EvidenceID != "" {
		a.Evidence = []string{c.EvidenceID}
	}
	if t.stale {
		a.Missing, a.Reason = []string{"apiDiscovery: stale"}, t.staleReason
		return a
	}
	if c.Status != contract.StatusObserved && c.Status != contract.StatusDeclared {
		coverage := t.CoverageOf(contract.SectionAPIDiscovery)
		a.Missing, a.Reason = []string{"apiDiscovery: " + string(coverage)}, describe(coverage)
		return a
	}
	for _, item := range c.Value.GroupVersions {
		if item.Group == group {
			a.Status, a.State = c.Status, Present
			return a
		}
	}
	for _, failed := range c.Value.FailedGroupVersions {
		if strings.HasPrefix(failed, group+"/") {
			a.Missing, a.Reason = []string{"apiDiscovery: " + failed + " failed"}, "the API is registered, but its server did not answer"
			return a
		}
	}
	if !c.Value.GroupListComplete {
		a.Missing, a.Reason = []string{"apiDiscovery: group list incomplete"}, "the list of API groups is incomplete"
		return a
	}
	a.Status, a.State = c.Status, Absent
	return a
}

func (t *Target) ResourceName(group, kind string) string {
	for _, item := range t.Profile.Capabilities.APIResources.Value.GroupVersions {
		if item.Group != group {
			continue
		}
		for _, r := range item.Resources {
			if r.Kind == kind {
				return r.Name
			}
		}
	}
	return ""
}

func (t *Target) PodSecurityExemption(subject string) Answer {
	return t.overlay(Answer{State: Unknown, Status: contract.StatusUnknown}, contract.DeclarePodSecurityExemption, subject)
}

func (t *Target) ExemptUsers() Answer {
	for _, d := range t.Profile.Declarations {
		if d.Capability == contract.DeclarePodSecurityExemption && strings.HasPrefix(d.Subject, "user/") {
			if a := t.PodSecurityExemption(d.Subject); a.State == Present {
				return a
			}
		}
	}
	return Answer{State: Unknown, Status: contract.StatusUnknown}
}

func (t *Target) DefaultPodSecurity() (string, Answer) {
	level, out := "", Answer{State: Unknown, Status: contract.StatusUnknown}
	for _, candidate := range []string{"privileged", "baseline", "restricted"} {
		a := t.overlay(Answer{State: Unknown, Status: contract.StatusUnknown}, contract.DeclarePodSecurityDefault, candidate)
		if a.State != Present {
			continue
		}
		if level != "" {
			out.State, out.Missing, out.Reason = Conflict, []string{"podSecurityDefault: conflicting declarations"}, "operator declarations disagree with each other"
			return "", out
		}
		level, out = candidate, a
	}
	return level, out
}

func (t *Target) NetworkPolicy() Answer {
	c := t.Profile.Capabilities.Controllers
	enforcing := find(c.Value, func(p contract.Controller) bool { return p.Ready > 0 && controllers.EnforcesNetworkPolicy(p.Name) })
	a := t.inventory(contract.SectionControllers, c.Status, c.EvidenceID, c.Reason, enforcing != nil)
	if a.State == Absent {
		a.State, a.Status = Unknown, contract.StatusUnknown
		a.Missing = []string{"networkPolicy enforcement: no recognised implementation observed"}
		a.Reason = "no recognised network plugin with NetworkPolicy support was observed, and some plugins cannot be recognised"
	}
	return t.overlay(a, contract.DeclareNetworkPolicy, "")
}

func (t *Target) ImageRegistry(host string) Answer {
	a := Answer{State: Unknown, Status: contract.StatusUnknown, Limitations: t.limitations(), Missing: []string{"image registry " + host + ": access from the target not declared"}, Reason: "access to image registries is not discovered and none was declared"}
	return t.overlay(a, contract.DeclareImageRegistry, host)
}
