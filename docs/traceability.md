# Requirement coverage

This page compares the original project specification with the state of the code on 2026-12-24. The specification asks for some things that code cannot provide, such as interviews and pilots. They are listed as open.

| Status | Meaning |
|---|---|
| done | Implemented and tested |
| partial | A named part is missing |
| open | Not done |

## Functional requirements

| ID | Status | Where | Tests |
|---|---|---|---|
| FR-01 Read files, directories, standard input | done | `internal/input` | AT-01, AT-02 |
| FR-02 Identity and origin | done | `internal/input` | AT-01 |
| FR-03 Duplicates | done | `internal/input` | AT-03 |
| FR-04 Explicit namespace | done | `internal/input` | AT-04, AT-05 |
| FR-05 Versioned profile | done | `internal/profile`, `internal/schema` | profile tests |
| FR-06 Server version and discovery | done | `internal/discovery` | AT-06, AT-07 |
| FR-07 Storage capabilities | done | `internal/discovery` | AT-08 to AT-10 |
| FR-08 Networking capabilities | done | `internal/discovery` | AT-17 to AT-19 |
| FR-09 Admission facts | done | `internal/discovery` | collector and admission rule tests |
| FR-10 Incomplete permissions | done | `internal/discovery` | AT-08, live test without permissions |
| FR-11 Portable snapshot | done | `internal/evidence` | AT-26 |
| FR-12 Dependencies | done | `internal/graph` | AT-21, AT-23 |
| FR-13 API availability | done | KT-API-001 | AT-06, AT-07 |
| FR-14 Storage references | done | KT-STOR-001, KT-STOR-002, KT-STOR-008 | AT-11 to AT-13 |
| FR-15 Ingress | done | KT-NET-001, KT-NET-004 | AT-17, AT-18 |
| FR-16 Vendor-specific configuration | done | KT-NET-002, KT-ID-001 | AT-20 |
| FR-17 Custom kinds | done | KT-API-002 | AT-05, AT-07 |
| FR-18 Paths and root causes | done | `internal/assess` | AT-22 |
| FR-19 Text and JSON | done | `internal/report` | AT-43, golden files |
| FR-20 Comparison | done | `internal/compare` | AT-27, AT-28 |
| FR-21 CI policy | done | `internal/assess`, `internal/cli` | AT-40 |
| FR-22 Offline | done | package boundaries | AT-29, system call test |
| FR-23 Exclusions | done | `internal/config` | policy tests |
| FR-24 Sensitive input | done | `internal/input`, `internal/evidence` | AT-35 |
| FR-25 Helm and Kustomize output | done | `examples` | `make examples` |
| FR-26 Several targets | done | `internal/assess` | AT-41 |
| FR-27 SARIF and Markdown | done | `internal/report` | AT-43 |
| FR-28 Dry run | done | `internal/validate`, `internal/safety` | AT-31 to AT-34, live tests |
| FR-29 Admission changes | done | KT-ADM-003 | AT-32 |
| FR-30 Age and integrity | done | `internal/facts`, `internal/profile` | AT-25 |
| FR-31 Declarations | done | `internal/profile` | AT-24 |
| FR-32 Public library | done | `pkg/traverse`, `pkg/contract` | library tests and example |
| FR-33 CI example | partial | `examples/ci` | Written for GitHub and GitLab. The jobs download a release, and there is none yet |
| FR-34 External test evidence | done | `assess --evidence`, KT-EVID-003 | Rule and acceptance tests. `sandbox test --evidence-out` writes such a file |
| FR-35 Migration tools | partial | `remediate --format velero` | Writes the storage class mapping that Velero documents, and a restore with Velero v1.19.0 from kind to K3s used it. No upstream project has agreed on a workflow |
| FR-36 More distributions | done | `testdata/profiles/k0s-1.34.json` | k0s, with the same live tests as kind and K3s |

There are more rules than the specification lists. The [rule reference](rules.md) has all 42.

## Acceptance tests

The names of the Go tests in [`test/acceptance`](../test/acceptance) contain these IDs.

| ID | Status | Note |
|---|---|---|
| AT-01 to AT-40 | done | Automated and offline, with a simulated API server for live commands |
| AT-30 to AT-33 | done | Also run against kind and K3s in [`integration`](../integration) |
| AT-41 | done | The ingress fixture passes on K3s and fails on kind. Deployed objects behaved as predicted |
| AT-42 | done | [Comparison](research/comparison.md) |
| AT-43 | done | Own schemas and the OASIS SARIF schema |
| AT-44 | open | There is no signed release. Unsigned archives were built and installed locally |
| AT-45 | open | [Pilot guide](research/pilot-guide.md) |

## Deliverables

