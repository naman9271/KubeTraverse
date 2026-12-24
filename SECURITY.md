# Security

## Report a problem

Use [private vulnerability reporting](https://github.com/naman9271/KubeTraverse/security/advisories/new) on GitHub. Please do not open a public issue.

Include the version, the command, and a small example with made-up values. Do not send real Secrets, kubeconfig files or production manifests.

This is a project with one maintainer who works on it in their free time. Expect a first answer within about a week. There is no guaranteed time for a fix. You will be named in the advisory if you want to be.

## What counts

- A command changes a cluster, or sends a request that is not documented in [Permissions](docs/permissions.md)
- An assessment opens a connection or starts a program
- A Secret, ConfigMap, environment or annotation value appears in a profile, report or message. The two class annotations named in the [README](README.md#privacy) are expected
- A crafted file reads outside the input directory, bypasses the limits or crashes the command
- Missing evidence is reported as a pass or as proof that something is absent
- A problem in the release process

A wrong result for a rule is an ordinary bug, unless it hides missing evidence.

## Supported versions

There is no release yet. After the first one, only the newest release will get fixes.

The [threat model](docs/threat-model.md) lists the controls and the risks that remain.
