# Custom controller

One custom resource whose definition is in the bundle and one whose definition is missing. The first is planned, the second is absent.

## Setup

None. The manifests are assessed offline against recorded profiles:

```bash
kubetraverse assess --input testdata/fixtures/custom-controller/manifests --target testdata/profiles/kind-1.37.json
```

## Expected results

Targets checked: `kind` and `k3s`. Every other result is a pass.

| Target | Rule | Result |
|---|---|---|
| kind | KT-API-002 | fail/blocker |
| kind | KT-API-002 | unknown/information |
| k3s | KT-ADM-006 | unknown/warning |
| k3s | KT-API-002 | fail/blocker |
| k3s | KT-API-002 | unknown/information |

## Versions

Recorded on 2026-12-24 with kind v0.33.0 (Kubernetes v1.37.0) and k3d v5.9.0 (K3s v1.37.4+k3s1).

## Limitations

A definition says nothing about its controller, so the planned resource stays unknown.
