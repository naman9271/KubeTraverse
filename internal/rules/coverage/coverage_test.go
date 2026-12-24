package coverage_test

import (
	"strings"
	"testing"
	"time"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const claim = "apiVersion: v1\nkind: PersistentVolumeClaim\nmetadata: {name: c}\nspec: {storageClassName: local-path, accessModes: [ReadWriteOnce]}\n"

func byField(r *contract.Report, field string) *contract.Finding {
	for _, f := range testkit.Findings(r, "KT-EVID-001") {
		if f.Field == field {
			return &f
		}
	}
	return nil
}

func TestCoverageIsJudgedOnlyWhereNeeded(t *testing.T) {
	p := testkit.Profile(t, testkit.Cover(contract.SectionStorageClasses, contract.CoverageForbidden), testkit.Cover(contract.SectionIngressClasses, contract.CoverageForbidden))
	r := testkit.Assess(t, claim, assess.Options{}, p)
	if f := byField(r, "/coverage/storageClasses"); f == nil || f.Outcome != contract.OutcomeUnknown {
		t.Errorf("want unknown for storageClasses, got %+v", f)
	}
	if f := byField(r, "/coverage/ingressClasses"); f != nil {
		t.Errorf("ingress coverage is irrelevant for this input: %+v", f)
	}
}

func TestOptionalSectionsAreJudgedWhenUsed(t *testing.T) {
	plain := "apiVersion: v1\nkind: Pod\nmetadata: {name: p}\nspec: {containers: [{name: main, image: x}]}\n"
	pinned := strings.Replace(plain, "spec: {", "spec: {nodeSelector: {kubernetes.io/arch: arm64}, ", 1)
	cover := testkit.Cover
	for _, c := range []struct {
		name, manifests string
		mod             testkit.Mod
		field           string
		want            bool
	}{
		{"nodes unused", plain, cover(contract.SectionNodePlatforms, contract.CoverageNotCollected), "/coverage/nodePlatforms", false},
		{"nodes used", pinned, cover(contract.SectionNodePlatforms, contract.CoverageNotCollected), "/coverage/nodePlatforms", true},
		{"quotas not asked for", plain, cover(contract.SectionResourceQuotas, contract.CoverageNotCollected), "/coverage/resourceQuotas", false},
		{"quotas forbidden", plain, cover(contract.SectionResourceQuotas, contract.CoverageForbidden), "/coverage/resourceQuotas", true},
	} {
		f := byField(testkit.Assess(t, c.manifests, assess.Options{}, testkit.Profile(t, c.mod)), c.field)
		if (f != nil) != c.want || f != nil && f.Outcome != contract.OutcomeUnknown {
			t.Errorf("%s: got %+v", c.name, f)
		}
	}
}

func TestStaleProfileDowngradesObservations(t *testing.T) {
	r := testkit.Assess(t, claim, assess.Options{MaxAge: time.Hour}, testkit.Profile(t))
	if f := byField(r, "/collectedAt"); f == nil || f.Outcome != contract.OutcomeUnknown || !strings.Contains(f.Message, "older than") {
		t.Fatalf("want a stale finding, got %+v", f)
	}
	if got := testkit.Verdict(testkit.One(t, r, "KT-STOR-001")); got != "unknown/warning" {
		t.Errorf("stale evidence must not confirm a class, got %s", got)
	}
	if !r.Targets[0].Stale {
		t.Error("target summary is not marked stale")
	}
}

func TestFreshProfile(t *testing.T) {
	r := testkit.Assess(t, claim, assess.Options{MaxAge: 24 * time.Hour}, testkit.Profile(t))
	if f := byField(r, "/collectedAt"); f == nil || f.Outcome != contract.OutcomePass {
		t.Fatalf("want pass, got %+v", f)
	}
}

func TestFutureCollectionTime(t *testing.T) {
	r := testkit.Assess(t, claim, assess.Options{Now: testkit.Now.Add(-24 * time.Hour)}, testkit.Profile(t))
	if f := byField(r, "/collectedAt"); f == nil || f.Outcome != contract.OutcomeUnknown {
		t.Fatalf("want unknown, got %+v", f)
	}
}

func TestExpiredDeclaration(t *testing.T) {
	p := testkit.Profile(t, testkit.Declare(contract.Declaration{Capability: contract.DeclareLoadBalancer, Available: true, ExpiresAt: "2026-12-01T00:00:00Z"}))
	r := testkit.Assess(t, claim, assess.Options{}, p)
	if f := byField(r, "/declarations/0/expiresAt"); f == nil || f.Outcome != contract.OutcomeUnknown {
		t.Fatalf("want unknown, got %+v", f)
	}
}

func TestConflicts(t *testing.T) {
	declare := func(available bool) []testkit.Mod {
		return []testkit.Mod{testkit.Declare(contract.Declaration{Capability: contract.DeclareStorageClass, Subject: "local-path", Available: available})}
	}
	testkit.Run(t, "KT-EVID-002", []testkit.Case{
		{Name: "conflict", Manifests: claim, Profile: declare(false), Want: "unknown/warning"},
		{Name: "agreement", Manifests: claim, Profile: declare(true), Want: "pass"},
		{Name: "no declarations", Manifests: claim, Want: "none"},
	})
}

func TestConflictCitesBothSources(t *testing.T) {
	p := testkit.Profile(t, testkit.Declare(contract.Declaration{ID: "decl-lp", Capability: contract.DeclareStorageClass, Subject: "local-path", Available: false}))
	f := testkit.One(t, testkit.Assess(t, claim, assess.Options{}, p), "KT-STOR-001")
	cited := strings.Join(f.EvidenceIDs, " ")
	if f.Outcome != contract.OutcomeUnknown || !strings.Contains(cited, "ev-storage") || !strings.Contains(cited, "decl-lp") {
		t.Fatalf("want unknown with both sources, got %s citing %s", f.Outcome, cited)
	}
}
