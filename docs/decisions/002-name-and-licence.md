# ADR-002: The name KubeTraverse and the Apache 2.0 licence

Status: accepted by the project owner, trademark check open. Date: 2026-12-24. Review: before the first release.

## Context

The working title was KubePort. A project with that name exists in the same field, so it could not be kept.

## Options

- Names: KubePort, Portability Evidence Toolkit, KubeTraverse.
- Licences: Apache 2.0, MIT, a copyleft licence.

## Decision

The project is called KubeTraverse, the command `kubetraverse`, and rule IDs start with `KT-`. The module path is `github.com/naman9271/kubetraverse`.

The licence is Apache 2.0. The Kubernetes libraries and kubeport use it too, so code can move in both directions, and it contains a patent grant.

## Consequences

- Go treats module paths as case-sensitive. The path is lower case, although the repository is shown as `KubeTraverse`.
- Licences of linked modules are collected in `THIRD_PARTY_LICENSES.txt`, and CI fails when the file is outdated.

## Evidence

On 2026-12-24 no project with this name was found on GitHub, pkg.go.dev, Krew, Homebrew, npm or PyPI. crates.io could not be checked. Nobody has searched trademark registers, and this record is not legal advice.
