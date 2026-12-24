package lockin_test

import (
	"strings"
	"testing"

	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/lockin"
	"github.com/naman9271/kubetraverse/internal/testkit"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

func of(t *testing.T, manifests string) []contract.ProviderDependency {
	t.Helper()
	return lockin.Of(graph.Build(testkit.Bundle(t, manifests)))
}

func text(list []contract.ProviderDependency) string {
	var out []string
	for _, d := range list {
		out = append(out, d.Provider+" "+d.Category+" "+d.Value+" "+d.Field)
	}
	return strings.Join(out, "\n")
}

func workload(spec string) string {
	return "apiVersion: apps/v1\nkind: Deployment\nmetadata: {name: web, namespace: demo}\nspec: {selector: {matchLabels: {a: b}}, template: {metadata: {labels: {a: b}}, spec: " + spec + "}}\n"
}

func TestProviderDependenciesAreFound(t *testing.T) {
	cases := []struct{ name, manifests, want string }{
		{"an AWS driver", "apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: a}\nprovisioner: ebs.csi.aws.com\n", "aws storage ebs.csi.aws.com /provisioner"},
		{"a local driver", "apiVersion: storage.k8s.io/v1\nkind: StorageClass\nmetadata: {name: a}\nprovisioner: rancher.io/local-path\n", ""},
		{"an Azure volume", "apiVersion: v1\nkind: PersistentVolume\nmetadata: {name: a}\nspec: {csi: {driver: disk.csi.azure.com, volumeHandle: x}}\n", "azure storage disk.csi.azure.com /spec/csi/driver"},
		{"an old volume type", workload("{containers: [{name: a, image: b}], volumes: [{name: v, gcePersistentDisk: {pdName: x}}]}"), "gcp storage gcePersistentDisk /spec/template/spec/volumes/0/gcePersistentDisk"},
		{"a node selector", workload("{containers: [{name: a, image: b}], nodeSelector: {eks.amazonaws.com/nodegroup: x, kubernetes.io/arch: amd64}}"), "aws scheduling eks.amazonaws.com/nodegroup /spec/template/spec/nodeSelector/eks.amazonaws.com~1nodegroup"},
		{"an affinity", workload("{containers: [{name: a, image: b}], affinity: {nodeAffinity: {requiredDuringSchedulingIgnoredDuringExecution: {nodeSelectorTerms: [{matchExpressions: [{key: cloud.google.com/gke-spot, operator: Exists}]}]}}}}"), "gcp scheduling cloud.google.com/gke-spot /spec/template/spec/affinity/nodeAffinity"},
		{"a private registry", workload("{containers: [{name: a, image: 123456789012.dkr.ecr.eu-west-1.amazonaws.com/a:1}]}"), "aws registry 123456789012.dkr.ecr.eu-west-1.amazonaws.com /spec/template/spec/containers/0/image"},
		{"a public registry", workload("{containers: [{name: a, image: ghcr.io/a/b:1}]}"), ""},
		{"a load balancer", "apiVersion: v1\nkind: Service\nmetadata: {name: a, namespace: demo, annotations: {service.beta.kubernetes.io/aws-load-balancer-type: nlb}}\nspec: {type: LoadBalancer}\n", "aws annotation service.beta.kubernetes.io/aws-load-balancer-type /metadata/annotations/service.beta.kubernetes.io~1aws-load-balancer-type"},
		{"a role for an account", "apiVersion: v1\nkind: ServiceAccount\nmetadata: {name: a, namespace: demo, annotations: {eks.amazonaws.com/role-arn: x}}\n", "aws identity"},
		{"a provider API", "apiVersion: s3.services.k8s.aws/v1alpha1\nkind: Bucket\nmetadata: {name: a, namespace: demo}\n", "aws api s3.services.k8s.aws /apiVersion"},
		{"a name that only looks similar", "apiVersion: notk8s.aws.example.com/v1\nkind: Bucket\nmetadata: {name: a, namespace: demo}\n", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := text(of(t, c.manifests))
			if c.want == "" && got != "" || !strings.HasPrefix(got, c.want) || strings.Count(got, "\n") > 0 {
				t.Errorf("want %q, got %q", c.want, got)
			}
		})
	}
}

func TestDiff(t *testing.T) {
	before := of(t, workload("{containers: [{name: a, image: b}], nodeSelector: {eks.amazonaws.com/nodegroup: x}}"))
	after := of(t, workload("{containers: [{name: a, image: b}], nodeSelector: {cloud.google.com/gke-spot: x}}"))
	added, removed := lockin.Diff(before, after)
	if len(added) != 1 || added[0].Provider != "gcp" || len(removed) != 1 || removed[0].Provider != "aws" {
		t.Errorf("added %v, removed %v", added, removed)
	}
	added, removed = lockin.Diff(before, before)
	if len(added)+len(removed) != 0 || added == nil || removed == nil {
		t.Errorf("no change: added %v, removed %v", added, removed)
	}
	added, removed = lockin.Diff(before, append(append([]contract.ProviderDependency{}, before...), before...))
	if len(added) != 1 || len(removed) != 0 {
		t.Errorf("a second use: added %v, removed %v", added, removed)
	}
	if lockin.Driver("pd.csi.storage.gke.io") != "gcp" || lockin.Driver("x") != "" {
		t.Error("the driver table is wrong")
	}
}
