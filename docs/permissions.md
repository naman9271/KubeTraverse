# Permissions

## Assessment

`assess`, `compare`, `diff`, `profile`, `rules`, `scan`, `simulate`, `remediate`, `impact`, `graph`, `plan`, `drift`, `passport` and `badge` need no cluster, no credential and no network. The same is true for `matrix` and `monitor` without `--context`. With `--context` they send the same requests as `snapshot`.

`images` contacts the registries that you name. `sandbox test` uses Docker and kind on your machine and never reads your kubeconfig.

## Snapshot

`snapshot` sends only `GET` requests. These are all of them:

| Request | Needed for | Default |
|---|---|---|
| `/version`, `/api`, `/apis` and each group version | Server version and API kinds | always |
| `list storageclasses`, `csidrivers` | Storage rules | always |
| `list volumesnapshotclasses` | Snapshot rule | if the API is served |
| `list ingressclasses`, `gatewayclasses` | Networking rules | if the API is served |
| `list runtimeclasses` | Runtime class rule | always |
| `list priorityclasses` | PriorityClass references | always |
| `list validatingwebhookconfigurations`, `mutatingwebhookconfigurations`, `validatingadmissionpolicies`, `validatingadmissionpolicybindings` | Admission rule | if the API is served |
| `get namespaces/NAME` | Pod Security level | with `--namespace` |
| `list resourcequotas` in the namespace | Quota rule | with `--include-quotas` |
| `list nodes` | Platforms, size, zones, taints and devices of node groups | with `--include-nodes` |
| `list deployments`, `daemonsets`, `statefulsets` in all namespaces, `get endpoints` of webhook Services | State of well-known controllers and webhooks | with `--include-controllers` |

The transport checks the method, host, path and query of each request before it leaves the process. Everything else is rejected, including Secrets, ConfigMaps, Pods, logs and every write.

Apply the role with an administrator account. The files use the namespace `demo`, so change it first:

```bash
kubectl --context my-cluster apply -f examples/rbac/snapshot.yaml
kubectl --context my-cluster apply -f examples/rbac/snapshot-namespace.yaml
kubectl --context my-cluster apply -f examples/rbac/snapshot-nodes.yaml
kubectl --context my-cluster apply -f examples/rbac/snapshot-controllers.yaml
```

| File | Grants |
|---|---|
| [`snapshot.yaml`](../examples/rbac/snapshot.yaml) | `list` on cluster-wide classes and admission configurations |
| [`snapshot-namespace.yaml`](../examples/rbac/snapshot-namespace.yaml) | `get` on one named namespace and `list` on its quotas |
| [`snapshot-nodes.yaml`](../examples/rbac/snapshot-nodes.yaml) | `list` on nodes. Kubernetes cannot limit this to some fields, so the credential can read all node details even though the profile keeps only a summary |
| [`snapshot-controllers.yaml`](../examples/rbac/snapshot-controllers.yaml) | `list` on Deployments, DaemonSets and StatefulSets, and `get` on Endpoints, in all namespaces. The credential can read every workload, while the profile keeps only the names of known controllers and their replica counts |

A missing permission does not stop the snapshot. The section is recorded as `forbidden`, and results that need it are `unknown`. Use `--require storageClasses` if you want exit code 3 instead.

## Dry run

`validate` needs `create`, because the API server authorises a dry run like a real request. The same credential could therefore create real objects with another tool. Use a separate account, limited to one namespace of a test cluster: [`dry-run.yaml`](../examples/rbac/dry-run.yaml). [Dry run](validation.md) has the details.

## Kubeconfig files

A kubeconfig can name a program that prints credentials, and client libraries run it. Use kubeconfig files from trusted sources only. KubeTraverse prints a warning when a context uses such a program.

Contexts that disable TLS verification, or use plain HTTP to another host, are rejected unless you pass `--allow-insecure-tls`.

## What a profile contains

Class names, provisioners, controller names, API kinds, Pod Security levels, quota limits, platform summaries, node taints, and the names, rules and selectors of admission webhooks and policies. It never contains node names, server addresses, user names, credentials, annotations or StorageClass parameters.

The names alone can still be sensitive. A custom API group often contains a company name. Read the file before you publish it.
