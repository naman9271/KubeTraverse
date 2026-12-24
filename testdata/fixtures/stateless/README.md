# Stateless application

A Deployment with its Service, ConfigMap and ServiceAccount. Everything it needs is in the bundle, so it should have no confirmed findings on either cluster.

## Setup

None. The manifests are assessed offline against recorded profiles:

```bash
kubetraverse assess --input testdata/fixtures/stateless/manifests --target testdata/profiles/kind-1.37.json
```

## Expected results

Targets checked: `kind` and `k3s`. Every other result is a pass.

No failures and no unknown results.

## Versions

Recorded on 2026-12-24 with kind v0.33.0 (Kubernetes v1.37.0) and k3d v5.9.0 (K3s v1.37.4+k3s1).

## Limitations

A clean result does not show that the image can be pulled or that the application starts. The image is the Kubernetes pause image and does nothing.
