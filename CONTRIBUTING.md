# Contributing

Reports of wrong results are the most useful contribution right now, especially from clusters that are not in the [compatibility table](docs/compatibility.md).

## Before you write code

Open an issue for new rules, new collected data, schema changes and new dependencies. Small fixes can go straight to a pull request.

Some things will not be accepted because they are out of scope: migration, manifest rewriting, telemetry, access to Secrets, and checks that need a network connection during an assessment.

## Set up

You need Go 1.27.5 or later and [golangci-lint](https://golangci-lint.run/) v2.16.0.

| Command | Purpose |
|---|---|
| `make check` | Format, vet, linter, tests and build |
| `make race` | Tests with the race detector |
| `make cover` | Coverage. CI requires 80 percent |
| `make docs` | Update the generated files after you change a rule or a dependency |
| `make golden` | Update the expected reports. Review the diff |
| `make fuzz` | Short fuzzing runs |
| `make offline` | Check with `strace` that assessment opens no connection |
| `make integration-kind`, `make integration-k3s` | Create a cluster, run the live tests and delete the cluster |

The integration tests need Docker, and `integration/tools.sh DIRECTORY` downloads verified versions of kind, k3d, kubectl, Helm and Kustomize for Linux amd64. The scripts create and delete only clusters named `kubetraverse-it`, and they never touch your kubeconfig.

## Expectations

- **Rules** need cases for pass, fail and unknown, including forbidden and partial coverage. They must name their evidence. [How to add a rule](docs/architecture.md#add-a-rule)
- **Fixtures** use made-up names and values. Never copy manifests from a real environment.
- **Changed behaviour** needs an entry in the [changelog](CHANGELOG.md). A rule with a new meaning gets a new version.
- **Commits** have one purpose and a short title, for example `fix(storage): handle an empty class name`.
- **Generated text or code** is your responsibility. Say so in the pull request if a tool wrote a substantial part.

By contributing you agree to license your work under the [Apache License 2.0](LICENSE).

Please follow the [code of conduct](CODE_OF_CONDUCT.md). Security problems belong in a [private report](SECURITY.md).
