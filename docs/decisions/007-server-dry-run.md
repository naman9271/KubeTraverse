# ADR-007: Dry run only by explicit request

Status: accepted, review by a second person open. Date: 2026-12-24. Review: before the first stable release.

## Context

Only the API server knows its own admission configuration. A dry run asks it, but the request is a write request that differs from a real one by a single parameter.

## Options

1. No dry run.
2. Dry run as part of `assess`.
3. A separate command with its own safeguards.

## Decision

Option 3. `validate` needs `--server-dry-run` and the context name twice. The transport accepts only `POST` requests with exactly `dryRun=All` to seven kinds in the approved namespaces. Requests are sent once. An existing object leads to `conflict` and never to a patch. Namespaces are not created.

Pods, Secrets, RBAC objects and custom resources are not on the list. Pods and custom resources have the most webhooks with unexpected effects, Secrets would send sensitive values, and RBAC objects can escalate rights.

## Consequences

- The answer covers a Deployment but not its Pods. The report states this, and `KT-ADM-001` checks the Pod template statically.
- The credential needs `create`, because Kubernetes has no permission for dry runs only.
- Changed fields are reported as paths without values.

## Evidence

AT-31 to AT-34, and live tests on kind and K3s that check afterwards that nothing was stored.
