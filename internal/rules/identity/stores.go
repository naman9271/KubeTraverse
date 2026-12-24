package identity

import (
	"sort"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
)

var cloudStores = map[string]string{
	"aws":                      "AWS Secrets Manager or Parameter Store",
	"azurekv":                  "Azure Key Vault",
	"azure":                    "Azure Key Vault",
	"gcpsm":                    "Google Secret Manager",
	"gcp":                      "Google Secret Manager",
	"oracle":                   "Oracle Cloud Vault",
	"ibm":                      "IBM Cloud Secrets Manager",
	"alibaba":                  "Alibaba Cloud KMS",
	"yandexlockbox":            "Yandex Lockbox",
	"cloudrusm":                "Cloud.ru Secret Manager",
	"scaleway":                 "Scaleway Secret Manager",
	"volcengine":               "Volcengine KMS",
	"ovh":                      "OVHcloud Secret Manager",
	"nebiusmysterybox":         "Nebius MysteryBox",
	"yandexcertificatemanager": "Yandex Certificate Manager",
}

func storeProviders(o *input.Object) []string {
	switch o.Key.Group + "/" + o.Key.Kind {
	case "external-secrets.io/SecretStore", "external-secrets.io/ClusterSecretStore":
		var out []string
		for name := range input.Map(o.Body, "spec", "provider") {
			out = append(out, name)
		}
		sort.Strings(out)
		return out
	case "secrets-store.csi.x-k8s.io/SecretProviderClass":
		if name := input.String(o.Body, "spec", "provider"); name != "" {
			return []string{name}
		}
	}
	return nil
}

func secretStores(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		for _, provider := range storeProviders(o) {
			field := "/spec/provider"
			if o.Key.Group == "external-secrets.io" {
				field += "/" + input.Escape(provider)
			}
			shown := evidence.SafeText(provider)
			subject := "secret-store-" + shown
			var r rules.Result
			label, cloud := cloudStores[provider]
			a := ctx.Target.Identity(subject)
			switch {
			case a.State == facts.Present:
				r = rules.Pass(o, field, "The store reads from the provider %q, which is declared available on the target.", shown)
			case a.State == facts.Absent:
				r = rules.Fail(rules.Blocker, o, field, "The store reads from the provider %q, which is declared unavailable on the target.", shown)
				r.Remediation = "Point the store to a secret manager that the target can reach."
			case !cloud:
				r = rules.Pass(o, field, "The store reads from the provider %q, which is not tied to one cloud platform.", shown).
					Limit("Whether the target can reach the store was not checked.")
				a.Missing = nil
			default:
				r = rules.Unknown(rules.Warning, o, field, "The store reads from %s, and whether workloads on the target have credentials for it is unknown.", label)
				r.Remediation = "Set up credentials for the target and declare the identity integration " + subject + ", or change the store."
			}
			r.Requirement = "secret store provider " + shown
			r.Paths = ctx.Graph.Paths(o, r.Requirement)
			out = append(out, r.With(a).Limit("The secret manager was not contacted."))
		}
	}
	return out
}

type Use struct {
	Provider    string
	Integration string
	Field       string
}

func Integrations(o *input.Object, meta map[string]any, metaField string) []Use {
	var out []Use
	scan := func(values map[string]any, field string, markers []marker) {
		for _, m := range markers {
			if _, ok := values[m.key]; ok {
				out = append(out, Use{Provider: m.provider, Integration: m.integration, Field: field + input.Escape(m.key)})
			}
		}
	}
	if o.Key.Group == "" && o.Key.Kind == "ServiceAccount" {
		scan(input.Map(o.Body, "metadata", "annotations"), "/metadata/annotations/", accountMarkers)
	}
	if meta != nil {
		scan(input.Map(meta, "annotations"), metaField+"/annotations/", podAnnotationMarkers)
		scan(input.Map(meta, "labels"), metaField+"/labels/", podLabelMarkers)
	}
	for _, provider := range storeProviders(o) {
		if label, ok := cloudStores[provider]; ok {
			out = append(out, Use{Provider: "secret-store-" + provider, Integration: label, Field: "/spec/provider"})
		}
	}
	return out
}
