# Schemas

The files in [`schemas/v0.1`](../schemas/v0.1) use JSON Schema 2020-12. The binary contains them and checks every document that it reads or writes as JSON. References to remote schemas are disabled.

| Kind | Schema | Written by | Example |
|---|---|---|---|
| `CapabilityProfile` | [capability-profile](../schemas/v0.1/capability-profile.schema.json) | `snapshot`, `profile merge`, `profile seal` | [edge.json](../profiles/examples/edge.json) |
| `CapabilityDeclarations` | [declarations](../schemas/v0.1/declarations.schema.json) | you | [declarations.yaml](../profiles/examples/declarations.yaml) |
| `KubeTraverseConfig` | [config](../schemas/v0.1/config.schema.json) | you | [kubetraverse.yaml](../examples/config/kubetraverse.yaml) |
| `AssessmentReport` | [assessment-report](../schemas/v0.1/assessment-report.schema.json) | `assess` | [golden reports](../testdata/golden) |
| `ComparisonReport` | [comparison-report](../schemas/v0.1/comparison-report.schema.json) | `compare`, `diff` | |
| `ValidationReport` | [validation-report](../schemas/v0.1/validation-report.schema.json) | `validate` | |

## Rules for readers

- **Version.** Read `kind` and `schemaVersion` first. 0.1.x documents can be read by any 0.1 reader. Reject other versions.
- **Unknown fields.** They are errors, except under `extensions`. Use names with a prefix that you own there. Extensions are kept, are covered by the digest and never influence a result.
- **Coverage first.** An empty list in a profile proves absence only if its section has the coverage `complete` or `not_served`. [Evidence model](evidence-model.md#coverage)
- **Outcome is not severity.** Check `outcome` before `severity`. An `unknown` with severity `blocker` is an open question, not a confirmed blocker.
- **Times.** `collectedAt` and `assessedAt` are UTC timestamps in RFC 3339 format. They are not part of the finding IDs or the findings digest.

The experimental schemas can change with each 0.x minor version. The [changelog](../CHANGELOG.md) will describe each change and how to migrate.

## Canonical form

Digests use the canonicalisation `kubetraverse-canonical-json/v1` and SHA-256:

1. Object keys are sorted by their bytes, at every level.
2. There is no whitespace between tokens and no newline at the end.
3. Numbers keep the digits that they were written with.
4. Strings use Go's `encoding/json` escaping without HTML escaping. U+2028 and U+2029 are escaped.
5. Arrays keep their order. The tool sorts lists that have no meaningful order before it writes them.

For a profile, the `integrity` field is removed before the digest is computed.

`profile validate` checks the schema, the evidence references and the digest. `profile seal` writes a new digest after a deliberate change.

## SARIF

SARIF output follows version 2.1.0 and is tested against the OASIS schema. Failures and unknown results are included, and passed checks are not. Rule IDs are stable, and the finding ID is stored as a partial fingerprint. File paths are written as you passed them with `--input`, so run the command from the root of the repository.
