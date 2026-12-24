package testkit

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/profile"
	"github.com/naman9271/kubetraverse/internal/schema"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const Collected = "2026-12-20T10:00:00Z"

var Now = time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

type Mod func(*contract.Profile)

func Root() string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Dir(filepath.Dir(filepath.Dir(file)))
}

func Path(parts ...string) string { return filepath.Join(append([]string{Root()}, parts...)...) }

func observed[T any](id string, value T) contract.Capability[T] {
	return contract.Capability[T]{Status: contract.StatusObserved, EvidenceID: id, Value: value}
}

func resources(namespaced bool, kinds ...string) []contract.APIResource {
	out := make([]contract.APIResource, 0, len(kinds))
	for _, k := range kinds {
		out = append(out, contract.APIResource{Name: strings.ToLower(k) + "s", Kind: k, Namespaced: namespaced})
	}
	return out
}

func gv(group, version string, namespaced bool, kinds ...string) contract.APIGroupVersion {
	return contract.APIGroupVersion{Group: group, Version: version, Resources: resources(namespaced, kinds...)}
}

func APIs() []contract.APIGroupVersion {
	core := gv("", "v1", true, "ConfigMap", "PersistentVolumeClaim", "Pod", "Secret", "Service", "ServiceAccount", "ResourceQuota", "ReplicationController")
	core.Resources = append(core.Resources, resources(false, "Namespace", "Node", "PersistentVolume")...)
	return []contract.APIGroupVersion{
		core,
		gv("apiextensions.k8s.io", "v1", false, "CustomResourceDefinition"),
		gv("apps", "v1", true, "DaemonSet", "Deployment", "ReplicaSet", "StatefulSet"),
		gv("autoscaling", "v2", true, "HorizontalPodAutoscaler"),
		gv("batch", "v1", true, "CronJob", "Job"),
		{Group: "networking.k8s.io", Version: "v1", Resources: append(resources(true, "Ingress", "NetworkPolicy"), resources(false, "IngressClass")...)},
		gv("node.k8s.io", "v1", false, "RuntimeClass"),
		gv("storage.k8s.io", "v1", false, "CSIDriver", "StorageClass"),
	}
}

func Profile(t testing.TB, mods ...Mod) *profile.Loaded {
	t.Helper()
	p := &contract.Profile{
		SchemaVersion:    contract.SchemaVersion,
		Kind:             contract.KindProfile,
		ProfileID:        "target",
		Origin:           contract.OriginObserved,
		CollectedAt:      Collected,
		CollectorVersion: "0.1.0",
		Scope:            contract.ProfileScope{Namespaces: []string{"demo"}},
		Coverage:         map[contract.Section]contract.Coverage{},
		Redaction:        map[string]string{"credentials": "excluded"},
	}
	for _, s := range contract.Sections() {
		p.Coverage[s] = contract.CoverageComplete
	}
	c := &p.Capabilities
	c.ServerVersion = observed("ev-server", contract.ServerVersion{Major: "1", Minor: "37", GitVersion: "v1.37.0"})
	c.APIResources = observed("ev-api", contract.APIResources{GroupListComplete: true, GroupVersions: APIs()})
	c.StorageClasses = observed("ev-storage", []contract.StorageClass{{Name: "local-path", Provisioner: "rancher.io/local-path", Default: true}})
	c.CSIDrivers = observed("ev-csi", []contract.CSIDriver{})
	c.VolumeSnapshotClasses = observed("ev-snapshot", []contract.VolumeSnapshotClass{})
	c.IngressClasses = observed("ev-ingress", []contract.IngressClass{{Name: "traefik", Controller: "traefik.io/ingress-controller", Default: true}})
	c.GatewayClasses = observed("ev-gateway", []contract.GatewayClass{})
	c.RuntimeClasses = observed("ev-runtime", []contract.RuntimeClass{{Name: "gvisor", Handler: "runsc"}})
	c.NamespacePolicies = observed("ev-namespaces", []contract.NamespacePolicy{{Name: "demo", Present: true, PodSecurity: map[string]string{"enforce": "baseline"}}})
	c.NodePlatforms = observed("ev-nodes", contract.NodePlatforms{
		Platforms:    []contract.Platform{{OS: "linux", Architecture: "amd64"}},
		TopologyKeys: []contract.TopologyFact{{Key: "kubernetes.io/hostname", DistinctValues: 2}},
	})
	c.ResourceQuotas = observed("ev-quotas", []contract.ResourceQuota{})
	c.LoadBalancer = contract.Capability[contract.LoadBalancer]{Status: contract.StatusUnknown, Reason: "implementation not independently verified"}
	c.AdmissionPolicies = observed("ev-admission", []contract.AdmissionControl{})
	c.PriorityClasses = observed("ev-priority", []contract.PriorityClass{{Name: "system-cluster-critical"}, {Name: "system-node-critical"}})
	c.Controllers = observed("ev-controllers", []contract.Controller{{Name: "local-path-provisioner", Kind: "Deployment", Desired: 1, Ready: 1}, {Name: "traefik", Kind: "Deployment", Desired: 1, Ready: 1}})
	for i, id := range []string{"ev-server", "ev-api", "ev-storage", "ev-csi", "ev-snapshot", "ev-ingress", "ev-gateway", "ev-runtime", "ev-namespaces", "ev-nodes", "ev-quotas", "ev-admission", "ev-priority", "ev-controllers"} {
		p.Evidence = append(p.Evidence, contract.EvidenceRecord{ID: id, Source: contract.SourceKubernetesAPI, Locator: string(contract.Sections()[i]), ObservedAt: Collected, ToolVersion: "0.1.0"})
	}
	for _, m := range mods {
		m(p)
	}
	return Seal(t, p)
}

