# ADR-009: Support only what was tested

Status: accepted. Date: 2026-12-24. Review: with every release.

## Context

"Works with every Kubernetes distribution" is easy to write and expensive to prove.

## Options

1. Claim support for everything that follows the Kubernetes API.
2. List only the versions that ran in the integration tests.

## Decision

Option 2. The first release covers one Kubernetes version on kind and one on K3s. A new entry needs an automated test or a public report from a user.

A release is built only from a tag, after the tests passed on both clusters. It contains archives for Linux and macOS, checksums, a bill of materials, provenance and a keyless signature. The workflow creates a draft, and a person publishes it.

## Consequences

- The table in [Compatibility](../compatibility.md) is short.
- Windows is not built, because file permissions and atomic replacement were not checked there.
- Schemas and rules have their own versions, because a new rule can change the result of a CI job.

## Evidence

[Compatibility](../compatibility.md) and the release workflow. No release exists yet.
