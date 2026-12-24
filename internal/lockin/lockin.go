package lockin

import (
	"sort"
	"strings"

	"github.com/naman9271/kubetraverse/internal/evidence"
	"github.com/naman9271/kubetraverse/internal/graph"
	"github.com/naman9271/kubetraverse/internal/input"
	"github.com/naman9271/kubetraverse/internal/rules/external"
	"github.com/naman9271/kubetraverse/internal/rules/identity"
	"github.com/naman9271/kubetraverse/internal/rules/networking"
	"github.com/naman9271/kubetraverse/pkg/contract"
)

var drivers = map[string]string{
	"ebs.csi.aws.com": "aws", "efs.csi.aws.com": "aws", "fsx.csi.aws.com": "aws", "s3.csi.aws.com": "aws", "kubernetes.io/aws-ebs": "aws", "ebs.csi.eks.amazonaws.com": "aws",
	"disk.csi.azure.com": "azure", "file.csi.azure.com": "azure", "blob.csi.azure.com": "azure", "kubernetes.io/azure-disk": "azure", "kubernetes.io/azure-file": "azure",
	"pd.csi.storage.gke.io": "gcp", "filestore.csi.storage.gke.io": "gcp", "gcsfuse.csi.storage.gke.io": "gcp", "kubernetes.io/gce-pd": "gcp",
	"dobs.csi.digitalocean.com": "digitalocean", "csi.hetzner.cloud": "hetzner", "linodebs.csi.linode.com": "linode", "blockvolume.csi.oraclecloud.com": "oci",
	"cinder.csi.openstack.org": "openstack", "csi.vsphere.vmware.com": "vsphere",
}

var sources = map[string]string{"awsElasticBlockStore": "aws", "azureDisk": "azure", "azureFile": "azure", "gcePersistentDisk": "gcp"}

var nodeLabels = []struct{ prefix, provider string }{
	{"eks.amazonaws.com/", "aws"}, {"alpha.eksctl.io/", "aws"}, {"karpenter.k8s.aws/", "aws"},
	{"kubernetes.azure.com/", "azure"}, {"agentpool", "azure"},
	{"cloud.google.com/", "gcp"},
	{"doks.digitalocean.com/", "digitalocean"},
}

var groups = []struct{ suffix, provider string }{
	{".k8s.aws", "aws"}, {"k8s.aws", "aws"}, {".services.k8s.aws", "aws"},
	{".azure.com", "azure"}, {"azure.microsoft.com", "azure"},
	{".gke.io", "gcp"}, {"cloud.google.com", "gcp"}, {".cnrm.cloud.google.com", "gcp"},
}

func Driver(name string) string { return drivers[name] }

func registryProvider(image string) string {
	switch kind := external.PrivateRegistry(image); {
	case strings.Contains(kind, "AWS"):
		return "aws"
	case strings.Contains(kind, "Azure"):
		return "azure"
	case strings.Contains(kind, "Google"):
		return "gcp"
	case strings.Contains(kind, "Oracle"):
		return "oci"
	}
	return ""
}

