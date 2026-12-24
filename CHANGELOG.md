# Changelog

Versions follow [semantic versioning](https://semver.org/). Before 1.0, minor versions can contain breaking changes. Changes to rules and schemas are listed separately, because they can change the result of a CI job.

## 0.1.0 (not released yet)

First experimental version.

### Added

- `snapshot` records a sanitised capability profile with read-only requests.
- `assess` checks rendered manifests offline against one or more profiles.
- `compare` and `diff` show changes between profiles and reports.
- `profile validate`, `profile merge` and `profile seal` maintain profiles.
- `validate` sends optional server-side dry runs.
- `rules list` and `rules explain` document the rules.
- Reports as text, JSON, Markdown and SARIF.
- A Go package for offline assessment.
- `drift` and `monitor` report only what changed, between Git revisions, manifests or profiles.
- `simulate` calculates the effect of a change set, and `remediate` suggests mechanical changes as JSON Patch, Kustomize overlay or Velero mapping.
- `matrix` assesses one application against several profiles or live clusters.
- `impact`, `graph` and `plan` show who depends on what, and in which order to prepare a move.
- `passport` creates and checks a bundle of one assessment.
- `images` and `sandbox test` produce evidence that `assess --evidence` reads. Both need explicit consent.
- `scan` and rule packs in YAML.
- HTML reports and SVG badges.
- `--mode strict`, which fails on every unknown result.
- `snapshot --include-controllers`, and the profile sections for admission configurations, priority classes, controllers and node groups.

### Rules

- Rule set 0.1.0 with 42 rules. `KT-ADM-001`, `KT-API-002`, `KT-COMP-001`, `KT-COMP-003`, `KT-COMP-005`, `KT-GRAPH-001`, `KT-STOR-002` and `KT-STOR-004` are in version 2, the others in version 1.
- A Pod that violates the enforced Pod Security level is a potential blocker, with the result `unknown`, until a declaration says that no exemption exists. `--fail-on warning` does not catch it. Use `--mode strict` or `--unknown-policy fail`.
- `KT-GRAPH-001` warns about a namespace that does not exist on the target. A missing governing Service or image pull Secret is a warning and no longer a blocker, because the Pods can still start.

### Security

- YAML aliases and long keys can no longer use up the memory, and patches, rule packs and simulations stop at their limits and at `--timeout`.
- `passport verify` compares every statement of a passport with its report.
- `--out` refuses to replace a file that the command reads.
- `sandbox test` accepts a short list of volume types only, refuses remote Docker engines and removes its cluster after a hang-up or a second interrupt.
- Commands, probe queries, volume attributes and FlexVolume options are discarded whatever their type is.

### Schemas

- Version 0.1.0 of all documents that the commands read and write.
