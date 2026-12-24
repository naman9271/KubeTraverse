# ADR-010: No telemetry, and only honest claims about use

Status: accepted. Date: 2026-12-24. Review: after the first three pilots.

## Context

A new project wants to know whether anyone uses it. A tool that reads clusters must not report home to find out.

## Options

1. Anonymous telemetry that can be turned off.
2. Telemetry that has to be turned on.
3. None. Learn from issues, interviews and pilots.

## Decision

Option 3. There is no update check either. Stars, downloads and page views are not counted as users. A user, a pilot or a partner is mentioned only with permission. Failed pilots are published too.

## Consequences

- Growth is hard to measure, and that is acceptable.
- The current number of independent users is zero, and the documentation says so.
- Roles and decisions are described in [GOVERNANCE.md](../../GOVERNANCE.md).

## Evidence

The system call test shows that offline commands open no connections. Live commands contact only the selected API server.
