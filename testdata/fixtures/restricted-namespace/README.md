# Restricted namespace

A privileged Deployment that uses the host network. The recorded kind cluster enforces the restricted Pod Security level in the namespace `demo`, and the recorded K3s namespace has no level.

## Setup

None. The manifests are assessed offline against recorded profiles:

```bash
kubetraverse assess --input testdata/fixtures/restricted-namespace/manifests --target testdata/profiles/kind-1.37.json
```

## Expected results

Targets checked: `kind` and `k3s`. Every other result is a pass.

| Target | Rule | Result |
|---|---|---|
| kind | KT-ADM-001 | unknown/blocker |
| kind | KT-ADM-006 | unknown/warning |
| k3s | KT-ADM-001 | unknown/blocker |
| k3s | KT-ADM-006 | unknown/warning |

## Versions

Recorded on 2026-12-24 with kind v0.33.0 (Kubernetes v1.37.0) and k3d v5.9.0 (K3s v1.37.4+k3s1).

## Limitations

Pod Security rejects Pods and not Deployments. A dry run of the Deployment is therefore accepted unless another policy denies it. The integration tests install a ValidatingAdmissionPolicy to show a real denial.
