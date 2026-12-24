package identity_test

import (
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/assess"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

const account = `
apiVersion: v1
kind: ServiceAccount
metadata: {name: app, annotations: {eks.amazonaws.com/role-arn: "arn:aws:iam::000000000000:role/canary-role"}}
`

const pod = `
apiVersion: v1
kind: Pod
metadata: {name: app, labels: {azure.workload.identity/use: "true"}}
spec: {serviceAccountName: app, containers: [{name: a, image: b}]}
`

func integration(provider string, available bool) testkit.Mod {
	return testkit.Declare(contract.Declaration{Capability: contract.DeclareIdentity, Subject: provider, Available: available})
}

func TestCloudIdentity(t *testing.T) {
	testkit.Run(t, "KT-ID-001", []testkit.Case{
		{Name: "unknown", Manifests: account, Want: "unknown/warning", Contains: "eks.amazonaws.com/role-arn", Field: "/metadata/annotations/eks.amazonaws.com~1role-arn"},
		{Name: "available", Manifests: account, Profile: []testkit.Mod{integration("aws-irsa", true)}, Want: "pass"},
		{Name: "unavailable", Manifests: account, Profile: []testkit.Mod{integration("aws-irsa", false)}, Want: "fail/blocker"},
		{Name: "other provider declared", Manifests: account, Profile: []testkit.Mod{integration("gke-workload-identity", true)}, Want: "unknown/warning"},
		{Name: "pod label", Manifests: pod, Want: "unknown/warning", Contains: "Entra"},
		{Name: "no marker", Manifests: "apiVersion: v1\nkind: ServiceAccount\nmetadata: {name: app}\n", Want: "none"},
	})
}

func TestIdentityValueIsDiscarded(t *testing.T) {
	r := testkit.Assess(t, account, assess.Options{}, testkit.Profile(t))
	f := testkit.One(t, r, "KT-ID-001")
	if strings.Contains(f.Message+f.Remediation+f.Field, "canary-role") {
		t.Fatalf("finding leaks the annotation value: %+v", f)
	}
}

func TestServiceAccountReference(t *testing.T) {
	object := func(available bool) testkit.Mod {
		return testkit.Declare(contract.Declaration{Capability: contract.DeclareObject, Subject: "ServiceAccount/demo/app", Available: available})
	}
	testkit.Run(t, "KT-ID-002", []testkit.Case{
		{Name: "in bundle", Manifests: account + "---" + pod, Want: "pass"},
		{Name: "outside bundle", Manifests: pod, Want: "unknown/warning"},
		{Name: "declared present", Manifests: pod, Profile: []testkit.Mod{object(true)}, Want: "pass"},
		{Name: "declared absent", Manifests: pod, Profile: []testkit.Mod{object(false)}, Want: "fail/blocker"},
		{Name: "default account", Manifests: strings.Replace(pod, "serviceAccountName: app, ", "", 1), Want: "none"},
	})
}
