# ADR-004: Identity and scope of objects

Status: accepted. Date: 2026-12-24. Review: when users report wrong matches.

## Context

References in manifests are incomplete. Namespaces are often missing, the same kind exists in several API groups, and a file cannot say whether an unknown custom kind is namespaced.

## Options

1. Use the text as it is, and treat a missing namespace as `default`.
2. Use the target's discovery data to normalise everything.
3. Use a table for built-in kinds and definitions for custom kinds. Leave the rest open.

## Decision

Option 3.

- The identity of an object is its group, kind, namespace and name. The API version is not part of it, so two versions of one object are duplicates. Duplicates are an error.
- Groups that Kubernetes moved, such as Ingress in `extensions`, are mapped to their current group for the identity. The exact version is still checked by the API rules.
- A missing namespace stays missing unless the user passes one. It is never applied to objects that are cluster-scoped or have an unknown scope.
- The scope of a custom kind comes from its definition in the input or from the target profile.

## Consequences

- Without `--namespace`, some checks are `unknown` or limited, and the report says so.
- The same input can be assessed for several targets, because its identity does not depend on them.

## Evidence

AT-01 to AT-05.
