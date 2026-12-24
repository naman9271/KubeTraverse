# Cloud identity

A ServiceAccount with an AWS role annotation. The account number is all zeros and the role name contains the word canary, so a test can search every output for it.

## Setup

None. The manifests are assessed offline against recorded profiles:

```bash
kubetraverse assess --input testdata/fixtures/identity/manifests --target testdata/profiles/kind-1.37.json
```

## Expected results

Targets checked: `kind` and `k3s`. Every other result is a pass.

| Target | Rule | Result |
|---|---|---|
| kind | KT-ADM-001 | unknown/blocker |
| kind | KT-ADM-006 | unknown/warning |
| kind | KT-ID-001 | unknown/warning |
| k3s | KT-ADM-001 | unknown/blocker |
| k3s | KT-ADM-006 | unknown/warning |
| k3s | KT-ID-001 | unknown/warning |

## Versions

Recorded on 2026-12-24 with kind v0.33.0 (Kubernetes v1.37.0) and k3d v5.9.0 (K3s v1.37.4+k3s1).

## Limitations

The integration on the target can only be confirmed by an operator. Reports show the annotation key and never the value.