func Seal(t testing.TB, p *contract.Profile) *profile.Loaded {
	t.Helper()
	if err := evidence.SealProfile(p); err != nil {
		t.Fatalf("seal profile: %v", err)
	}
	if err := profile.Check(p); err != nil {
		t.Fatalf("test profile is invalid: %v", err)
	}
	return &profile.Loaded{Profile: p, Digest: p.Integrity.Digest, Verified: true}
}

func Cover(s contract.Section, c contract.Coverage) Mod {
	return func(p *contract.Profile) {
		p.Coverage[s] = c
		if c == contract.CoverageComplete || c == contract.CoveragePartial || c == contract.CoverageNotServed {
			return
		}
		caps := &p.Capabilities
		switch s {
		case contract.SectionServerVersion:
			caps.ServerVersion = contract.Capability[contract.ServerVersion]{Status: contract.StatusUnknown, EvidenceID: "ev-server"}
		case contract.SectionAPIDiscovery:
			caps.APIResources = contract.Capability[contract.APIResources]{Status: contract.StatusUnknown, EvidenceID: "ev-api"}
		case contract.SectionStorageClasses:
			caps.StorageClasses = contract.Capability[[]contract.StorageClass]{Status: contract.StatusUnknown, EvidenceID: "ev-storage"}
		case contract.SectionVolumeSnapshotClasses:
			caps.VolumeSnapshotClasses = contract.Capability[[]contract.VolumeSnapshotClass]{Status: contract.StatusUnknown, EvidenceID: "ev-snapshot"}
		case contract.SectionIngressClasses:
			caps.IngressClasses = contract.Capability[[]contract.IngressClass]{Status: contract.StatusUnknown, EvidenceID: "ev-ingress"}
		case contract.SectionGatewayClasses:
			caps.GatewayClasses = contract.Capability[[]contract.GatewayClass]{Status: contract.StatusUnknown, EvidenceID: "ev-gateway"}
		case contract.SectionRuntimeClasses:
			caps.RuntimeClasses = contract.Capability[[]contract.RuntimeClass]{Status: contract.StatusUnknown, EvidenceID: "ev-runtime"}
		case contract.SectionNamespacePolicies:
			caps.NamespacePolicies = contract.Capability[[]contract.NamespacePolicy]{Status: contract.StatusUnknown, EvidenceID: "ev-namespaces"}
		case contract.SectionNodePlatforms:
			caps.NodePlatforms = contract.Capability[contract.NodePlatforms]{Status: contract.StatusUnknown, EvidenceID: "ev-nodes"}
		case contract.SectionResourceQuotas:
			caps.ResourceQuotas = contract.Capability[[]contract.ResourceQuota]{Status: contract.StatusUnknown, EvidenceID: "ev-quotas"}
		case contract.SectionAdmissionPolicies:
			caps.AdmissionPolicies = contract.Capability[[]contract.AdmissionControl]{Status: contract.StatusUnknown, EvidenceID: "ev-admission"}
		case contract.SectionPriorityClasses:
			caps.PriorityClasses = contract.Capability[[]contract.PriorityClass]{Status: contract.StatusUnknown, EvidenceID: "ev-priority"}
		case contract.SectionControllers:
			caps.Controllers = contract.Capability[[]contract.Controller]{Status: contract.StatusUnknown, EvidenceID: "ev-controllers"}
		case contract.SectionCSIDrivers:
			caps.CSIDrivers = contract.Capability[[]contract.CSIDriver]{Status: contract.StatusUnknown, EvidenceID: "ev-csi"}
		}
	}
}

func ID(id string) Mod { return func(p *contract.Profile) { p.ProfileID = id } }

func StorageClasses(classes ...contract.StorageClass) Mod {
	return func(p *contract.Profile) {
		p.Capabilities.StorageClasses.Value = append([]contract.StorageClass{}, classes...)
	}
}

func IngressClasses(classes ...contract.IngressClass) Mod {
	return func(p *contract.Profile) {
		p.Capabilities.IngressClasses.Value = append([]contract.IngressClass{}, classes...)
	}
}

