package controllers

import "strings"

type Known struct {
	Name          string
	Images        []string
	APIs          []string
	Implements    []string
	NetworkPolicy bool
}

var known = []Known{
	{Name: "antrea", Images: []string{"antrea-agent-ubuntu", "antrea-ubuntu"}, APIs: []string{"crd.antrea.io"}, NetworkPolicy: true},
	{Name: "argo-cd", Images: []string{"argoproj/argocd"}, APIs: []string{"argoproj.io/Application", "argoproj.io/ApplicationSet", "argoproj.io/AppProject"}},
	{Name: "argo-rollouts", Images: []string{"argo-rollouts"}, APIs: []string{"argoproj.io/Rollout", "argoproj.io/AnalysisTemplate", "argoproj.io/ClusterAnalysisTemplate"}},
	{Name: "argo-workflows", Images: []string{"workflow-controller"}, APIs: []string{"argoproj.io/Workflow", "argoproj.io/WorkflowTemplate", "argoproj.io/CronWorkflow"}},
	{Name: "aws-ebs-csi-driver", Images: []string{"aws-ebs-csi-driver"}, Implements: []string{"ebs.csi.aws.com"}},
	{Name: "aws-efs-csi-driver", Images: []string{"aws-efs-csi-driver"}, Implements: []string{"efs.csi.aws.com"}},
	{Name: "aws-load-balancer-controller", Images: []string{"aws-load-balancer-controller"}, APIs: []string{"elbv2.k8s.aws"}, Implements: []string{"ingress.k8s.aws/alb"}},
	{Name: "azure-disk-csi-driver", Images: []string{"azuredisk-csi"}, Implements: []string{"disk.csi.azure.com"}},
	{Name: "azure-file-csi-driver", Images: []string{"azurefile-csi"}, Implements: []string{"file.csi.azure.com"}},
	{Name: "calico", Images: []string{"calico/node", "mirrored-calico-node"}, APIs: []string{"projectcalico.org", "crd.projectcalico.org"}, NetworkPolicy: true},
	{Name: "cert-manager", Images: []string{"cert-manager-controller"}, APIs: []string{"cert-manager.io", "acme.cert-manager.io"}},
	{Name: "cilium", Images: []string{"cilium/cilium"}, APIs: []string{"cilium.io"}, Implements: []string{"cilium.io/ingress-controller", "io.cilium/gateway-controller"}, NetworkPolicy: true},
	{Name: "cloudnative-pg", Images: []string{"cloudnative-pg"}, APIs: []string{"postgresql.cnpg.io"}},
	{Name: "contour", Images: []string{"projectcontour/contour"}, APIs: []string{"projectcontour.io"}, Implements: []string{"projectcontour.io/gateway-controller"}},
	{Name: "crossplane", Images: []string{"crossplane/crossplane"}, APIs: []string{"pkg.crossplane.io", "apiextensions.crossplane.io"}},
	{Name: "csi-hostpath", Images: []string{"hostpathplugin"}, Implements: []string{"hostpath.csi.k8s.io"}},
	{Name: "envoy-gateway", Images: []string{"envoyproxy/gateway"}, APIs: []string{"gateway.envoyproxy.io"}, Implements: []string{"gateway.envoyproxy.io/gatewayclass-controller"}},
	{Name: "external-dns", Images: []string{"external-dns"}, APIs: []string{"externaldns.k8s.io"}},
	{Name: "external-secrets", Images: []string{"external-secrets"}, APIs: []string{"external-secrets.io", "generators.external-secrets.io"}},
	{Name: "gcp-pd-csi-driver", Images: []string{"gcp-compute-persistent-disk-csi-driver"}, Implements: []string{"pd.csi.storage.gke.io"}},
	{Name: "haproxy-ingress", Images: []string{"haproxy-ingress"}, Implements: []string{"haproxy-ingress.github.io/controller"}},
	{Name: "ingress-nginx", Images: []string{"ingress-nginx/controller"}, Implements: []string{"k8s.io/ingress-nginx"}},
	{Name: "istio", Images: []string{"istio/pilot", "istio-release/pilot"}, APIs: []string{"networking.istio.io", "security.istio.io", "telemetry.istio.io", "extensions.istio.io"}, Implements: []string{"istio.io/ingress-controller", "istio.io/gateway-controller"}},
	{Name: "keda", Images: []string{"kedacore/keda"}, APIs: []string{"keda.sh"}},
	{Name: "kong", Images: []string{"kong/kubernetes-ingress-controller"}, APIs: []string{"configuration.konghq.com"}, Implements: []string{"ingress-controllers.konghq.com/kong", "konghq.com/kic-gateway-controller"}},
	{Name: "kube-router", Images: []string{"kube-router"}, NetworkPolicy: true},
	{Name: "kyverno", Images: []string{"kyverno/kyverno"}, APIs: []string{"kyverno.io", "policies.kyverno.io"}},
	{Name: "local-path-provisioner", Images: []string{"local-path-provisioner"}, Implements: []string{"rancher.io/local-path"}},
	{Name: "longhorn", Images: []string{"longhorn-manager"}, APIs: []string{"longhorn.io"}, Implements: []string{"driver.longhorn.io"}},
	{Name: "metrics-server", Images: []string{"metrics-server", "mirrored-metrics-server"}},
	{Name: "nginx-ingress", Images: []string{"nginx/nginx-ingress"}, APIs: []string{"k8s.nginx.org"}, Implements: []string{"nginx.org/ingress-controller"}},
	{Name: "prometheus-operator", Images: []string{"prometheus-operator"}, APIs: []string{"monitoring.coreos.com"}},
	{Name: "sealed-secrets", Images: []string{"sealed-secrets-controller"}, APIs: []string{"bitnami.com"}},
	{Name: "secrets-store-csi-driver", Images: []string{"csi-secrets-store/driver"}, APIs: []string{"secrets-store.csi.x-k8s.io"}, Implements: []string{"secrets-store.csi.k8s.io"}},
	{Name: "snapshot-controller", Images: []string{"snapshot-controller"}, APIs: []string{"snapshot.storage.k8s.io/VolumeSnapshot"}},
	{Name: "strimzi", Images: []string{"strimzi/operator"}, APIs: []string{"kafka.strimzi.io", "core.strimzi.io"}},
	{Name: "traefik", Images: []string{"traefik", "mirrored-library-traefik"}, APIs: []string{"traefik.io", "traefik.containo.us"}, Implements: []string{"traefik.io/ingress-controller", "traefik.io/gateway-controller"}},
	{Name: "velero", Images: []string{"velero/velero"}, APIs: []string{"velero.io"}},
}

func Repository(image string) string {
	if i := strings.IndexByte(image, '@'); i >= 0 {
		image = image[:i]
	}
	if i := strings.LastIndexByte(image, ':'); i > strings.LastIndexByte(image, '/') {
		image = image[:i]
	}
	return image
}

func ByImage(image string) (Known, bool) {
	repository := "/" + Repository(image)
	for _, k := range known {
		for _, suffix := range k.Images {
			if strings.HasSuffix(repository, "/"+suffix) {
				return k, true
			}
		}
	}
	return Known{}, false
}

func ByAPI(group, kind string) (Known, bool) {
	return pick(func(k Known) []string { return k.APIs }, group+"/"+kind, group)
}

func ByImplementation(name string) (Known, bool) {
	return pick(func(k Known) []string { return k.Implements }, name)
}

func pick(list func(Known) []string, wanted ...string) (Known, bool) {
	for _, w := range wanted {
		for _, k := range known {
			for _, item := range list(k) {
				if item == w {
					return k, true
				}
			}
		}
	}
	return Known{}, false
}

func EnforcesNetworkPolicy(name string) bool {
	for _, k := range known {
		if k.Name == name {
			return k.NetworkPolicy
		}
	}
	return false
}
