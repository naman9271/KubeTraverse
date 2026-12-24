# Ingress application

An Ingress that names the class `traefik` and a backend Service. K3s ships that class and kind has no IngressClass at all.

## Setup

None. The manifests are assessed offline against recorded profiles:

```bash
kubetraverse assess --input testdata/fixtures/ingress/manifests --target testdata/profiles/kind-1.37.json
```

## Expected results

Targets checked: `kind`, `k3s` and `example-cloud`. Every other result is a pass.

| Target | Rule | Result |
|---|---|---|
| kind | KT-NET-001 | fail/blocker |
| example-cloud | KT-ADM-006 | unknown/information |
| example-cloud | KT-NET-001 | fail/blocker |

## Versions

Recorded on 2026-12-24 with kind v0.33.0 (Kubernetes v1.37.0) and k3d v5.9.0 (K3s v1.37.4+k3s1). `example-cloud` is a made-up profile and describes no real cluster.

## Limitations

The class exists on K3s. That does not show that Traefik is healthy or that the host name resolves.
