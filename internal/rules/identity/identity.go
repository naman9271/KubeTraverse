package identity

import (
	"sort"

	"github.com/naman9271/kubetraverse/internal/facts"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

type marker struct {
	key         string
	provider    string
	integration string
	reference   string
}

var accountMarkers = []marker{
	{key: "eks.amazonaws.com/role-arn", provider: "aws-irsa", integration: "IAM roles for service accounts on AWS", reference: "https://docs.aws.amazon.com/eks/latest/userguide/iam-roles-for-service-accounts.html"},
	{key: "iam.gke.io/gcp-service-account", provider: "gke-workload-identity", integration: "Workload Identity Federation for GKE", reference: "https://cloud.google.com/kubernetes-engine/docs/how-to/workload-identity"},
	{key: "azure.workload.identity/client-id", provider: "azure-workload-identity", integration: "Microsoft Entra Workload ID", reference: "https://azure.github.io/azure-workload-identity/docs/topics/service-account-labels-and-annotations.html"},
}

var podAnnotationMarkers = []marker{
	{key: "iam.amazonaws.com/role", provider: "kube2iam", integration: "kube2iam or kiam", reference: "https://github.com/jtblin/kube2iam"},
}

var podLabelMarkers = []marker{
	{key: "azure.workload.identity/use", provider: "azure-workload-identity", integration: "Microsoft Entra Workload ID", reference: "https://azure.github.io/azure-workload-identity/docs/topics/service-account-labels-and-annotations.html"},
}

func Rules() []rules.Rule {
	return []rules.Rule{
		{
			ID: "KT-ID-001", Version: "1", Category: "identity", Priority: "P0",
			Title: "Cloud workload identity dependency",
			Doc: rules.Doc{
				Problem:     "Workload identity annotations connect a ServiceAccount to a cloud IAM system that does not exist outside that provider.",
				AppliesTo:   "ServiceAccounts and pod templates with a documented workload identity annotation or label.",
				Fields:      []string{"/metadata/annotations/eks.amazonaws.com~1role-arn", "/metadata/annotations/iam.gke.io~1gcp-service-account", "/metadata/annotations/azure.workload.identity~1client-id", "pod annotation iam.amazonaws.com/role", "pod label azure.workload.identity/use"},
				Evidence:    "Exact documented keys in the manifests, and operator declarations about identity integrations of the target.",
				Semantics:   "Passes when the integration is declared available. Fails with a blocker when it is declared unavailable. Unknown in every other case.",
				Limitations: []string{"The annotation value is never read into a report.", "Cloud IAM is never contacted, so trust policies and permissions are not checked."},
				Remediation: "Set up an equivalent identity path on the target, or replace it with another credential mechanism.",
				References:  []string{accountMarkers[0].reference, accountMarkers[1].reference, accountMarkers[2].reference},
			},
			Evaluate: cloudIdentity,
		},
		{
			ID: "KT-ID-002", Version: "1", Category: "identity", Priority: "P1",
			Title: "Referenced ServiceAccount is accounted for",
			Doc: rules.Doc{
				Problem:     "Pods are rejected at creation when their ServiceAccount does not exist.",
				AppliesTo:   "Workloads that name a ServiceAccount other than default.",
				Fields:      []string{"spec/serviceAccountName"},
				Evidence:    "The supplied manifests and operator declarations of existing objects.",
				Semantics:   "Passes when the account is in the bundle or declared present. Fails with a blocker when it is declared missing. Unknown when it is only absent from the manifests.",
				Limitations: []string{"A missing manifest does not mean that the account is missing on the target.", "Role bindings are not evaluated."},
				Remediation: "Include the ServiceAccount in the deployment, or declare that it exists.",
				References:  []string{"https://kubernetes.io/docs/tasks/configure-pod-container/configure-service-account/"},
			},
			Evaluate: accounts,
		},
		{
			ID: "KT-ID-003", Version: "1", Category: "identity", Priority: "P1",
			Title: "External secret store of a cloud provider",
			Doc: rules.Doc{
				Problem:     "A SecretStore that reads from the secret manager of one cloud needs credentials for that cloud on every other platform.",
				AppliesTo:   "SecretStore and ClusterSecretStore objects of External Secrets, and SecretProviderClass objects of the Secrets Store CSI driver.",
				Fields:      []string{"/spec/provider"},
				Evidence:    "The provider name in the manifest, and operator declarations about identity integrations of the target.",
				Semantics:   "Passes when the provider is declared as an available identity integration, and for providers that are not tied to one cloud. Fails with a blocker when it is declared unavailable. Unknown in every other case.",
				Limitations: []string{"Only the provider name is read. Addresses, roles and keys are discarded.", "The secret manager is never contacted."},
				Remediation: "Give the target credentials for the store, or point the store to a secret manager that the target can reach.",
				References:  []string{"https://external-secrets.io/latest/introduction/stability-support/", "https://secrets-store-csi-driver.sigs.k8s.io/"},
			},
			Evaluate: secretStores,
		},
	}
}

func cloudIdentity(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, o := range ctx.Graph.Objects {
		if o.Key.Group == "" && o.Key.Kind == "ServiceAccount" {
			out = append(out, scan(ctx, o, input.Map(o.Body, "metadata", "annotations"), "/metadata/annotations/", accountMarkers)...)
			continue
		}
		if w := ctx.Graph.WorkloadOf(o); w != nil {
			out = append(out, scan(ctx, o, input.Map(w.Meta, "annotations"), w.MetaField+"/annotations/", podAnnotationMarkers)...)
			out = append(out, scan(ctx, o, input.Map(w.Meta, "labels"), w.MetaField+"/labels/", podLabelMarkers)...)
		}
	}
	return out
}

func scan(ctx *rules.Context, o *input.Object, values map[string]any, prefix string, markers []marker) []rules.Result {
	keys := make([]string, 0, len(values))
	for k := range values {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var out []rules.Result
	for _, k := range keys {
		for _, m := range markers {
			if m.key != k {
				continue
			}
			a := ctx.Target.Identity(m.provider)
			field := prefix + input.Escape(k)
			var r rules.Result
			switch a.State {
			case facts.Present:
				r = rules.Pass(o, field, "%q depends on %s, which is declared available on the target.", k, m.integration).
					Limit("Trust policies and cloud permissions were not checked.")
			case facts.Absent:
				r = rules.Fail(rules.Blocker, o, field, "%q depends on %s, which is declared unavailable on the target.", k, m.integration)
				r.Remediation = "Provide the workload with credentials another way, and remove the annotation."
			default:
				r = rules.Unknown(rules.Warning, o, field, "%q depends on %s, and whether the target provides it is unknown.", k, m.integration)
				r.Remediation = "Confirm the identity mechanism with the target operator and record it as a declaration. See " + m.reference + "."
			}
			r.Requirement = "identity integration " + m.provider
			r.Paths = ctx.Graph.Paths(o, r.Requirement)
			out = append(out, r.With(a).Limit("The value was discarded and cloud APIs were not contacted."))
		}
	}
	return out
}

func accounts(ctx *rules.Context) []rules.Result {
	var out []rules.Result
	for _, e := range ctx.Graph.Edges {
		if e.Relation != graph.RelServiceAccount || e.To.Name == "default" {
			continue
		}
		label := e.To.String()
		var r rules.Result
		if e.Target != nil {
			r = rules.Pass(e.From, e.Field, "%s is in the supplied manifests.", label)
		} else {
			a := ctx.Target.Object(contract.ResourceKey{Kind: e.To.Kind, Namespace: e.To.Namespace, Name: e.To.Name})
			switch a.State {
			case facts.Present:
				r = rules.Pass(e.From, e.Field, "%s is declared present on the target.", label)
			case facts.Absent:
				r = rules.Fail(rules.Blocker, e.From, e.Field, "%s is not in the supplied manifests and is declared missing on the target.", label)
				r.Remediation = "Create the ServiceAccount before the workload."
			default:
				r = rules.Unknown(rules.Warning, e.From, e.Field, "%s is not in the supplied manifests, and its presence on the target is unknown.", label)
				r.Remediation = "Include the ServiceAccount in the assessed input, or declare that it exists on the target."
			}
			r = r.With(a)
		}
		r.Requirement = label
		r.Paths = ctx.Graph.Paths(e.From, label)
		out = append(out, r.Limit("Role bindings and permissions were not evaluated."))
	}
	return out
}
