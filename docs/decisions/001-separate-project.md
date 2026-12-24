# ADR-001: A separate project that works with other tools

Status: provisional. Date: 2026-12-24. Review: before the first release, and when kubeport 0.2 appears.

## Context

[kubeport](https://github.com/vikozs/kubeport) already checks manifests against distribution profiles and translates them. The specification asked for a comparison, five interviews and contact with its maintainer before any code was written.

The comparison was done. The project owner then asked for the full implementation. The interviews and the contact have not happened yet.

## Options

1. Contribute a live collector and evidence model to kubeport.
2. Build a separate tool with an open file format.
3. Stop.

## Decision

Option 2, for now. The collector, coverage and evidence model change what a result means, and they are easier to judge as working code. Translation, distribution profiles and migration stay out of scope, because other tools do them.

## Consequences

- Some checks exist in both tools. The README sends people to kubeport when it fits better.
- The need for this tool is an assumption until independent users confirm it.
- The collector and the schemas are kept separate from the rules so that they could move to another project.

Reconsider option 1 if kubeport ships a live profile, or if its maintainer is interested. Reconsider option 3 if fewer than three of five interview partners have the problem.

## Evidence

[Comparison](../research/comparison.md), [state of the upstream contact](../research/upstream.md), [interview plan](../research/pilot-guide.md).
