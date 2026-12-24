package networking

import "strings"

type pattern struct {
	prefix      string
	kinds       string
	integration string
	provider    string
	controllers []string
	reference   string
}

const (
	kindService = "Service"
	kindIngress = "Ingress"
	kindBoth    = "Service,Ingress"
)

var patterns = []pattern{
	{prefix: "service.beta.kubernetes.io/aws-", kinds: kindService, integration: "AWS load balancer", provider: "aws", reference: "https://kubernetes-sigs.github.io/aws-load-balancer-controller/latest/guide/service/annotations/"},
	{prefix: "alb.ingress.kubernetes.io/", kinds: kindBoth, integration: "AWS Load Balancer Controller", provider: "aws", controllers: []string{"ingress.k8s.aws/alb"}, reference: "https://kubernetes-sigs.github.io/aws-load-balancer-controller/latest/guide/ingress/annotations/"},
	{prefix: "service.beta.kubernetes.io/azure-", kinds: kindService, integration: "Azure load balancer", provider: "azure", reference: "https://cloud-provider-azure.sigs.k8s.io/topics/loadbalancer/"},
	{prefix: "appgw.ingress.kubernetes.io/", kinds: kindIngress, integration: "Azure Application Gateway Ingress Controller", provider: "azure", controllers: []string{"azure/application-gateway"}, reference: "https://azure.github.io/application-gateway-kubernetes-ingress/annotations/"},
	{prefix: "cloud.google.com/", kinds: kindBoth, integration: "Google Cloud load balancing", provider: "gcp", reference: "https://cloud.google.com/kubernetes-engine/docs/concepts/service-load-balancer-parameters"},
	{prefix: "networking.gke.io/", kinds: kindBoth, integration: "GKE networking", provider: "gcp", reference: "https://cloud.google.com/kubernetes-engine/docs/concepts/service-load-balancer-parameters"},
	{prefix: "ingress.gcp.kubernetes.io/", kinds: kindIngress, integration: "GKE Ingress", provider: "gcp", reference: "https://cloud.google.com/kubernetes-engine/docs/concepts/ingress"},
	{prefix: "kubernetes.io/ingress.global-static-ip-name", kinds: kindIngress, integration: "GKE Ingress", provider: "gcp", reference: "https://cloud.google.com/kubernetes-engine/docs/concepts/ingress"},
	{prefix: "service.beta.kubernetes.io/do-loadbalancer-", kinds: kindService, integration: "DigitalOcean load balancer", provider: "digitalocean", reference: "https://docs.digitalocean.com/products/kubernetes/how-to/configure-load-balancers/"},
	{prefix: "service.beta.kubernetes.io/linode-loadbalancer-", kinds: kindService, integration: "Linode NodeBalancer", provider: "linode", reference: "https://github.com/linode/linode-cloud-controller-manager"},
	{prefix: "load-balancer.hetzner.cloud/", kinds: kindService, integration: "Hetzner load balancer", provider: "hetzner", reference: "https://github.com/hetznercloud/hcloud-cloud-controller-manager"},
	{prefix: "service.beta.kubernetes.io/oci-load-balancer-", kinds: kindService, integration: "Oracle Cloud load balancer", provider: "oci", reference: "https://github.com/oracle/oci-cloud-controller-manager"},
	{prefix: "oci.oraclecloud.com/", kinds: kindService, integration: "Oracle Cloud load balancer", provider: "oci", reference: "https://github.com/oracle/oci-cloud-controller-manager"},
	{prefix: "metallb.io/", kinds: kindService, integration: "MetalLB", provider: "metallb", reference: "https://metallb.io/usage/"},
	{prefix: "metallb.universe.tf/", kinds: kindService, integration: "MetalLB", provider: "metallb", reference: "https://metallb.io/usage/"},
	{prefix: "nginx.ingress.kubernetes.io/", kinds: kindIngress, integration: "ingress-nginx", controllers: []string{"k8s.io/ingress-nginx"}, reference: "https://kubernetes.github.io/ingress-nginx/user-guide/nginx-configuration/annotations/"},
	{prefix: "traefik.ingress.kubernetes.io/", kinds: kindBoth, integration: "Traefik", controllers: []string{"traefik.io/ingress-controller"}, reference: "https://doc.traefik.io/traefik/reference/routing-configuration/kubernetes/ingress/"},
	{prefix: "haproxy.org/", kinds: kindBoth, integration: "HAProxy Kubernetes Ingress Controller", controllers: []string{"haproxy.org/ingress-controller", "haproxy.org/ingress-controller/haproxy"}, reference: "https://www.haproxy.com/documentation/kubernetes-ingress/"},
	{prefix: "konghq.com/", kinds: kindBoth, integration: "Kong Ingress Controller", controllers: []string{"ingress-controllers.konghq.com/kong"}, reference: "https://developer.konghq.com/kubernetes-ingress-controller/reference/annotations/"},
}

func match(kind, annotation string) (pattern, bool) {
	for _, p := range patterns {
		if strings.HasPrefix(annotation, p.prefix) && containsKind(p.kinds, kind) {
			return p, true
		}
	}
	return pattern{}, false
}

func containsKind(kinds, kind string) bool {
	for _, k := range strings.Split(kinds, ",") {
		if k == kind {
			return true
		}
	}
	return false
}

func Integration(kind, annotation string) (provider, integration string, ok bool) {
	p, ok := match(kind, annotation)
	return p.provider, p.integration, ok
}
