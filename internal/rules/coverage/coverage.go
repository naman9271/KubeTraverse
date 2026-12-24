package coverage

import (
	"strconv"

	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/internal/rules/compute"
	"github.com/naman9271/kubetraverse/internal/rules/storage"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-EVID-001", Version: "1", Category: "evidence", Priority: "P0",
			Title: "Evidence is complete and fresh enough for this input",
			Doc: rules.Doc{
				Problem:     "A result is only as good as the evidence behind it, and gaps are easy to mistake for success.",
				AppliesTo:   "Every coverage section that the supplied manifests depend on, the collection time, and every declaration with an expiry.",
				Fields:      []string{"/coverage/*", "/collectedAt", "/declarations/*"},
				Evidence:    "Coverage states, timestamps and the configured maximum evidence age.",
				Semantics:   "Passes per section when coverage is conclusive. Unknown with a warning when a section is partial, forbidden, unavailable or not collected, when the profile is stale, or when a declaration has expired.",
				Limitations: []string{"Fresh evidence can still be out of date a moment later.", "Resource quotas, nodes and controllers are judged only when their collection was asked for or a manifest depends on them."},
				Remediation: "Collect the snapshot again with sufficient read permissions, or renew the declaration.",
				References:  []string{"https://kubernetes.io/docs/reference/access-authn-authz/rbac/"},
			},
			Evaluate: completeness,
		},
		{
			ID: "KT-EVID-002", Version: "1", Category: "evidence", Priority: "P1",
			Title: "Observed and declared evidence agree",
			Doc: rules.Doc{
				Problem:     "A declaration that contradicts an observation usually means that one of the two is out of date.",
				AppliesTo:   "Every active declaration in the target profile.",
				Fields:      []string{"/declarations/*"},
				Evidence:    "Observed inventories and operator declarations.",
				Semantics:   "Unknown with a warning when the two disagree; every rule that depends on the fact is unknown as well. Passes when they agree or when nothing contradicts the declaration.",
				Limitations: []string{"Neither side is preferred automatically."},
				Remediation: "Collect the evidence again and correct or remove the declaration.",
			},
			Evaluate: conflicts,
		},
	}
}

func resource(t *facts.Target) contract.ResourceKey {
	return contract.ResourceKey{Group: "kubetraverse", Version: contract.SchemaVersion, Kind: contract.KindProfile, Name: t.ID()}
}

func needed(ctx *rules.Context) []contract.Section {
	want := map[contract.Section]bool{contract.SectionServerVersion: true, contract.SectionAPIDiscovery: true}
	if len(ctx.Graph.Claims) > 0 {
		want[contract.SectionStorageClasses] = true
	}
	if storage.UsesDrivers(ctx) {
		want[contract.SectionCSIDrivers] = true
	}
	if len(ctx.Graph.Workloads) > 0 {
		want[contract.SectionNamespacePolicies] = true
		for _, optional := range []contract.Section{contract.SectionResourceQuotas, contract.SectionNodePlatforms} {
			want[optional] = ctx.Target.CoverageOf(optional) != contract.CoverageNotCollected
		}
	}
	for _, optional := range []contract.Section{contract.SectionAdmissionPolicies, contract.SectionControllers} {
		want[optional] = len(ctx.Graph.Objects) > 0 && ctx.Target.CoverageOf(optional) != contract.CoverageNotCollected
	}
	if storage.PinsVolumes(ctx) {
		want[contract.SectionNodePlatforms] = true
	}
	for _, w := range ctx.Graph.Workloads {
		if compute.UsesNodes(w) {
			want[contract.SectionNodePlatforms] = true
			break
		}
	}
	for _, o := range ctx.Graph.Objects {
		if o.Key.Kind == "Ingress" {
			want[contract.SectionIngressClasses] = true
		}
	}
	for _, e := range ctx.Graph.Edges {
		switch e.Relation {
		case graph.RelPriorityClass:
			want[contract.SectionPriorityClasses] = want[contract.SectionPriorityClasses] || ctx.Target.CoverageOf(contract.SectionPriorityClasses) != contract.CoverageNotCollected
		case graph.RelRuntimeClass:
			want[contract.SectionRuntimeClasses] = true
		case graph.RelGatewayClass:
			want[contract.SectionGatewayClasses] = true
		case graph.RelSnapshotClass:
			want[contract.SectionVolumeSnapshotClasses] = true
		}
	}
	var out []contract.Section
	for _, s := range contract.Sections() {
		if want[s] {
			out = append(out, s)
		}
	}
	return out
}

