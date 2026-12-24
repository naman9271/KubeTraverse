package profile

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var ErrIntegrity = errors.New("the profile content does not match its recorded digest; review the change and run profile seal")

var versionPattern = regexp.MustCompile(`^0\.1\.\d+$`)

var idPattern = regexp.MustCompile(`^[a-z0-9]([a-z0-9._-]{0,61}[a-z0-9])?$`)

func ValidID(id string) bool { return idPattern.MatchString(id) }

func CheckHeader(body map[string]any, kind string) error {
	got, _ := body["kind"].(string)
	if got != kind {
		if got == "" {
			return fmt.Errorf("expected a %s document, but the file has no kind", kind)
		}
		return fmt.Errorf("expected a document of kind %s, but found kind %s", kind, evidence.SafeText(got))
	}
	version, _ := body["schemaVersion"].(string)
	if !versionPattern.MatchString(version) {
		return fmt.Errorf("schemaVersion %q is not supported; this build reads 0.1.x", evidence.SafeText(version))
	}
	return nil
}

func DecodeInto(body map[string]any, kind string, out any) error {
	if err := CheckHeader(body, kind); err != nil {
		return err
	}
	if err := schema.Validate(kind, body); err != nil {
		return err
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("encode %s: %w", kind, err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(out); err != nil {
		return fmt.Errorf("decode %s: the document does not match the expected structure", kind)
	}
	return nil
}

type Loaded struct {
	Profile  *contract.Profile
	Digest   string
	Verified bool
}

func Load(ctx context.Context, path string) (*Loaded, error) {
	l, err := LoadUnverified(ctx, path)
	if err != nil {
		return nil, err
	}
	if l.Profile.Integrity != nil && !l.Verified {
		return nil, ErrIntegrity
	}
	return l, nil
}

func LoadUnverified(ctx context.Context, path string) (*Loaded, error) {
	body, err := input.ReadDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	return FromDocument(body)
}

func FromDocument(body map[string]any) (*Loaded, error) {
	var p contract.Profile
	if err := DecodeInto(body, contract.KindProfile, &p); err != nil {
		return nil, err
	}
	if err := Check(&p); err != nil {
		return nil, err
	}
	digest, err := evidence.ProfileDigest(&p)
	if err != nil {
		return nil, err
	}
	return &Loaded{Profile: &p, Digest: digest, Verified: p.Integrity != nil && p.Integrity.Digest == digest}, nil
}

type fact struct {
	section    contract.Section
	name       string
	status     contract.FactStatus
	evidenceID string
}

func capabilityFacts(p *contract.Profile) []fact {
	c := p.Capabilities
	return []fact{
		{contract.SectionServerVersion, "serverVersion", c.ServerVersion.Status, c.ServerVersion.EvidenceID},
		{contract.SectionAPIDiscovery, "apiResources", c.APIResources.Status, c.APIResources.EvidenceID},
		{contract.SectionStorageClasses, "storageClasses", c.StorageClasses.Status, c.StorageClasses.EvidenceID},
		{contract.SectionCSIDrivers, "csiDrivers", c.CSIDrivers.Status, c.CSIDrivers.EvidenceID},
		{contract.SectionVolumeSnapshotClasses, "volumeSnapshotClasses", c.VolumeSnapshotClasses.Status, c.VolumeSnapshotClasses.EvidenceID},
		{contract.SectionIngressClasses, "ingressClasses", c.IngressClasses.Status, c.IngressClasses.EvidenceID},
		{contract.SectionGatewayClasses, "gatewayClasses", c.GatewayClasses.Status, c.GatewayClasses.EvidenceID},
		{contract.SectionRuntimeClasses, "runtimeClasses", c.RuntimeClasses.Status, c.RuntimeClasses.EvidenceID},
		{contract.SectionNamespacePolicies, "namespacePolicies", c.NamespacePolicies.Status, c.NamespacePolicies.EvidenceID},
		{contract.SectionNodePlatforms, "nodePlatforms", c.NodePlatforms.Status, c.NodePlatforms.EvidenceID},
		{contract.SectionResourceQuotas, "resourceQuotas", c.ResourceQuotas.Status, c.ResourceQuotas.EvidenceID},
		{contract.SectionAdmissionPolicies, "admissionPolicies", c.AdmissionPolicies.Status, c.AdmissionPolicies.EvidenceID},
		{contract.SectionPriorityClasses, "priorityClasses", c.PriorityClasses.Status, c.PriorityClasses.EvidenceID},
		{contract.SectionControllers, "controllers", c.Controllers.Status, c.Controllers.EvidenceID},
		{"", "loadBalancer", c.LoadBalancer.Status, c.LoadBalancer.EvidenceID},
	}
}

func Check(p *contract.Profile) error {
	var problems []string
	ids := map[string]bool{}
	for _, e := range p.Evidence {
		if ids[e.ID] {
			problems = append(problems, fmt.Sprintf("evidence ID %q is used more than once", e.ID))
		}
		ids[e.ID] = true
	}
	declared := map[string]bool{}
	for _, d := range p.Declarations {
		if declared[d.ID] {
			problems = append(problems, fmt.Sprintf("declaration ID %q is used more than once", d.ID))
		}
		declared[d.ID] = true
		if !ids[d.ID] {
			problems = append(problems, fmt.Sprintf("declaration %q has no evidence record", d.ID))
		}
	}
	for _, f := range capabilityFacts(p) {
		known := f.status != contract.StatusUnknown && f.status != ""
		if known && !ids[f.evidenceID] {
			problems = append(problems, fmt.Sprintf("capability %s refers to an evidence record that does not exist", f.name))
		}
		if f.section == "" {
			continue
		}
		coverage, ok := p.Coverage[f.section]
		if !ok {
			coverage = contract.CoverageNotCollected
		}
		switch {
		case coverage.Conclusive() && !known:
			problems = append(problems, fmt.Sprintf("coverage of %s is %s, but the capability is unknown", f.section, coverage))
		case !coverage.Conclusive() && coverage != contract.CoveragePartial && known:
			problems = append(problems, fmt.Sprintf("coverage of %s is %s, but the capability claims to be %s", f.section, coverage, f.status))
		}
	}
	if v := p.Capabilities.APIResources.Value; p.Coverage[contract.SectionAPIDiscovery] == contract.CoverageComplete && (!v.GroupListComplete || len(v.FailedGroupVersions) > 0) {
		problems = append(problems, "coverage of apiDiscovery is complete, but discovery lists failures")
	}
	if len(problems) > 0 {
		return fmt.Errorf("the profile is inconsistent: %s", evidence.SafeText(strings.Join(problems, "; ")))
	}
	return nil
}

func LoadDeclarations(ctx context.Context, path string) ([]contract.Declaration, error) {
	body, err := input.ReadDocument(ctx, path)
	if err != nil {
		return nil, err
	}
	var d contract.Declarations
	if err := DecodeInto(body, contract.KindDeclarations, &d); err != nil {
		return nil, err
	}
	return d.Declarations, nil
}

func Merge(p *contract.Profile, declarations []contract.Declaration) (*contract.Profile, error) {
	merged := *p
	merged.Declarations = append([]contract.Declaration{}, p.Declarations...)
	merged.Evidence = append([]contract.EvidenceRecord{}, p.Evidence...)
	for _, d := range declarations {
		merged.Declarations = append(merged.Declarations, d)
		merged.Evidence = append(merged.Evidence, contract.EvidenceRecord{
			ID:         d.ID,
			Source:     contract.SourceDeclaration,
			Locator:    "declaration:" + string(d.Capability),
			ObservedAt: d.DeclaredAt,
			Redaction:  "operator supplied",
		})
	}
	if err := Check(&merged); err != nil {
		return nil, err
	}
	if err := evidence.SealProfile(&merged); err != nil {
		return nil, err
	}
	return &merged, nil
}

func Seal(p *contract.Profile) (*contract.Profile, error) {
	sealed := *p
	if err := Check(&sealed); err != nil {
		return nil, err
	}
	if err := evidence.SealProfile(&sealed); err != nil {
		return nil, err
	}
	return &sealed, nil
}
