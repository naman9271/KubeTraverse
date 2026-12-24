# Compatibility

Only combinations that were run are listed as tested.

## Clusters

| Distribution | Kubernetes | Created with | Last run | Result |
|---|---|---|---|---|
| kind | v1.37.0 | kind v0.33.0 | 2026-12-24 | all integration tests pass |
| K3s | v1.37.4+k3s1 | k3d v5.9.0 | 2026-12-24 | all integration tests pass |
| kind | v1.35.0 | kind v0.33.0 | 2026-12-24 | all integration tests pass |
| k0s | v1.34.2+k0s | the k0s container image | 2026-12-24 | all integration tests pass |
| K3s | v1.30.14+k3s1 | k3d v5.9.0 | 2026-12-24 | all integration tests pass except one: its manifest uses a zero-second sleep hook, which this version rejects. The tool reported the rejection correctly |

Other distributions, including managed cloud clusters and OpenShift, were not tested. `snapshot` uses only stable upstream APIs, so it may work there. Please report what you see.

Servers older than v1.30 were not tested either. The collector asks for `v1` of the storage, networking and node APIs. If a server does not offer that version, the section is recorded as `not_served`.

## Platforms

| Platform | Status |
|---|---|
| Linux amd64 | tested |
| macOS arm64 | unit tests and demo run on GitHub for commit `8747498` |
| Linux arm64, macOS amd64 | built, not run |
| Windows | not built |

## Build and tools

| Component | Version |
|---|---|
| Go | 1.27.5 or later |
| Helm | v4.3.3, for the examples |
| Kustomize | v5.8.3, for the examples |

## API lifecycle data

`KT-API-003` uses a table that is generated from the lifecycle markers in `k8s.io/api` and the Kubernetes deprecation guide. `go.mod` states the exact library version. The table cannot know about releases that came later.

## Versions of this project

- The code follows semantic versioning. Before 1.0, a minor release can break things, and the changelog says so.
- Documents carry a `schemaVersion`. A build that supports 0.1 reads every 0.1.x document and rejects others with exit code 2.
- Rules have their own version, and the set of rules has one too. When a rule changes its meaning, its version increases. A comparison then marks its results as `not_comparable`.
- Finding IDs stay stable while the rule, resource, field and target stay the same.
