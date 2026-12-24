package external_test

import (
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func pod(image string) string {
	return "apiVersion: v1\nkind: Pod\nmetadata: {name: p, namespace: demo}\nspec: {containers: [{name: main, image: \"" + image + "\"}]}\n"
}

func imported(edit func(*contract.ExternalEvidence)) assess.Options {
	x := &contract.ExternalEvidence{
		SchemaVersion: contract.SchemaVersion, Kind: contract.KindExternal, ID: "run-1",
		Producer: contract.ExternalProducer{Name: "conformance", Version: "1"}, RecordedAt: testkit.Collected,
		Scope: contract.ExternalScope{Description: "a disposable cluster"},
	}
	edit(x)
	return assess.Options{External: []*contract.ExternalEvidence{x}}
}

func TestImportedTests(t *testing.T) {
	manifest := pod("x")
	o := testkit.Bundle(t, manifest).Objects[0]
	digest, err := o.Digest()
	if err != nil {
		t.Fatal(err)
	}
	result := func(outcome contract.ExternalOutcome, edit func(*contract.ExternalEvidence)) assess.Options {
		return imported(func(x *contract.ExternalEvidence) {
			key := o.Key
			x.Results = []contract.ExternalResult{{Type: contract.ExternalWorkload, Resource: &key, ObjectDigest: digest, Outcome: outcome, Reason: "ImagePullBackOff."}}
			if edit != nil {
				edit(x)
			}
		})
	}
	old := result(contract.ExternalPassed, nil)
	old.MaxAge = 1
	testkit.Run(t, "KT-EVID-003", []testkit.Case{
		{Name: "no evidence", Manifests: manifest, Want: "none"},
		{Name: "passed", Manifests: manifest, Options: result(contract.ExternalPassed, nil), Want: "pass"},
		{Name: "failed", Manifests: manifest, Options: result(contract.ExternalFailed, nil), Want: "fail/warning", Contains: "ImagePullBackOff"},
		{Name: "inconclusive", Manifests: manifest, Options: result(contract.ExternalInconclusive, nil), Want: "unknown/information"},
		{Name: "other content", Manifests: manifest, Options: result(contract.ExternalPassed, func(x *contract.ExternalEvidence) { x.Results[0].ObjectDigest = "sha256:0" }), Want: "unknown/information", Contains: "different object content"},
		{Name: "other profile version", Manifests: manifest, Options: result(contract.ExternalPassed, func(x *contract.ExternalEvidence) { x.Scope.ProfileDigest = "sha256:0" }), Want: "unknown/information", Contains: "different version"},
		{Name: "too old", Manifests: manifest, Options: old, Want: "unknown/information", Contains: "maximum evidence age"},
		{Name: "recorded in the future", Manifests: manifest, Options: result(contract.ExternalPassed, func(x *contract.ExternalEvidence) { x.RecordedAt = "2030-01-01T00:00:00Z" }), Want: "unknown/information"},
		{Name: "later result wins", Manifests: manifest, Options: result(contract.ExternalPassed, func(x *contract.ExternalEvidence) {
			failed := x.Results[0]
			failed.Outcome = contract.ExternalFailed
			x.Results = append(x.Results, failed)
		}), Want: "fail/warning"},
	})
}

func TestImages(t *testing.T) {
	ecr := "123456789012.dkr.ecr.eu-west-1.amazonaws.com/shop/web:1"
	registry := func(available bool) testkit.Mod {
		return testkit.Declare(contract.Declaration{Capability: contract.DeclareImageRegistry, Subject: "123456789012.dkr.ecr.eu-west-1.amazonaws.com", Available: available})
	}
	checked := func(outcome contract.ExternalOutcome, architectures ...string) assess.Options {
		return imported(func(x *contract.ExternalEvidence) {
			r := contract.ExternalResult{Type: contract.ExternalImage, Image: "ghcr.io/shop/web:1", Outcome: outcome, Reason: "manifest unknown"}
			for _, a := range architectures {
				r.Platforms = append(r.Platforms, contract.Platform{OS: "linux", Architecture: a})
			}
			x.Results = []contract.ExternalResult{r}
		})
	}
	both := func(p *contract.Profile) {
		p.Capabilities.NodePlatforms.Value.Platforms = append(p.Capabilities.NodePlatforms.Value.Platforms, contract.Platform{OS: "linux", Architecture: "arm64"})
	}
	groups := func(p *contract.Profile) {
		both(p)
		p.Capabilities.NodePlatforms.Value.Groups = []contract.NodeGroup{{OS: "linux", Architecture: "amd64", CPUMillis: 4000, MemoryMiB: 8192}, {OS: "linux", Architecture: "arm64", CPUMillis: 4000, MemoryMiB: 8192}}
	}
	arm := strings.Replace(pod("ghcr.io/shop/web:1"), "spec: {", "spec: {nodeSelector: {kubernetes.io/arch: arm64}, ", 1)
	noNodes := testkit.Cover(contract.SectionNodePlatforms, contract.CoverageNotCollected)
	public := pod("ghcr.io/shop/web:1")
	testkit.Run(t, "KT-IMG-001", []testkit.Case{
		{Name: "public image", Manifests: pod("nginx:1"), Want: "none"},
		{Name: "private AWS registry", Manifests: pod(ecr), Want: "unknown/warning", Contains: "AWS account"},
		{Name: "private Azure registry", Manifests: pod("shop.azurecr.io/web:1"), Want: "unknown/warning", Contains: "Azure"},
		{Name: "private Google registry", Manifests: pod("europe-docker.pkg.dev/shop/web/app:1"), Want: "unknown/warning", Contains: "Google"},
		{Name: "registry in the old cluster", Manifests: pod("registry.tools.svc:5000/web:1"), Want: "unknown/warning", Contains: "inside a cluster"},
		{Name: "declared", Manifests: pod(ecr), Profile: []testkit.Mod{registry(true)}, Want: "pass"},
		{Name: "declared unreachable", Manifests: pod(ecr), Profile: []testkit.Mod{registry(false)}, Want: "fail/blocker"},
		{Name: "found for the platform", Manifests: public, Options: checked(contract.ExternalPassed, "amd64", "arm64"), Want: "pass"},
		{Name: "found without platforms", Manifests: public, Options: checked(contract.ExternalPassed), Want: "pass"},
		{Name: "other platform only", Manifests: public, Options: checked(contract.ExternalPassed, "arm64"), Want: "fail/warning", Contains: "linux/amd64"},
		{Name: "some nodes have another platform", Manifests: public, Options: checked(contract.ExternalPassed, "amd64"), Profile: []testkit.Mod{both}, Want: "unknown/warning", Contains: "linux/arm64"},
		{Name: "selected nodes lack the platform", Manifests: arm, Options: checked(contract.ExternalPassed, "amd64"), Profile: []testkit.Mod{groups}, Want: "fail/warning", Contains: "linux/arm64"},
		{Name: "selected nodes have the platform", Manifests: arm, Options: checked(contract.ExternalPassed, "arm64"), Profile: []testkit.Mod{groups}, Want: "pass"},
		{Name: "private Oracle registry", Manifests: pod("fra.ocir.io/shop/web:1"), Want: "unknown/warning", Contains: "Oracle"},
		{Name: "nodes unknown", Manifests: public, Options: checked(contract.ExternalPassed, "amd64"), Profile: []testkit.Mod{noNodes}, Want: "unknown/information"},
		{Name: "not found", Manifests: public, Options: checked(contract.ExternalFailed), Want: "fail/warning", Contains: "manifest unknown"},
		{Name: "refused", Manifests: public, Options: checked(contract.ExternalInconclusive), Want: "unknown/warning"},
	})
}