func Of(g *graph.Graph) []contract.ProviderDependency {
	var out []contract.ProviderDependency
	add := func(o *input.Object, provider, category, value, field string) {
		if provider != "" {
			out = append(out, contract.ProviderDependency{Provider: provider, Category: category, Value: evidence.SafeText(value), Resource: o.Canonical().Unversioned(), Field: evidence.SafeText(field)})
		}
	}
	for _, o := range g.Objects {
		for key := range input.Map(o.Body, "metadata", "annotations") {
			provider, _, ok := networking.Integration(o.Key.Kind, key)
			if ok {
				add(o, provider, "annotation", key, "/metadata/annotations/"+input.Escape(key))
			}
		}
		if o.Key.Kind == "StorageClass" {
			p := input.String(o.Body, "provisioner")
			add(o, drivers[p], "storage", p, "/provisioner")
		}
		if o.Key.Group == "" && o.Key.Kind == "PersistentVolume" {
			volume(o, input.Map(o.Body, "spec"), "/spec", add)
		}
		for _, x := range groups {
			if o.Key.Group == strings.TrimPrefix(x.suffix, ".") || strings.HasPrefix(x.suffix, ".") && strings.HasSuffix(o.Key.Group, x.suffix) {
				if !evidence.BuiltinGroup(o.Key.Group) {
					add(o, x.provider, "api", o.Key.Group, "/apiVersion")
					break
				}
			}
		}
		w := g.WorkloadOf(o)
		var meta map[string]any
		field := ""
		if w != nil {
			meta, field = w.Meta, w.MetaField
		}
		for _, u := range identity.Integrations(o, meta, field) {
			add(o, provider(u.Provider), "identity", u.Provider, u.Field)
		}
		if w != nil {
			workload(w, add)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return Key(out[i]) < Key(out[j]) })
	return out
}

func provider(integration string) string {
	switch {
	case strings.HasPrefix(integration, "aws-") || integration == "kube2iam" || integration == "secret-store-aws":
		return "aws"
	case strings.HasPrefix(integration, "azure-") || strings.HasPrefix(integration, "secret-store-azure"):
		return "azure"
	case strings.HasPrefix(integration, "gke-") || strings.HasPrefix(integration, "secret-store-gcp"):
		return "gcp"
	}
	return strings.TrimPrefix(integration, "secret-store-")
}

func volume(o *input.Object, source map[string]any, field string, add func(*input.Object, string, string, string, string)) {
	if d := input.String(source, "csi", "driver"); d != "" {
		add(o, drivers[d], "storage", d, field+"/csi/driver")
	}
	for name, p := range sources {
		if input.Map(source, name) != nil {
			add(o, p, "storage", name, field+"/"+name)
		}
	}
}

func workload(w *graph.Workload, add func(*input.Object, string, string, string, string)) {
	for _, v := range w.Volumes() {
		volume(w.Object, v.Body, v.Field, add)
	}
	for key := range input.Map(w.Spec, "nodeSelector") {
		add(w.Object, labelProvider(key), "scheduling", key, w.Field+"/nodeSelector/"+input.Escape(key))
	}
	for _, term := range input.List(w.Spec, "affinity", "nodeAffinity", "requiredDuringSchedulingIgnoredDuringExecution", "nodeSelectorTerms") {
		for _, e := range input.List(term, "matchExpressions") {
			key := input.String(e, "key")
			add(w.Object, labelProvider(key), "scheduling", key, w.Field+"/affinity/nodeAffinity")
		}
	}
	for _, c := range w.Containers {
		image := input.String(c.Body, "image")
		if p := registryProvider(image); p != "" {
			add(w.Object, p, "registry", external.Registry(image), c.Field+"/image")
		}
	}
}

func labelProvider(key string) string {
	for _, l := range nodeLabels {
		if key == l.prefix || strings.HasSuffix(l.prefix, "/") && strings.HasPrefix(key, l.prefix) {
			return l.provider
		}
	}
	return ""
}

func Key(d contract.ProviderDependency) string {
	return strings.Join([]string{d.Provider, d.Category, d.Value, d.Resource.Identity(), d.Field}, "\x00")
}

func Diff(before, after []contract.ProviderDependency) (added, removed []contract.ProviderDependency) {
	added, removed = []contract.ProviderDependency{}, []contract.ProviderDependency{}
	count := map[string]int{}
	for _, d := range before {
		count[Key(d)]++
	}
	for _, d := range after {
		if count[Key(d)] > 0 {
			count[Key(d)]--
			continue
		}
		added = append(added, d)
	}
	for _, d := range before {
		if count[Key(d)] > 0 {
			count[Key(d)]--
			removed = append(removed, d)
		}
	}
	return added, removed
}
