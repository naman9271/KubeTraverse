# Changelog

Versions follow [semantic versioning](https://semver.org/). Before 1.0, minor versions can contain breaking changes. Changes to rules and schemas are listed separately, because they can change the result of a CI job.

## Unreleased

First experimental version, planned as 0.1.0.

### Added

- `snapshot` records a sanitised capability profile with read-only requests.
- `assess` checks rendered manifests offline against one or more profiles.
- `compare` and `diff` show changes between profiles and reports.
- `profile validate`, `profile merge` and `profile seal` maintain profiles.
- `validate` sends optional server-side dry runs.
- `rules list` and `rules explain` document the rules.
- Reports as text, JSON, Markdown and SARIF.
- A Go package for offline assessment.

### Rules

- Rule set 0.1.0 with 29 rules, all in version 1.

### Schemas

- Version 0.1.0 of the profile, declarations, configuration, assessment, comparison and validation documents.
