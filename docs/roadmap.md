# Roadmap

There are no dates here. The order can change after the first conversations with users.

## Before 0.1.0

- [ ] Ask the kubeport maintainer about [working together](research/upstream.md)
- [ ] Turn on private vulnerability reporting in the repository settings
- [ ] Search trademark registers for the name
- [ ] Run the workflows on GitHub for the first time, including macOS
- [ ] Tag the release, then check its signature and installation from another machine

## Before 0.2.0

- [ ] Five [interviews and three pilots](research/pilot-guide.md) with people other than the author
- [ ] Fix the problems they find, or explain why not
- [ ] A review of the dry run by a second person
- [ ] A decision about working with kubeport

## How progress is measured

Only things that can be checked count: completed pilots, issues from other people, public integrations and merged changes from others. All four are at zero. The goals for the first year are three pilots, five independent users, two integrations and five outside contributors. [Requirement coverage](traceability.md) lists the technical measures.

## Ideas that need a user first

- Import results of runtime tests with their scope and digest
- A report format that Crane or Velero can use
- More distributions, each with an automated test
- LimitRanges and admission policies in the profile
- A Krew plugin, a container image and Windows builds
- Declarations and configuration in the Go library

## Before 1.0

- People other than the author use it regularly
- A stable schema with a written policy for changes
- An independent security review
- More than one maintainer, or an honest statement that there is only one

## Not planned

Migration, backup, manifest rewriting, an admission controller, a hosted service, telemetry, cloud provider access and scores.

## Funding

No funding has been requested or received. Grant programmes have their own rules about generated text, so an application has to be written by a person, and existing generated parts have to be disclosed.
