# ADR-008: A digest now, signatures later

Status: accepted. Date: 2026-12-24. Review: when profiles are exchanged between organisations.

## Context

A profile travels from the platform team to the application team. The reader wants to know whether it was changed, and by whom.

## Options

1. Nothing.
2. A digest in the file.
3. A signature with a trust policy.

## Decision

Option 2. Every profile contains a digest, and commands refuse a profile that does not match it. `profile seal` renews the digest after a deliberate change.

Signatures are left to existing tools. For example, `cosign sign-blob` can sign the file, and a reviewed Git repository can serve the same purpose.

## Consequences

- The digest detects accidents and not attacks. The documentation says this wherever the digest is mentioned.
- A signature proves who signed a profile. It cannot prove that the facts are true.

## Evidence

Tests for changed, unsealed and merged profiles.
