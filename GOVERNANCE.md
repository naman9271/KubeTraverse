# Governance

## Roles

| Role | Who | Can do |
|---|---|---|
| Maintainer | [@naman9271](https://github.com/naman9271) | Merge, release, handle security reports, decide |
| Contributor | Anyone with a merged change | Review and propose |

There is one maintainer. That is a risk for anyone who depends on this project, so plan for it.

## Decisions

Most decisions happen in issues and pull requests. The maintainer decides if there is no agreement, and explains why. Decisions that are hard to undo, such as schemas, permissions, scope and the licence, get a [decision record](docs/decisions/README.md) and stay open for comments for at least seven days.

## New maintainers

Someone who has made several good contributions and reviews over at least three months can be invited, or can ask. The existing maintainers decide together. After six months without activity, a maintainer moves to emeritus status and loses write access.

With two or more maintainers, every change needs a review by someone other than its author.

## Releases

1. All checks pass, including the integration tests on kind and K3s.
2. The changelog and the [compatibility table](docs/compatibility.md) are current. Changed rules have a new version.
3. The maintainer creates a signed tag `vX.Y.Z`. The release workflow builds a draft.
4. The maintainer copies the changelog entry into the release notes and adds changes to dependencies and to the [threat model](docs/threat-model.md).
5. The maintainer installs the draft with the [published instructions](docs/ci.md#verify-the-release) and then publishes it.

## Maintenance

Dependencies and rule sources are reviewed about once a month, and issues about once a week when time permits. These are goals and not promises.

If the project is abandoned, the maintainer will say so in the README and archive the repository. Everything needed to build and test it locally is in the repository, and no private service is involved.
