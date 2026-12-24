# Stateful database

A StatefulSet whose claim template names the class `gp3`, which only the example cloud profile offers. Compare it with the local-path provisioner of kind and K3s.

## Setup

None. The manifests are assessed offline against recorded profiles:

```bash
kubetraverse assess --input testdata/fixtures/stateful/manifests --target testdata/profiles/kind-1.37.json
```

## Expected results

Targets checked: `kind`, `k3s` and `example-cloud`. Every other result is a pass.

| Target | Rule | Result |
|---|---|---|
| kind | KT-STOR-001 | fail/blocker |
| kind | KT-STOR-004 | unknown/information |
| kind | KT-STOR-005 | fail/warning |
| k3s | KT-STOR-001 | fail/blocker |
| k3s | KT-STOR-004 | unknown/information |
| k3s | KT-STOR-005 | fail/warning |
| example-cloud | KT-ADM-006 | unknown/information |
| example-cloud | KT-OPS-001 | unknown/information |
| example-cloud | KT-STOR-004 | unknown/information |

## Versions

Recorded on 2026-12-24 with kind v0.33.0 (Kubernetes v1.37.0) and k3d v5.9.0 (K3s v1.37.4+k3s1). `example-cloud` is a made-up profile and describes no real cluster.

## Limitations

The access mode result stays unknown because the StorageClass API does not report supported modes. A declaration can answer it.
