# Test data

| Directory | Content |
|---|---|
| `fixtures/` | Manifests for the acceptance tests. Each has a README with its expected results |
| `profiles/` | Profiles that `kubetraverse snapshot` recorded from disposable clusters |
| `golden/` | Expected reports. Update them with `go test ./internal/report -update` and review the diff |
| `schemas/` | The OASIS SARIF 2.1.0 schema, used by the tests only |

The profiles were recorded on 2026-12-24:

| File | Cluster | Credential |
|---|---|---|
| `kind-1.37.json` | kind v0.33.0, Kubernetes v1.37.0, namespace `demo` with Pod Security `restricted` | administrator |
| `kind-1.37-forbidden.json` | the same setup | a ServiceAccount without permissions |
| `k3s-1.37.json` | k3d v5.9.0, K3s v1.37.4+k3s1, namespace `demo` without a Pod Security level | administrator |
| `k3s-1.37-early.json` | the same cluster, recorded while its metrics API was still starting | administrator |

All credentials and values in the fixtures are made up.