func evidenceFor(ctx *rules.Context, s contract.Section) []string {
	c := ctx.Target.Profile.Capabilities
	id := map[contract.Section]string{
		contract.SectionServerVersion:         c.ServerVersion.EvidenceID,
		contract.SectionAPIDiscovery:          c.APIResources.EvidenceID,
		contract.SectionStorageClasses:        c.StorageClasses.EvidenceID,
		contract.SectionCSIDrivers:            c.CSIDrivers.EvidenceID,
		contract.SectionNamespacePolicies:     c.NamespacePolicies.EvidenceID,
		contract.SectionIngressClasses:        c.IngressClasses.EvidenceID,
		contract.SectionRuntimeClasses:        c.RuntimeClasses.EvidenceID,
		contract.SectionGatewayClasses:        c.GatewayClasses.EvidenceID,
		contract.SectionVolumeSnapshotClasses: c.VolumeSnapshotClasses.EvidenceID,
		contract.SectionNodePlatforms:         c.NodePlatforms.EvidenceID,
		contract.SectionResourceQuotas:        c.ResourceQuotas.EvidenceID,
		contract.SectionAdmissionPolicies:     c.AdmissionPolicies.EvidenceID,
		contract.SectionPriorityClasses:       c.PriorityClasses.EvidenceID,
		contract.SectionControllers:           c.Controllers.EvidenceID,
	}[s]
	if id == "" {
		return nil
	}
	return []string{id}
}

func completeness(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	id := resource(ctx.Target)
	for _, s := range needed(ctx) {
		c := ctx.Target.CoverageOf(s)
		field := "/coverage/" + string(s)
		var r rules.Result
		if c.Conclusive() {
			r = rules.Pass(nil, field, "Coverage of %s is %s.", s, c)
		} else {
			r = rules.Unknown(rules.Warning, nil, field, "Coverage of %s is %s, so results that depend on it can be unknown.", s, c)
			r.Missing = append(r.Missing, string(s)+": "+string(c))
			r.Remediation = "Collect this section again with a role that may read it."
		}
		r.Resource = id
		r.Evidence = evidenceFor(ctx, s)
		r.Requirement = "evidence section " + string(s)
		out = append(out, r)
	}
	var fresh rules.Result
	records := append(evidenceFor(ctx, contract.SectionServerVersion), evidenceFor(ctx, contract.SectionAPIDiscovery)...)
	if len(records) == 0 {
		fresh = rules.Unknown(rules.Warning, nil, "/collectedAt", "The profile holds no evidence records, so its collection time describes nothing.")
		fresh.Missing = append(fresh.Missing, "evidence records")
		fresh.Remediation = "Collect a new snapshot of the target."
	} else if stale, why := ctx.Target.Stale(); stale {
		fresh = rules.Unknown(rules.Warning, nil, "/collectedAt", "The profile is not usable as current evidence: %s. Every observation from it is treated as unknown.", why)
		fresh.Missing = append(fresh.Missing, "fresh profile")
		fresh.Remediation = "Collect a new snapshot of the target."
	} else if ctx.Target.MaxAge > 0 {
		fresh = rules.Pass(nil, "/collectedAt", "The profile is within the allowed maximum age.")
	} else {
		fresh = rules.Pass(nil, "/collectedAt", "The profile has a valid collection time.").Limit("No maximum evidence age was configured, so age was not judged.")
	}
	fresh.Resource = id
	fresh.Evidence = records
	fresh.Requirement = "evidence freshness"
	out = append(out, fresh)
	for _, d := range ctx.Target.DeclarationStatuses() {
		if d.Declaration.ExpiresAt == "" {
			continue
		}
		field := "/declarations/" + strconv.Itoa(d.Index) + "/expiresAt"
		var r rules.Result
		if d.Expired {
			r = rules.Unknown(rules.Warning, nil, field, "Declaration %q has expired and was ignored.", d.Declaration.ID)
			r.Missing = append(r.Missing, "declaration "+d.Declaration.ID+": expired")
			r.Remediation = "Confirm the fact again and renew the declaration, or remove it."
		} else {
			r = rules.Pass(nil, field, "Declaration %q has not expired.", d.Declaration.ID)
		}
		r.Resource = id
		r.Evidence = []string{d.Declaration.ID}
		r.Requirement = "declaration " + d.Declaration.ID
		out = append(out, r)
	}
	return out
}

func conflicts(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, d := range ctx.Target.DeclarationStatuses() {
		if d.Expired {
			continue
		}
		field := "/declarations/" + strconv.Itoa(d.Index)
		subject := string(d.Declaration.Capability)
		if d.Declaration.Subject != "" {
			subject += " " + d.Declaration.Subject
		}
		var r rules.Result
		if d.Answer.State == facts.Conflict {
			r = rules.Unknown(rules.Warning, nil, field, "Evidence about %s is contradictory: %s. Both records are kept and dependent results are unknown.", subject, d.Answer.Reason).With(d.Answer)
			r.Remediation = "Collect the evidence again and correct or remove the declaration."
		} else {
			r = rules.Pass(nil, field, "Nothing contradicts the declaration about %s.", subject)
			r.Evidence = []string{d.Declaration.ID}
		}
		r.Resource = resource(ctx.Target)
		r.Requirement = "consistent evidence for " + subject
		out = append(out, r)
	}
	return out
}
