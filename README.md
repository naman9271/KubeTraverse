# KubeTraverse

KubeTraverse tells you which Kubernetes manifests will not fit a target cluster, and which questions the available evidence cannot answer.

It works in two steps. `snapshot` reads what a cluster offers, such as API versions, StorageClasses and IngressClasses, and writes a small profile without names of nodes, endpoints or credentials. `assess` then checks rendered manifests against that profile offline. Each check ends as `pass`, `fail` or `unknown`, and each result points to its evidence.

```console
$ kubetraverse assess --input testdata/fixtures/ingress/manifests --target testdata/profiles/kind-1.37.json

BLOCKER  KT-NET-001  IngressClass/traefik
  IngressClass "traefik" is not present in the complete target inventory. The target has no
  IngressClasses.
  at    testdata/fixtures/ingress/manifests/site.yaml:18 /spec/ingressClassName
  path  Ingress/demo/site -> IngressClass/traefik
  next  Use a class that the target offers, or install the matching ingress controller.
```

The same manifest passes against `testdata/profiles/k3s-1.37.json`, because K3s ships Traefik. If the collector had not been allowed to list IngressClasses, the result would be `unknown` and would name the missing permission.

> **Status: experimental.** 0.1.0 is the first version. Published builds are on the [releases page](https://github.com/naman9271/KubeTraverse/releases); until one is there, install from source. The schemas can still change. Nobody except the author has tested it so far.

## Try it

You need Go 1.27.5 or later. The demo runs offline with recorded profiles:

```bash
git clone https://github.com/naman9271/KubeTraverse.git
cd KubeTraverse
examples/demo/run.sh
```

To install the command:

```bash
go install github.com/naman9271/kubetraverse/cmd/kubetraverse@latest
```

The module path is lower case. [The quickstart](docs/quickstart.md) continues with your own cluster and manifests.

## Use it with your cluster

```bash
kubetraverse snapshot --context my-cluster --namespace demo --out target.json
helm template demo ./chart --namespace demo > rendered.yaml
kubetraverse assess --input rendered.yaml --target target.json
```

`snapshot` needs permission to list a few cluster-wide classes and nothing else. [Permissions](docs/permissions.md) has the exact role.

## What it checks

There are 42 rules for [storage, networking, identity, admission, compute, controllers, images, APIs, dependencies and evidence](docs/rules.md). Some examples:

- A claim names a StorageClass that the target does not have, or the provisioner behind the same name is a different one.
- An Ingress names a missing class, or relies on a default class when there are two.
- A custom resource has no definition on the target.
- A Pod template violates the Pod Security level of its namespace.
- A ServiceAccount depends on the identity service of one cloud provider.

It can also tell you [what a pull request newly breaks](docs/commands.md#drift), [what a change would solve](docs/commands.md#simulate), [which fixes are mechanical](docs/commands.md#remediate) and [how one application does on several clusters](docs/commands.md#matrix). [All commands](docs/commands.md)

You can compare [two profiles or two reports](docs/quickstart.md#compare), write SARIF or Markdown, [gate a CI job](docs/ci.md), and confirm results on a test cluster with an optional [server-side dry run](docs/validation.md).

## What it does not do

A passing report does not mean that the workload will run. KubeTraverse does not test traffic, free capacity or data, and it does not migrate or install anything. It suggests changes but never applies them. [Limitations](docs/limitations.md) lists the known gaps.

## Other tools

| Tool | Use it to |
|---|---|
| [kubeport](https://github.com/vikozs/kubeport) | Check and translate manifests for a distribution, with profiles that ship with the tool |
| [Crane](https://github.com/migtools/crane) | Export, transform and move workloads, and check that a target serves their API versions |
| [Kubeconform](https://github.com/yannh/kubeconform) | Validate manifests against the Kubernetes schemas |
| [Pluto](https://github.com/FairwindsOps/pluto) | Find deprecated API versions |
| [Velero](https://velero.io/) | Back up and restore data |

kubeport is the closest one, and it can apply its fixes. If you want to know whether a chart fits K3s or OpenShift in general, use it. KubeTraverse checks against one real cluster, from evidence that it collected there, and says so when evidence is missing. [The comparison](docs/research/comparison.md) shows the output of each tool on the same manifests.

## Privacy

- Assessment makes no network requests and starts no other programs. `drift` runs Git to read stored files, and only `images` and `sandbox test` reach registries or start containers, after you name what is allowed. [A test](integration/offline.sh) checks this at the system call level.
- Live commands need an explicit `--context`. The transport rejects every request that is not on a short list of reads.
- Secrets are never requested. Values from Secrets, ConfigMaps, environment variables, arguments and annotations never reach a report. Two annotations are an exception because they hold a class name: `kubernetes.io/ingress.class` and `volume.beta.kubernetes.io/storage-class`.
- There is no telemetry.

A profile still describes your cluster. Read it before you share it.

## Tested with

| Component | Versions |
|---|---|
| Kubernetes | v1.37.0 and v1.35.0 on kind v0.33.0, K3s v1.37.4+k3s1 on k3d v5.9.0, k0s v1.34.2 |
| Platform | Linux amd64. On macOS arm64 only the unit tests and the demo |

Other versions and platforms may work, but [nobody has tested them](docs/compatibility.md).

## Documentation

- [Quickstart](docs/quickstart.md), [troubleshooting](docs/troubleshooting.md) and [examples](examples/README.md)
- [Rules](docs/rules.md), [evidence model](docs/evidence-model.md) and [limitations](docs/limitations.md)
- [Permissions](docs/permissions.md), [dry run](docs/validation.md) and [threat model](docs/threat-model.md)
- [All commands](docs/commands.md), [CI](docs/ci.md), [schemas](docs/schemas.md) and [Go library](docs/library.md)
- [Architecture](docs/architecture.md), [decisions](docs/decisions/README.md), [benchmarks](docs/benchmarks/README.md) and [requirement coverage](docs/traceability.md)
- [Contributing](CONTRIBUTING.md), [security](SECURITY.md), [governance](GOVERNANCE.md) and [roadmap](docs/roadmap.md)

## Support

If KubeTraverse helps you, you can [sponsor its maintenance](https://github.com/sponsors/naman9271).

## Licence

[Apache License 2.0](LICENSE). Third-party licences are in [THIRD_PARTY_LICENSES.txt](THIRD_PARTY_LICENSES.txt).
