# Permissions

## Assessment

`assess`, `compare`, `diff`, `profile` and `rules` need no cluster, no credential and no network.

## Snapshot

`snapshot` sends only `GET` requests. These are all of them:

| Request | Needed for | Default |
|---|---|---|
| `/version`, `/api`, `/apis` and each group version | Server version and API kinds | always |
| `list storageclasses`, `csidrivers` | Storage rules | always |
| `list volumesnapshotclasses` | Snapshot rule | if the API is served |
| `list ingressclasses`, `gatewayclasses` | Networking rules | if the API is served |
| `list runtimeclasses` | Runtime class rule | always |
| `get namespaces/NAME` | Pod Security level | with `--namespace` |
| `list resourcequotas` in the namespace | Quota rule | with `--include-quotas` |
| `list nodes` | Platforms, devices and topology keys | with `--include-nodes` |

The transport checks the method, host, path and query of each request before it leaves the process. Everything else is rejected, including Secrets, ConfigMaps, Pods, logs and every write.

Apply the role with an administrator account. The files use the namespace `demo`, so change it first:

```bash
kubectl --context my-cluster apply -f examples/rbac/snapshot.yaml
kubectl --context my-cluster apply -f examples/rbac/snapshot-namespace.yaml
kubectl --context my-cluster apply -f examples/rbac/snapshot-nodes.yaml
```

| File | Grants |
|---|---|
| [`snapshot.yaml`](../examples/rbac/snapshot.yaml) | `list` on six kinds of cluster-wide classes |
| [`snapshot-namespace.yaml`](../examples/rbac/snapshot-namespace.yaml) | `get` on one named namespace and `list` on its quotas |
| [`snapshot-nodes.yaml`](../examples/rbac/snapshot-nodes.yaml) | `list` on nodes. Kubernetes cannot limit this to some fields, so the credential can read all node details even though the profile keeps only a summary |

A missing permission does not stop the snapshot. The section is recorded as `forbidden`, and results that need it are `unknown`. Use `--require storageClasses` if you want exit code 3 instead.

## Dry run

`validate` needs `create`, because the API server authorises a dry run like a real request. The same credential could therefore create real objects with another tool. Use a separate account, limited to one namespace of a test cluster: [`dry-run.yaml`](../examples/rbac/dry-run.yaml). [Dry run](validation.md) has the details.

## Kubeconfig files

A kubeconfig can name a program that prints credentials, and client libraries run it. Use kubeconfig files from trusted sources only. KubeTraverse prints a warning when a context uses such a program.

Contexts that disable TLS verification, or use plain HTTP to another host, are rejected unless you pass `--allow-insecure-tls`.

## What a profile contains

Class names, provisioners, controller names, API kinds, Pod Security levels, quota limits and platform summaries. It never contains node names, server addresses, user names, credentials, annotations or StorageClass parameters.

The names alone can still be sensitive. A custom API group often contains a company name. Read the file before you publish it.
