# Evidence model

KubeTraverse separates what was observed from what was assumed. This page defines the terms that appear in profiles and reports.

## Results

| Result | Meaning |
|---|---|
| `pass` | The evidence is sufficient and the check holds |
| `fail` | The evidence is sufficient and the check does not hold |
| `unknown` | The evidence is missing, partial, stale or contradictory. The finding names what is missing |

A resource that a rule does not apply to produces no finding. Resources that you exclude are listed as not assessed and are never counted as passed.

Each failure and each unknown also has a severity:

| Severity | Meaning |
|---|---|
| `blocker` | The manifest cannot work on this target as written |
| `warning` | It may fail or behave differently, or an important question is open |
| `information` | Worth knowing. It affects the exit code only in strict mode, when it is unknown |

Each finding also has a confidence. `high` means that complete observations support it. `medium` and `low` mean that a declaration, a heuristic or missing evidence is involved.

An `unknown` with severity `blocker` is a potential blocker. The usual case is a Pod that violates the enforced Pod Security level: it is rejected unless an exemption covers it, and the API does not show exemptions. Declare `podSecurityExemption` as unavailable, and the result becomes a confirmed blocker.

## Standard and strict mode

| | Standard, the default | `--mode strict` |
|---|---|---|
| Confirmed blockers | fail | fail |
| Confirmed warnings | reported | fail |
| Unknown results, of any severity | reported | fail |
| Required evidence that could not be collected | fail, exit code 3 | fail, exit code 3 |

A pass in standard mode means that no blocker was confirmed. It is not proof of portability, and the report repeats that when something is unknown.

## Coverage

Each section of a profile records how completely it was read.

| Coverage | Meaning | Can prove absence |
|---|---|---|
| `complete` | The whole list was read | yes |
| `not_served` | Complete discovery shows that the API does not exist on this cluster | yes |
| `partial` | Reading stopped early, or only some parts were readable | no |
| `forbidden` | The credential may not read it | no |
| `unavailable` | The request failed | no |
| `not_collected` | Nobody asked for it | no |

This is the central rule: something is reported as missing only when the coverage can prove absence. An empty answer to a forbidden request is not an empty list. An item found in a partial list still counts as present.

## Sources

| Source | Example | Strength |
|---|---|---|
| Observed | The API server returned the StorageClass `local-path` | Fact at the collection time |
| Declared | An operator states that load balancers work | As good as its author. The reason, the source and an optional expiry are recorded |
| Planned | The bundle itself contains the StorageClass | The object will exist after it is applied. Its controller is unknown, so the result is `unknown` |
| Dry run | The API server accepted the object with `dryRun=All` | True for that object, credential and moment |
| External | A test by another tool, or by `sandbox test` or `images`, imported with `--evidence` | True for the recorded content and the place where the test ran |

If an observation and a declaration disagree, the result is `unknown`, both are cited, and `KT-EVID-002` reports the conflict. Expired declarations are ignored and reported.

## Age

A profile describes one moment. With `--max-evidence-age 168h`, every observation from an older profile is treated as unknown. A profile with a collection time in the future is treated the same way. Without the option, the age is shown but not judged.

A snapshot always asks the API server and never uses cached discovery data, so `collectedAt` applies to the whole profile. To refresh the evidence, take a new snapshot.

## What each layer can show

1. **Static evidence.** Names, versions and settings match. This is what `assess` checks.
2. **API acceptance.** The API server accepted the object in a dry run.
3. **Runtime.** Pods start, volumes bind, traffic flows. [`sandbox test`](commands.md#sandbox) shows the first two for a local cluster, not for your target.
4. **Behaviour.** The application is correct and its data is intact. KubeTraverse does not test this.

A pass in one layer says nothing about the next. Reports therefore repeat that they do not certify a workload.

## Root causes and paths

If ten workloads use the same missing StorageClass, the report contains ten findings and one root cause. The summary counts root causes, so one problem is not counted ten times. Each root cause lists the paths that lead to it, for example `StatefulSet/demo/db -> PVC template/data -> StorageClass/gp3`.

A Service selects Pods by label, and other Pods could match the same labels. That edge is marked as a heuristic and is not used for impact paths.

## Identifiers

| Identifier | Derived from | Changes when |
|---|---|---|
| Finding ID `kt-…` | Rule, resource, field and target | One of these changes. A new message or date does not change it. If the same field gets a different problem, the ID stays, and a baseline or `diff` treats the finding as new |
| Root cause ID `rc-…` | Requirement and target | The requirement or the target changes |
| Input digest | Normalised and sanitised objects, in a fixed order | A field that is assessed changes. File names, order and formatting do not matter |
| Findings digest | All findings without file names and line numbers | A result changes |
| Profile digest | The whole profile except the digest itself | Anything in the profile changes |

Because values are removed before the digest is computed, two bundles that differ only in a Secret value have the same input digest.

The profile digest detects accidental changes. It is not a signature: anyone who can edit the file can also seal it again. [ADR-008](decisions/008-profile-trust.md) covers this.
