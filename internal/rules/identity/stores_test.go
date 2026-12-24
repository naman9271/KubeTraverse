package identity_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func TestSecretStores(t *testing.T) {
	store := func(provider string) string {
		return "apiVersion: external-secrets.io/v1\nkind: SecretStore\nmetadata: {name: s}\nspec: {provider: {" + provider + ": {region: private-region}}}\n"
	}
	class := "apiVersion: secrets-store.csi.x-k8s.io/v1\nkind: SecretProviderClass\nmetadata: {name: s}\nspec: {provider: azure, parameters: {keyvaultName: private-vault}}\n"
	declared := func(available bool) testkit.Mod {
		return testkit.Declare(contract.Declaration{Capability: contract.DeclareIdentity, Subject: "secret-store-aws", Available: available})
	}
	testkit.Run(t, "KT-ID-003", []testkit.Case{
		{Name: "store without a provider", Manifests: "apiVersion: external-secrets.io/v1\nkind: SecretStore\nmetadata: {name: s}\nspec: {}\n", Want: "none"},
		{Name: "cloud store", Manifests: store("aws"), Want: "unknown/warning", Contains: "AWS Secrets Manager", Field: "/spec/provider/aws"},
		{Name: "declared", Manifests: store("aws"), Profile: []testkit.Mod{declared(true)}, Want: "pass"},
		{Name: "declared missing", Manifests: store("aws"), Profile: []testkit.Mod{declared(false)}, Want: "fail/blocker"},
		{Name: "store without a cloud", Manifests: store("vault"), Want: "pass", Contains: "not tied to one cloud"},
		{Name: "CSI store", Manifests: class, Want: "unknown/warning", Contains: "Azure Key Vault"},
	})
}
