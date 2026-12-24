# Partial access

The stateful and ingress fixtures together. `kind-1.37-forbidden.json` was recorded with a credential that may not list anything, so no result may be a pass or a failure where the evidence is missing.

## Setup

None. The manifests are assessed offline against recorded profiles:

```bash
kubetraverse assess --input testdata/fixtures/partial-access/manifests --target testdata/profiles/kind-1.37-forbidden.json
```

## Expected results

Targets checked: `kind-forbidden`. Every other result is a pass.

| Target | Rule | Result |
|---|---|---|
| kind-forbidden | KT-ADM-006 | unknown/warning |
| kind-forbidden | KT-EVID-001 | unknown/warning |
| kind-forbidden | KT-NET-001 | unknown/warning |
| kind-forbidden | KT-STOR-001 | unknown/warning |
| kind-forbidden | KT-STOR-004 | unknown/information |
| kind-forbidden | KT-STOR-005 | unknown/warning |

## Versions

Recorded on 2026-12-24 with kind v0.33.0 (Kubernetes v1.37.0) and k3d v5.9.0 (K3s v1.37.4+k3s1).

## Limitations

Discovery is still readable for every authenticated user, so the API results are complete.
