# Threat model

This page covers the command, its files and its release. It was last reviewed by the author on 2026-12-24. Nobody else has reviewed it yet.

## What needs protection

| Asset | Why |
|---|---|
| Cluster credentials | They can allow far more than KubeTraverse needs |
| Secret values in manifests | Rendered charts often contain them |
| The state of the target cluster | A read or a dry run must not change it |
| Cluster details in a profile | Class names, API groups and platforms help an attacker |
| The correctness of a result | A false pass can cause an outage |

## Trust boundaries

| Input | Trust |
|---|---|
| Manifests | None. They can be malformed, huge or hostile |
| Profiles, declarations, reports, configuration, rule packs, passports, change sets and test results from others | None. They are parsed with the same limits and checked against a schema |
| Image registries | None. Only hosts that you name are asked, and the size and time of an answer are limited |
| Git repositories given to `drift` | None. Files are read from the object store, so nothing is checked out and no hook or filter runs |
| API server responses | None. Size and structure are checked, and error texts are never repeated |
| Kubeconfig | Full. It can name a program to run, so it must come from a trusted source |
| The person who runs the command | Full |

## Threats and controls

| Threat | Control | Test |
|---|---|---|
| A collector request changes the cluster | The transport allows only `GET`, and only listed paths and query parameters. Everything else is rejected before it is sent | [guard tests](../internal/safety/guard_test.go), AT-30 |
| A request reaches Secrets or ConfigMaps | These paths are not on the list | guard tests, live role without that permission |
| A dry run stores an object | `POST` needs exactly `dryRun=All`, an approved kind and an approved namespace. There is no retry and no fallback | guard tests, AT-31 to AT-34, live test that reads the namespace afterwards |
| The wrong cluster is used | `--context` is required, and `validate` needs it twice. The current context is never used | [cluster tests](../internal/cluster/cluster_test.go) |
| A redirect or proxy path sends credentials elsewhere | Redirects are not followed, and the guard compares scheme, host and path prefix for every request | guard tests |
| Assessment contacts a server | The assessment packages do not import HTTP, client or process packages | [architecture test](../test/architecture/architecture_test.go), [system call test](../integration/offline.sh) |
| Secret values reach a report, a profile or a message | Values are dropped while the file is read, so later code never sees them. Kinds and fields are allowlisted. Parser errors use fixed texts and never quote the input | AT-35 with planted values in manifests, annotations and server errors, parser tests with planted values in broken YAML |
| A huge or nested file exhausts memory | Limits on bytes, files, objects, depth, aliases and nodes | AT-36, fuzzing |
| A path or link leaves the input directory | Files are opened beneath the directory root, and links are skipped | AT-37 |
| Names contain terminal codes or Markdown | Control characters are escaped, and Markdown is escaped separately | AT-38, fuzzing |
| A forbidden or failed request looks like a missing resource | Coverage is part of the data model, and only conclusive coverage can prove absence | AT-07 to AT-10 |
| Someone edits a profile by accident | Digest, checked on every load | profile tests |
| A rule pack runs code or takes forever | Rules are data: fixed operators on fields, with limits on their number and size | [pack tests](../internal/packs/packs_test.go), fuzzing |
| A report runs script in a browser | All text is escaped, the page has no script, and its content policy blocks everything except its own style | [HTML test](../test/acceptance/advanced_test.go) with hostile names |
| `images` is led to an internal address or leaks a token | Only named hosts are contacted, redirects to other hosts are refused, and tokens stay with their host | [registry tests](../internal/registry/registry_test.go) |
| `sandbox` touches a real cluster | It only uses the cluster it created, with its own kubeconfig, and needs `--create-cluster` and one `--allow-image` for each image | [sandbox tests](../internal/sandbox/sandbox_test.go) |
| Someone edits a passport | Digests of every part, and optionally a signature that you check with your own key | [passport tests](../internal/passport/passport_test.go) |
| A dependency or release is replaced | Pinned modules and actions, checksums, bill of materials, provenance and a keyless signature | release workflow, not yet used |

## Remaining risks

- **A forged profile is accepted.** Anyone who can write the file can seal it again. Get profiles through a channel you trust, such as a reviewed repository. [ADR-008](decisions/008-profile-trust.md)
- **The dry-run credential can create real objects.** Kubernetes has no permission for dry runs only. Use a separate account on a disposable cluster.
- **Admission webhooks run during a dry run.** They must declare that they have no side effects, but nothing enforces it.
- **Names are not hidden.** Object names, class names, API groups and annotation keys appear in reports. This includes the values of the two annotations that name an Ingress or storage class. Do not put secrets in names.
- **Sanitised manifests are not anonymous.** Review reports before you publish them.
- **A sandbox runs container images.** kind is not a security boundary. Use only images that you trust.
- **An unsigned passport proves consistency, not origin.** Anyone can create a new one with matching digests.
- **A credential plugin runs with your rights.** This is how kubeconfig files work. The command prints a warning.

## Reporting

[SECURITY.md](../SECURITY.md) explains how to report a problem privately.
