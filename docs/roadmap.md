# Roadmap

There are no dates here. The order can change after the first conversations with users.

## Before 0.1.0

- [x] Turn on private vulnerability reporting in the repository settings
- [ ] Search trademark registers for the name
- [x] Run the workflows on GitHub for the first time, including macOS
- [x] Run the K3s, k0s, fuzzing and benchmark jobs on GitHub
- [ ] Set up a key for signed tags
- [ ] Tag `v0.1.0-rc.1` to run the release workflow for the first time
- [ ] Tag the release, then check its signature and installation from another machine

## Before 0.2.0

- [ ] Five [interviews and three pilots](research/pilot-guide.md) with people other than the author
- [ ] Fix the problems they find, or explain why not
- [ ] A review of the dry run by a second person
- [ ] Ask the maintainer of kubeport, a separate project, about [working together](research/upstream.md), and decide

## How progress is measured

Only things that can be checked count: completed pilots, issues from other people, public integrations and merged changes from others. All four are at zero. The goals for the first year are three pilots, five independent users, two integrations and five outside contributors. [Requirement coverage](traceability.md) lists the technical measures.

## Ideas that need a user first

- A shared report format, agreed with Crane, Velero or another project
- More distributions, each with an automated test
- Live tests on EKS, AKS and GKE
- A Krew plugin, a container image and Windows builds
- Declarations and configuration in the Go library

## Before 1.0

- People other than the author use it regularly
- A stable schema with a written policy for changes
- An independent security review
- More than one maintainer, or an honest statement that there is only one

## Not planned

Running a migration or a backup, changing manifests in place, an admission controller, a hosted service, telemetry, cloud provider access and scores.

## Funding

You can support maintenance through [GitHub Sponsors](https://github.com/sponsors/naman9271). No grant has been requested or received. Grant programmes have their own rules about generated text, so an application has to be written by a person, and existing generated parts have to be disclosed.
