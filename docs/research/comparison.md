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

## Five small applications on K3s

A second round used one small manifest for each kind of problem. The question was what each tool says about K3s v1.37 before a move from kind v1.37.

| Tool | StorageClass `standard` | PriorityClass `urgent` | RuntimeClass `move-runtime` | `policy/v1beta1` budget | Nothing wrong |
|---|---|---|---|---|---|
| Pluto v5.24.7, KubePug v1.7.1 | – | – | – | found | – |
| Kubeconform v0.8.0 | – | – | – | no schema | valid |
| Crane v0.11.1 `validate` | – | – | – | found | passes |
| kubeport, `k3s:1.34` | found, with a fix | – | – | found, with a fix | notes |
| KubeTraverse | blocker | blocker | blocker | blocker | no blocker, and a note that the namespace does not exist yet |

On K3s the first three did not start and the API server refused the fourth. The first three ran on kind. KubePug was downloaded without a published checksum to compare with.

**Velero v1.19.0** was tried with the application that needs `standard`. Without a mapping the restore reported `Completed`, while the claim stayed `Pending` with `storageclass "standard" not found`. With the ConfigMap from `remediate --format velero` the claim was bound and the application ran. The two tools fit together: Velero moves the data, and KubeTraverse shows before the restore what has to be mapped.

## What this shows

**A well-kept kubeport profile finds most of the same problems**, and kubeport can also fix them. For a chart that has to run on several distributions, it is the better choice.

**Crane already checks API versions** against a live cluster or an exported list. That part of KubeTraverse is not new.

What remained after this comparison is narrower than a new linter:

1. The profile is recorded from the cluster instead of written by hand, with the time and source of each fact. It includes all classes, not just defaults.
2. The profile says what could not be read. A forbidden list does not look like an empty one, and the result is `unknown`.
3. Two profiles or two reports can be compared, and a problem counts as solved only if the new evidence shows it.

This may not last. The [founding document](https://github.com/vikozs/kubeport/blob/main/docs/founding-document.md) of kubeport plans a `profile init` for version 0.2 that reads a live cluster with a read-only role. If that arrives, adding coverage and sources there may help users more than a second tool. [ADR-001](../decisions/001-separate-project.md) says when to reconsider.

## Limits of this comparison

The author of KubeTraverse chose the fixtures. The newest built-in kubeport profiles are for Kubernetes 1.34, while the clusters ran 1.37. For Crane only `validate` was tried. The results of the second round are summarised here, and its full output is not stored. Kyverno, OPA and Sonobuoy were not run, because they solve other problems: general policy and conformance.