func Serve(group, version string, namespaced bool, kinds ...string) Mod {
	return func(p *contract.Profile) {
		v := &p.Capabilities.APIResources.Value
		v.GroupVersions = append(v.GroupVersions, gv(group, version, namespaced, kinds...))
	}
}

func FailGroup(gv string) Mod {
	return func(p *contract.Profile) {
		v := &p.Capabilities.APIResources.Value
		v.FailedGroupVersions = append(v.FailedGroupVersions, gv)
		p.Coverage[contract.SectionAPIDiscovery] = contract.CoveragePartial
	}
}

func Declare(d contract.Declaration) Mod {
	return func(p *contract.Profile) {
		if d.Reason == "" {
			d.Reason = "confirmed by the target operator"
		}
		if d.Source == "" {
			d.Source = "platform-team"
		}
		if d.ID == "" {
			d.ID = "decl-test"
		}
		if d.DeclaredAt == "" {
			d.DeclaredAt = Collected
		}
		p.Declarations = append(p.Declarations, d)
		p.Evidence = append(p.Evidence, contract.EvidenceRecord{ID: d.ID, Source: contract.SourceDeclaration, Locator: "declaration:" + string(d.Capability), ObservedAt: d.DeclaredAt})
	}
}

func Bundle(t testing.TB, manifests string) *input.Bundle {
	t.Helper()
	b, err := input.Load(context.Background(), input.Options{Path: "-", Stdin: strings.NewReader(manifests)})
	if err != nil {
		t.Fatalf("load manifests: %v", err)
	}
	return b
}

func Assess(t testing.TB, manifests string, opts assess.Options, targets ...*profile.Loaded) *contract.Report {
	t.Helper()
	opts.Bundle = Bundle(t, manifests)
	opts.Targets = targets
	if opts.Now.IsZero() {
		opts.Now = Now
	}
	if opts.Namespace == "" {
		opts.Namespace = "demo"
	}
	r, err := assess.Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("assess: %v", err)
	}
	if err := schema.Validate(contract.KindReport, r); err != nil {
		t.Fatalf("the report does not match its schema: %v", err)
	}
	return r
}

func Findings(r *contract.Report, rule string) []contract.Finding {
	var out []contract.Finding
	for _, f := range r.Findings {
		if f.RuleID == rule {
			out = append(out, f)
		}
	}
	return out
}

func One(t testing.TB, r *contract.Report, rule string) contract.Finding {
	t.Helper()
	found := Findings(r, rule)
	if len(found) != 1 {
		t.Fatalf("%s: want exactly one finding, got %d: %+v", rule, len(found), found)
	}
	return found[0]
}

func Verdict(f contract.Finding) string {
	if f.Outcome == contract.OutcomePass {
		return "pass"
	}
	return string(f.Outcome) + "/" + string(f.Severity)
}

type Case struct {
	Name      string
	Manifests string
	Profile   []Mod
	Source    []Mod
	Options   assess.Options
	Want      string
	Contains  string
	Field     string
}

func Run(t *testing.T, rule string, cases []Case) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			opts := c.Options
			if c.Source != nil {
				opts.Source = Profile(t, append([]Mod{ID("source")}, c.Source...)...)
			}
			r := Assess(t, c.Manifests, opts, Profile(t, c.Profile...))
			if c.Want == "none" {
				if found := Findings(r, rule); len(found) != 0 {
					t.Fatalf("want no findings, got %+v", found)
				}
				return
			}
			f := One(t, r, rule)
			if got := Verdict(f); got != c.Want {
				t.Fatalf("want %s, got %s: %s", c.Want, got, f.Message)
			}
			if !strings.Contains(f.Message, c.Contains) {
				t.Errorf("message %q does not mention %q", f.Message, c.Contains)
			}
			if c.Field != "" && f.Field != c.Field {
				t.Errorf("want field %s, got %s", c.Field, f.Field)
			}
			if f.Outcome == contract.OutcomeUnknown && len(f.MissingEvidence) == 0 {
				t.Error("unknown finding does not name the missing evidence")
			}
			if f.Outcome != contract.OutcomePass && f.Remediation == "" {
				t.Error("finding has no remediation")
			}
			if len(f.EvidenceIDs) == 0 {
				t.Error("finding cites no evidence")
			}
		})
	}
}

func Read(t testing.TB, parts ...string) []byte {
	t.Helper()
	raw, err := os.ReadFile(Path(parts...))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func WriteKubeconfig(t testing.TB, server string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kubeconfig")
	text := "apiVersion: v1\nkind: Config\ncurrent-context: wrong\nclusters: [{name: c, cluster: {server: \"" + server + "\"}}]\nusers: [{name: u, user: {token: canary-token}}]\ncontexts: [{name: test, context: {cluster: c, user: u}}, {name: wrong, context: {cluster: c, user: u}}]\n"
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
