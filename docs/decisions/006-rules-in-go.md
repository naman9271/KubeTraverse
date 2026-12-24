# ADR-006: Rules are Go code without plugins

Status: accepted. Date: 2026-12-24. Review: when several users ask for their own rules.

## Context

Rules need references between objects, coverage and versions. Users may also want to add their own.

## Options

1. Go functions in the binary.
2. Rego or CEL policies.
3. A declarative YAML format.
4. External programs.

## Decision

Option 1. A rule is a pure function that gets facts and the graph. It returns results that must name their evidence or their gap, and the engine rejects results that do not. External programs would break the promise that an assessment starts nothing and contacts nobody.

## Consequences

- A new rule needs a release.
- The rule reference is generated from the same definitions, so it cannot drift from the code.
- Organisation policies belong in Kyverno or OPA, which can read the JSON report.

## Evidence

29 rules in eight categories were written this way. A test checks that every rule has cases for each outcome it can produce.
