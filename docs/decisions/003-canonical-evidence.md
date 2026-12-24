# ADR-003: Canonical JSON, digests and stable IDs

Status: accepted. Date: 2026-12-24. Review: before schema 1.0.

## Context

Reports from different days have to be comparable. That needs IDs that survive a reworded message and digests that ignore formatting.

## Options

1. RFC 8785 (JCS). It is a standard, but it converts numbers to floating point.
2. JSON with sorted keys, original digits and a versioned name.
3. A binary format.

## Decision

Option 2, named `kubetraverse-canonical-json/v1`. Kubernetes quantities and integers keep their exact form, and Go's standard library can produce it.

A finding ID is a hash of the rule, resource, field and target. Message, severity, time and tool version are left out. The findings digest covers all findings without file names and lines, because moving an object to another file changes nothing about it.

## Consequences

- Other languages need a few lines of code to compute a digest. [Schemas](../schemas.md#canonical-form) describes the steps.
- A rule that changes its meaning keeps the finding ID. Comparisons therefore look at the rule version too and report `not_comparable`.
- The input digest covers sanitised content only. A change to a Secret value is invisible in it. Hashing the raw values would have allowed people to guess short secrets.

## Evidence

Determinism is covered by AT-26, comparison by AT-27 and AT-28.
