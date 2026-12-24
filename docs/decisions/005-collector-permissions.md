# ADR-005: A fixed list of read requests

Status: accepted. Date: 2026-12-24. Review: whenever a new section is proposed.

## Context

A collector with broad rights would be refused by careful operators, and its output could contain private details.

## Options

1. Use the `view` role and filter the result.
2. Request a short list of cluster-wide classes, with everything else optional.
3. Ask operators to write profiles by hand.

## Decision

Option 2. The transport holds the list, and rejects everything else, even if other code asks for it. Nodes, quotas and namespaces need an explicit option. Only named fields are copied to the profile, so new API fields do not appear in it by accident.

CustomResourceDefinitions are not listed. Discovery already shows which kinds are served, and definitions can be large.

## Consequences

- Existing Secrets, ServiceAccounts, Services and workloads on the target are unknown. The user includes or declares them.
- Listing nodes gives the credential access to all node details, even though the profile contains only a summary. The option is off by default.
- StorageClass parameters are not collected, because they can contain account details.

## Evidence

Guard tests, AT-30, and a live run with exactly the [documented role](../permissions.md).
