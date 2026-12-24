# Comparison with other tools

Before building KubeTraverse, the question was whether existing tools already do its job. Each tool was run on the same small fixtures on 2026-12-24. All commands and outputs are in [`outputs/`](outputs).

| Tool | Version | Target information |
|---|---|---|
| [kubeport](https://github.com/vikozs/kubeport) | v0.1.0, commit `64ca48b` | Its built-in profiles `k3s:1.34` and `k8s:1.34`, and two [custom profiles](outputs/kubeport-profiles) written by hand for the test clusters |
| [Crane](https://github.com/migtools/crane) | v0.11.1 | The live kind and K3s clusters |
| [Kubeconform](https://github.com/yannh/kubeconform) | v0.8.0 | Kubernetes 1.37.0 schemas |
| [Pluto](https://github.com/FairwindsOps/pluto) | v5.24.7 | Kubernetes 1.37.0 |
| KubeTraverse | 0.1.0-dev | Profiles that it recorded from the same two clusters |

Kubeconform and Pluto had nothing to report for these files, which is correct: the manifests are valid and use current APIs. They answer a different question.

## Results

**A StatefulSet with the StorageClass `gp3`.** Neither cluster has this class.

| Tool | Result |
|---|---|
| kubeport, built-in | Error for K3s with `local-path` as a suggested fix. Warning for Kubernetes, with the advice to use a custom profile |
| kubeport, custom | Error for both, with a suggested fix |
| Crane | Compatible with both |
| KubeTraverse | Blocker for both |

**An Ingress with the class `traefik`.** K3s has this class, and kind has no IngressClass.

| Tool | Result |
|---|---|
| kubeport, built-in and custom | No findings. A profile can state the default class, but not the list of classes |
| Crane | Compatible with both |
| KubeTraverse | Passes on K3s, blocker on kind |

**A privileged Deployment.** The namespace on kind enforces the `restricted` Pod Security level. The one on K3s has no level.

| Tool | Result |
|---|---|
| kubeport, built-in | Four notes about settings that other targets refuse |
| kubeport, custom | Four errors for kind, each with an automatic fix. Notes for K3s |
| Crane | Compatible with both |
| KubeTraverse | Warning for kind, `unknown` for K3s |

**Two custom resources.** One has its definition in the same bundle, and the other has none.

| Tool | Result |
|---|---|
| kubeport, custom | Reports the one without a definition: a warning for kind and an error for K3s |
| Crane | Reports both as incompatible |
| KubeTraverse | Blocker for the one without a definition, `unknown` for the other until its definition is installed |

The first two fixtures were also deployed. On both clusters the claim stayed `Pending` with the event `storageclass.storage.k8s.io "gp3" not found`, and the Ingress received an address on K3s only.

## What this shows

**A well-kept kubeport profile finds most of the same problems**, and kubeport can also fix them. For a chart that has to run on several distributions, it is the better choice.

**Crane already checks API versions** against a live cluster or an exported list. That part of KubeTraverse is not new.

What remained after this comparison is narrower than a new linter:

1. The profile is recorded from the cluster instead of written by hand, with the time and source of each fact. It includes all classes, not just defaults.
2. The profile says what could not be read. A forbidden list does not look like an empty one, and the result is `unknown`.
3. Two profiles or two reports can be compared, and a problem counts as solved only if the new evidence shows it.

This may not last. The [founding document](https://github.com/vikozs/kubeport/blob/main/docs/founding-document.md) of kubeport plans a `profile init` for version 0.2 that reads a live cluster with a read-only role. If that arrives, adding coverage and sources there may help users more than a second tool. [ADR-001](../decisions/001-separate-project.md) says when to reconsider.

## Limits of this comparison

The author of KubeTraverse chose the fixtures. The newest built-in kubeport profiles are for Kubernetes 1.34, while the clusters ran 1.37. For Crane only `validate` was tried. Velero, Kyverno, OPA and Sonobuoy were not run, because they solve other problems: backups, general policy and conformance.