| ID | Status | Evidence or gap |
|---|---|---|
| D01 Comparison and decision | done | [Comparison](research/comparison.md), [ADR-001](decisions/001-separate-project.md) |
| D02 User validation notes | open | No interviews so far |
| D03 Open-source codebase | done | This repository |
| D04 Profile schema | done | [Schemas](schemas.md) |
| D05 Report schema | done | [Schemas](schemas.md) |
| D06 Command | done | [Quickstart](quickstart.md) |
| D07 Bounded parser | done | AT-01 to AT-05, AT-36, AT-37, fuzz tests |
| D08 Read-only collector | done | [Permissions](permissions.md), integration tests |
| D09 Coverage and sources | done | [Evidence model](evidence-model.md) |
| D10 Dependency graph | done | AT-22, AT-23 |
| D11 At least ten rules | done | [42 rules](rules.md) |
| D12 Text and JSON reports | done | AT-43 |
| D13 Comparison and CI gate | done | [CI](ci.md) |
| D14 Repeatable demo | done | `make demo`, `make integration-kind`, `make integration-k3s`, `make integration-k0s` |
| D15 Threat model and tests | done | [Threat model](threat-model.md). Nobody except the author has reviewed it |
| D16 Measurements | done | [Benchmarks](benchmarks/README.md) |
| D17 Experimental release | partial | The build was rehearsed. Tag, signature and publication are open |
| D18 Documentation | done | [Overview](../README.md#documentation) |
| D19 Helm, Kustomize and CI examples | done | [Examples](../examples/README.md) |
| D20 Several targets, SARIF, Markdown | done | AT-41, AT-43 |
| D21 Dry run | partial | Works and is tested. The review by a second person is open |
| D22 Pilot feedback | open | No pilots so far |
| D23 Upstream outcome | open | [Not contacted yet](research/upstream.md) |
| D24 Pilot release and governance | partial | [Security](../SECURITY.md) and [governance](../GOVERNANCE.md) exist. Version 0.2 needs pilots |
| D25 Maintenance roadmap | done | [Roadmap](roadmap.md) |

## Beyond the specification

These commands were added later and do not count towards the tables above. [Commands](commands.md) describes them.

| Feature | Command | Code |
|---|---|---|
| Drift between reports, files or Git revisions | `drift`, `diff` | `internal/drift` |
| What-if changes | `simulate` | `internal/simulate`, `internal/patch` |
| Suggested changes | `remediate` | `internal/remediate` |
| Several targets side by side | `matrix` | `internal/matrix` |
| Impact of a missing dependency | `impact`, `graph` | `internal/impact` |
| Evidence bundle | `passport` | `internal/passport` |
| Migration plan | `plan` | `internal/plan` |
| Repeated assessment | `monitor` | `internal/cli` |
| Temporary kind cluster | `sandbox test` | `internal/sandbox` |
| Declarative rule packs | `rules validate`, `--rules` | `internal/packs` |
| Offline HTML report and badge | `--output html`, `badge` | `internal/report` |
| Image availability | `images` | `internal/registry` |

## Before building

The specification asks for these steps before any code. The project owner decided to build first, as [ADR-001](decisions/001-separate-project.md) records.

| Step | Status |
|---|---|
| Inspect kubeport, its profiles and its roadmap | done, for commit `64ca48b` |
| Run the other tools on three fixtures | done, on four |
| Name a workflow that they do not cover | done, see the [comparison](research/comparison.md#what-this-shows). No user has confirmed it |
| Ask the kubeport maintainer | open |
| Interview five engineers | open |
| Decide between upstream, companion and stop | done, provisional |
| Check the name | done, except for a trademark search |

## Objectives

| ID | Status | Evidence or gap |
|---|---|---|
| OBJ-01 Real unmet problem | partial | The comparison exists. Independent feedback is open |
| OBJ-02 Visible requirements | done | Graph tests, AT-11, AT-17, AT-20, AT-22 |
| OBJ-03 Reproducible results | done | AT-26, golden files |
| OBJ-04 User control | done | AT-29 to AT-32 |
| OBJ-05 Open formats | done | [Schemas](schemas.md) and [library](library.md) |
| OBJ-06 No false certainty | done | AT-07 to AT-10, AT-24, AT-25 |
| OBJ-07 Adoption | partial | Demo and CI example exist. Pilot feedback is open |
| OBJ-08 Sustainability | partial | Guides and roadmap exist. The first release is open |

## Measures

| Measure | Status | Evidence or gap |
|---|---|---|
| Every P0 rule has positive, negative and unknown cases | done | A [test](../test/architecture/coverage_test.go) fails if a case is missing. It lists the outcomes that a rule cannot have |
| No changing requests during collection | done | AT-30, live tests |
| No secret values in profiles and reports | done | AT-35 |
| Same findings for the same input | done | AT-26 |
| Every finding has a rule, resource, field and evidence or a named gap | done | Required by the report schema, which is checked before JSON is written |
| 1,000 objects in 5 seconds and 256 MiB | done | [Benchmarks](benchmarks/README.md) |
| Snapshot within 60 seconds on a small cluster | done | [Benchmarks](benchmarks/README.md#snapshot) |
| Three independent pilots | open | None so far |

## Definition of done for 0.1

| Item | Status |
|---|---|
| Real gap confirmed, upstream decision made | partial. The comparison is done. Users and the kubeport maintainer were not asked |
| Unique name, compatible licence | done, except for a trademark search |
| Builds from a public repository | done. The workflows ran on GitHub for commit `8747498`, on Linux amd64 and macOS arm64 |
| Schemas and fixtures validate | done |
| Assessment makes no network requests | done |
| Collection uses an explicit context and changes nothing | done |
| Secrets are never read or stored | done |
| Missing evidence is never a pass or an absence | done |
| At least ten rules with all outcomes tested | done |
| Paths and root causes | done |
| Stable reports and exit codes | done |
| Comparison separates solved from unknown | done |
| Examples run on kind and K3s | done |
| Measurements and limits published | done |
| Release, checksums and instructions | partial, see D17 |
| Threat model reviewed | partial, by the author only |

## Definition of done for the pilot release

| Item | Status |
|---|---|
| Independent pilots documented | open |
| Improvements that users asked for | open |
| Rendering and CI examples | done, except for the GitHub job, which needs a release |
| Dry run passes its safety tests and has its own page | done |
| SARIF and Markdown validated, without sensitive values | done |
| Outcome of the upstream contact recorded | open. The page says that nobody has asked yet |
| Changelog, support table, release integrity, governance | partial. The first signed release is open |

The checklist for a mature project needs independent users, a stable release and time. None of it is claimed here.
