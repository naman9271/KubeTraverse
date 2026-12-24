package controllers_test

import (
	"testing"

	"github.com/naman9271/kubetraverse/internal/controllers"
)

func TestByImage(t *testing.T) {
	cases := map[string]string{
		"registry.k8s.io/ingress-nginx/controller:v1.12.0@sha256:abc":                 "ingress-nginx",
		"quay.io/jetstack/cert-manager-controller:v1.17.0":                            "cert-manager",
		"localhost:5000/mirror/traefik":                                               "traefik",
		"traefik:v3":                                                                  "traefik",
		"rancher/mirrored-metrics-server:v0.8.0":                                      "metrics-server",
		"602401143452.dkr.ecr.eu-west-1.amazonaws.com/eks/aws-ebs-csi-driver:v1.40.0": "aws-ebs-csi-driver",
		"example.io/my-traefik:v1":                                                    "",
		"example.io/traefik-forward-auth":                                             "",
		"":                                                                            "",
	}
	for image, want := range cases {
		if got, ok := controllers.ByImage(image); got.Name != want || ok != (want != "") {
			t.Errorf("%q: want %q, got %q", image, want, got.Name)
		}
	}
}

func TestLookups(t *testing.T) {
	if k, _ := controllers.ByAPI("argoproj.io", "Rollout"); k.Name != "argo-rollouts" {
		t.Errorf("Rollout: %q", k.Name)
	}
	if k, _ := controllers.ByAPI("cert-manager.io", "Certificate"); k.Name != "cert-manager" {
		t.Errorf("Certificate: %q", k.Name)
	}
	if k, ok := controllers.ByAPI("example.io", "Thing"); ok {
		t.Errorf("an unknown API belongs to %q", k.Name)
	}
	if k, _ := controllers.ByImplementation("ebs.csi.aws.com"); k.Name != "aws-ebs-csi-driver" {
		t.Errorf("driver: %q", k.Name)
	}
	if !controllers.EnforcesNetworkPolicy("cilium") || controllers.EnforcesNetworkPolicy("traefik") || controllers.EnforcesNetworkPolicy("none") {
		t.Error("network policy support is wrong")
	}
}
