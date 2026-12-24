# KubeTraverse — Kubernetes Portability Evidence & Validation Toolkit

> **Product requirements, technical architecture, engineering backlog and release specification**  
> Version: 0.1 (research/design draft) · 24 December 2026  
> Status: Design document, kept as written before the implementation apart from the name. [Requirement coverage](docs/traceability.md) shows what is implemented, what differs and what is still open · Language: Go · Licence: Apache-2.0

> **Naming and competitive warning:** The working title of this project was KubePort. A real open-source project already uses the name `kubeport` ([repository](https://github.com/vikozs/kubeport), [website](https://kubeport.kosir.info/)). Its documentation describes static portability checks, translation, cluster profiles, CI and reports. This project is therefore called **KubeTraverse**. Do not publish anything under the name `kubeport`, and do not represent the capabilities of that project as novel. The first milestone is to validate the remaining gap with the existing maintainers and decide whether to contribute upstream or continue as a complementary project.


## Table of contents

1. [Executive summary](#1-executive-summary)
2. [Problem and evidence](#2-problem-and-evidence)
3. [Competition and go/no-go decision](#3-competition-and-gono-go-decision)
4. [Audience and user journeys](#4-audience-and-user-journeys)
5. [Objectives, scope and success metrics](#5-objectives-scope-and-success-metrics)
6. [Functional requirements](#6-functional-requirements)
7. [CLI contract](#7-cli-contract)
8. [Data model and report contract](#8-data-model-and-report-contract)
9. [System architecture](#9-system-architecture)
10. [Input and capability discovery](#10-input-and-capability-discovery)
11. [Dependency graph and policy engine](#11-dependency-graph-and-policy-engine)
12. [Portability rule catalogue](#12-portability-rule-catalogue)
13. [Validation and evidence](#13-validation-and-evidence)
14. [Security, privacy and reliability](#14-security-privacy-and-reliability)
15. [Technology choices and repository](#15-technology-choices-and-repository)
16. [Testing and benchmarks](#16-testing-and-benchmarks)
17. [CI, integrations and developer experience](#17-ci-integrations-and-developer-experience)
18. [Engineering backlog](#18-engineering-backlog)
19. [Timeline and final deliverables](#19-timeline-and-final-deliverables)
20. [Release, operations and governance](#20-release-operations-and-governance)
21. [Adoption and market validation](#21-adoption-and-market-validation)
22. [NLnet and FLOSS/fund readiness](#22-nlnet-and-flossfund-readiness)
23. [Risks and decisions](#23-risks-and-decisions)
24. [Definition of done](#24-definition-of-done)
25. [References](#25-references)

## 1. Executive summary

Kubernetes standardises workload declarations, but it does not standardise every capability of every cluster. A Helm chart that works in a managed cloud can depend on a particular CSI driver, identity system, ingress implementation, admission configuration, custom resource or external service. A successful YAML schema validation is not evidence that the workload can be migrated, scheduled, reached, or restored elsewhere.

The proposed tool gives platform engineers and application maintainers a portable, reproducible assessment of workload requirements against an actual or described target environment. It should show the exact resource, field, target capability, evidence source, and limitation for every finding. Its primary differentiated feature is an evidence-driven assessment of two environments, not a new generic manifest linter.

**Product promise:** identify known migration blockers early, describe unknowns honestly, and produce portable evidence that can be reviewed and repeated. Never certify that an application will run perfectly based on incomplete information.

**Initial workflow:** collect a minimal, sanitised target capability snapshot using read-only Kubernetes access; analyse rendered workload manifests offline; build a dependency graph; evaluate required capabilities; produce human and machine readable findings; optionally validate explicitly approved test objects against a non-production API server using server-side dry run. Preserve enough evidence to compare results over time without sending manifests to a hosted service.

**Business model:** libre software, no mandatory account or SaaS, no closed rule catalogue, no required cloud service. Initial funding may be sought for independently defined work under an appropriate programme; long-term sustainability is based on genuine adoption, maintenance and transparent governance.

### Project at a glance

| Dimension | Proposed decision |
|---|---|
| Primary implementation | Go CLI and reusable library |
| Primary differentiator | Actual cluster capability evidence, graph-aware assessment, reproducible comparison |
| Distribution | Single executable for common OS/architectures, optional OCI image later |
| Initial supported input | Kubernetes YAML/JSON, multi-document files, stdin |
| Initial target environments | kind (upstream Kubernetes) and K3s; documented managed-cloud examples only |
| Main integration surface | Versioned profile/report schemas, CLI, CI |
| Default permission model | Offline or read-only API calls; no secrets or persistent mutations |
| Validation mode | Explicit opt-in server dry run, with separate credentials and scope |
| Initial release target | v0.1 experimental; v0.2 pilot; v1.0 only after maturity criteria |
| Indicative effort | 16 weeks part-time, roughly 240–320 hours, subject to validation |
| Funding fit hypothesis | NLnet Restack; later FLOSS/fund if genuinely established |

## 2. Problem and evidence

### 2.1 What breaks when clusters change?

- **Storage:** PVCs may reference a missing StorageClass; CSI provisioners, topology, access modes, volume modes, snapshots and backup/restore pathways can differ. Merely matching a class name is insufficient. An absent explicit class is distinct from an empty class name.
- **Networking:** IngressClass names, controllers, Gateway API resources, external load balancing, DNS and network policy implementations differ. API acceptance does not prove traffic flows.
- **Identity:** A ServiceAccount can reference a provider-specific workload identity integration. Kubernetes RBAC alone does not grant permissions to a cloud object store or managed database.
- **Custom resources:** A target may not have a required CRD version, conversion webhook, controller or operator. A CRD being present does not guarantee its controller is healthy.
- **Admission:** A workload admitted by one cluster can be refused or mutated by another due to namespace labels, validating admission policy, webhooks, OpenShift SCC, quotas or limit ranges.
- **Compute:** architecture, runtime class, GPU/device plugin resources, taints, selectors and topology constraints affect scheduling. A snapshot is not a reservation of cluster capacity.
- **External dependencies:** a workload can use external databases, object storage, secret managers or provider-specific endpoints not represented in the Kubernetes object graph.
- **State:** identical manifests do not imply identical volume data, backups or runtime configuration. Migration data movement is deliberately outside the initial product.

### 2.2 Evidence and strength of inference

| Evidence | What it establishes | What it does not establish |
|---|---|---|
| [Velero cluster migration](https://velero.io/docs/main/migration-case/) | Cross-cluster moves have API and volume portability constraints; filesystem backup/data movers can help | Users need a separate product rather than existing migration tools |
| [Kubernetes API concepts](https://kubernetes.io/docs/reference/using-api/api-concepts/) | Dry-run, field validation and API semantics are defined, with constraints | Dry-run proves operational workload health |
| [Kubernetes API overview](https://kubernetes.io/docs/concepts/overview/kubernetes-api/) | Discovery provides available API resources and versions | An advertised resource is supported operationally or visible to every credential |
| [Existing kubeport](https://github.com/vikozs/kubeport) | There is direct competition in portability linting, profiles and translation | The proposed live evidence layer is definitely absent or requested upstream |
| [Konveyor Crane](https://github.com/migtools/crane) | Existing tooling transforms resources during migration | Crane cannot address a particular validation workflow |
| [Gateway API conformance](https://gateway-api.sigs.k8s.io/concepts/conformance/) | Feature support varies by implementation and conformance profile | Every Gateway controller has identical optional features |

Evidence for the problem is stronger than evidence for the proposed solution. The project must establish a specific unmet workflow before significant implementation. Do not fabricate user counts, interviews, performance measurements or adoption commitments.

### 2.3 Representative use cases

1. A Helm maintainer wants to publish compatibility evidence for kind and K3s based on reproducible tests rather than a static claim.
2. A platform engineer wants to see whether an EKS-targeted workload can be moved to an independently hosted cluster without a cloud storage or identity dependency.
3. A team changing its CSI provider wants to find which PVCs, StatefulSets and snapshots depend on the old driver, and what remains unverified.
4. A release engineer wants to compare a newly collected capability snapshot against the last approved snapshot and detect new blockers before deployment.
5. A self-hosting administrator wants to run an entirely offline assessment with a shared sanitised profile, without distributing cluster access credentials.

## 3. Competition and go/no-go decision

### 3.1 Landscape

| Tool | Existing focus | Approach to avoid duplication |
|---|---|---|
| [kubeport](https://github.com/vikozs/kubeport) | Portability linting, profiles, translation and CI | Contact maintainers first; explore capability discovery, evidence graph and test integration upstream |
| [Velero](https://velero.io/) | Backup, restore and cluster migration | Readiness and evidence only; link to backup/restore workflows rather than copying data |
| [Crane](https://github.com/migtools/crane) | Migration and transformation | Compare environmental requirements; do not recreate transformation engine |
| [Pluto](https://github.com/FairwindsOps/pluto) | Deprecated API detection | Reuse/reference existing lifecycle metadata when appropriate |
| [Kubeconform](https://github.com/yannh/kubeconform) | Manifest schema validation | Schema validation is complementary, not novelty |
| [Kyverno](https://kyverno.io/) / [OPA](https://www.openpolicyagent.org/) | General policy evaluation | Focus on target evidence and portability semantics; export findings |
| [Sonobuoy](https://sonobuoy.io/) | Cluster diagnostics and conformance | Consume documented evidence if useful; avoid building another general cluster conformance suite |
| [Kubernetes e2e](https://github.com/kubernetes/kubernetes/tree/master/test/e2e) | Kubernetes behaviour testing | Reuse appropriate infrastructure/test patterns, not duplicate conformance |

The existing kubeport project is a serious blocker for the original standalone linter proposal. Its site describes profiles and offline checking; a live discovery or evidence feature must be checked against the latest upstream code and roadmap, not assumed absent from its landing page.

### 3.2 Differentiation hypothesis

- Automatically generate a minimal, shareable capability snapshot, including acquisition coverage, timestamps, source types and unknowns.
- Resolve workload dependencies across objects and show paths from consumer to prerequisite (e.g. StatefulSet → PVC template → StorageClass → CSI driver).
- Compare multiple target snapshots with an explicit evidence-quality model rather than declaring universal compatibility.
- Optionally link API dry-run outcomes and separately supplied observed smoke-test results to static findings, preserving the boundaries of each test.
- Provide an interoperable, documented schema that other tooling can consume without requiring the CLI.

### 3.3 Gate zero: decide whether to build

Before starting an independent repository:

- [ ] Inspect upstream kubeport releases, code, issues and roadmap, including profile schemas and existing discovery features.
- [ ] Run kubeport, Crane and relevant schema/policy tools on three small reproducible fixtures. Record versions, commands and exact outputs.
- [ ] Identify at least one material workflow not satisfied by existing tools; show how proposed evidence changes an operator's decision.
- [ ] Ask the existing kubeport maintainers whether they want a discovery/evidence extension. Record public link or private consent where appropriate.
- [ ] Interview at least five independent platform/application engineers; at least three should confirm a recurring problem worth testing. These are suggested targets, not facts.
- [ ] Decide upstream feature, standalone interoperable companion, or stop/pivot. Prefer upstream if it serves users better.
- [ ] Check name availability (GitHub, Go modules, Krew, package managers, trademarks where applicable); do not assume any alternative is available.

**No-go criteria:** Existing tools already satisfy the use case at reasonable effort; no independent users identify the gap; the required access is unacceptable to operators; or the scope cannot be made materially different. A no-go is a useful outcome and should save months of work.

## 4. Audience and user journeys

| Persona | Task | Success condition |
|---|---|---|
| Open-source chart maintainer | Test across supported distributions | Reproducible results attached to releases, actionable file-level findings |
| Platform engineer | Compare target cluster capabilities | Explicit blockers, prerequisites, unknowns and evidence freshness |
| DevOps engineer | Add a CI gate | Stable exit codes, deterministic reports, no cloud account required |
| Self-hosting operator | Leave provider-managed infrastructure | Documented provider dependencies and manual migration steps |
| Migration consultant | Prepare a readiness assessment | Exportable, traceable report and reproducible collection metadata |
| Security/privacy engineer | Review data handling | Least privilege, no secret values, no telemetry, auditable collection |

### Journey A: offline chart maintainer

1. Render the chart locally with explicitly chosen release name, namespace and values.
2. Import an offline target profile collected by a platform team or use a clearly marked example profile.
3. Evaluate workloads and see file/field-level findings.
4. Fix or document each blocker; re-render and compare results.
5. Attach JSON/Markdown report to a CI artifact. Do not present it as runtime certification.

### Journey B: platform team

1. Explicitly select a kubeconfig context and namespace scope.
2. Run a read-only discovery command; review the sanitised snapshot and omitted data.
3. Evaluate the same manifests against source and target snapshots.
4. Resolve target-specific dependencies; use manual mappings for resources with different names.
5. If authorised, validate selected objects via dry run in a disposable target environment.
6. Produce a report with unknowns, limitations and suggested verification steps.

### Journey C: privacy-sensitive operator

The platform team collects the snapshot on its own network, reviews it for sensitive topology, and shares only the redacted profile. The application team uses offline assessment without credentials or access to the target. No network communication should occur in offline mode, including rule updates.

## 5. Objectives, scope and success metrics

### 5.1 Objectives

| ID | Objective | Measurable acceptance |
|---|---|---|
| OBJ-01 | Validate a real unmet problem | Document comparison with existing kubeport and three reproducible cases; record independent feedback |
| OBJ-02 | Make target requirements visible | Resolve graph paths for PVC, ingress, ServiceAccount and CRD dependencies in fixtures |
| OBJ-03 | Make assessments reproducible | Same inputs, rule version and evidence produce the same semantic findings and stable IDs |
| OBJ-04 | Preserve user control | Offline default; read-only collection; explicit optional dry run |
| OBJ-05 | Support open interoperability | Public versioned JSON schemas, example reports and migration notes |
| OBJ-06 | Prevent misleading certainty | Unknown, partial coverage and stale evidence represented separately from pass |
| OBJ-07 | Enable adoption | One-command local demo and one CI example; pilot feedback documented |
| OBJ-08 | Sustain the project | Reproducible releases, contribution guide, security policy and transparent roadmap |

### 5.2 Scope

**P0 / MVP:** standalone or upstream-integrated capability schema; offline manifest reader; explicit context snapshot; discovery coverage; basic dependency graph; 10–12 narrowly scoped rules; text/JSON report; comparison; deterministic fixtures; Linux and macOS CLI; documented kind/K3s demo.

**P1 / pilot:** Helm-rendered and Kustomize-rendered workflows, additional dependency edges, SARIF/Markdown exports, optional server dry-run validation, profile freshness checks, signed release checksums, CI examples, expanded rule set and pilot fixes.

**P2 / future:** additional distributions backed by real test environments; Gateway conformance evidence; Velero/Crane integration; multiple target matrices; evidence schema interchange with upstream projects; Krew packaging; Windows releases and richer library API if needed.

**Non-goals:** automatic migration; backup or restore execution; proprietary cloud SDK inventory; cloud credential discovery; secret scanning; full vulnerability scanning; generic compliance scoring; arbitrary user code execution; automatic resource rewriting; admission controller; long-running SaaS; application-level guarantees; production load testing; AI-based diagnosis. Never mutate the cluster in initial releases, except explicitly requested non-persistent API dry-run requests. No persistent cluster objects are installed by the CLI.

### 5.3 Candidate success metrics (targets, not achieved results)

- All P0 rules have positive, negative and unknown fixtures.
- Zero unexpected mutating HTTP verbs in read-only collection integration tests.
- Zero secret values in persisted snapshots/reports in synthetic leakage tests.
- Identical canonical findings for repeated offline runs on same evidence.
- 100% of findings have rule ID, resource identity, field path, evidence reference and reason or explicit missing evidence.
- Three independent pilot projects attempt the documented workflow; record outcomes including failures and rejection reasons.
- Target local performance: analyse 1,000 modest rendered objects in under 5 seconds with a documented test machine and memory target of 256 MiB. Measure instead of promising universal speed.
- Initial target snapshot collection completes within 60 seconds on small test clusters with bounded requests and explicit partial results. Network and cluster scale may change performance.

## 6. Functional requirements

P0 = required for first useful release; P1 = pilot/next release; P2 = optional after validation. Each requirement must have a linked test, not just code.

| ID | Priority | Requirement | Acceptance criterion |
|---|---|---|---|
| FR-01 | P0 | Read YAML/JSON from file, directory or stdin | Multi-document and List objects parsed; malformed documents reported with locations |
| FR-02 | P0 | Preserve resource identity and provenance | GVK, namespace, name, source path/document index recorded |
| FR-03 | P0 | Reject or flag ambiguous duplicates | Duplicate identities reported, never silently overwritten |
| FR-04 | P0 | Support explicit namespace default | Empty namespace resolved only for known namespaced kinds; unknown scope explicit |
| FR-05 | P0 | Read versioned target profile | Invalid schema fails before assessment; unknown extensions handled by version policy |
| FR-06 | P0 | Collect live server version and discovery | Snapshot records supported GVKs, verbs where relevant and failed discovery groups |
| FR-07 | P0 | Collect storage capabilities | Class names, provisioner and selected safe metadata; no inferred access mode guarantees |
| FR-08 | P0 | Collect networking capabilities | IngressClass names/controllers and selected API facts; no assumed load balancer implementation |
| FR-09 | P0 | Collect safe admission-related facts | Relevant namespace policy labels when allowed; other policy status unknown if not verified |
| FR-10 | P0 | Record incomplete permissions | Forbidden and unavailable endpoints distinguished from empty results |
| FR-11 | P0 | Save portable evidence snapshot | Canonical JSON, schema version, timestamp, redaction and evidence identifiers |
| FR-12 | P0 | Compute workload dependencies | Edges from workload templates to referenced PVCs, ServiceAccounts, ConfigMaps, Secrets by name only |
| FR-13 | P0 | Check API availability | Exact group/version/kind assessed; partial discovery yields unknown |
| FR-14 | P0 | Check storage references | Explicit, empty and omitted class differentiated; default class ambiguity handled |
| FR-15 | P0 | Check ingress requirements | IngressClass existence assessed; actual reachability not asserted |
| FR-16 | P0 | Identify vendor-specific configuration | Exact matched keys and documented assumptions; evidence-backed result |
| FR-17 | P0 | Check required custom API kinds | Missing required CRD/GVK identified if discovery is complete; controller health unknown |
| FR-18 | P0 | Produce dependency-aware findings | Explain consumer and prerequisite path without duplicate root-cause inflation |
| FR-19 | P0 | Export text and JSON | Stable sorting, versioned schema, machine-readable status |
| FR-20 | P0 | Compare two snapshots or reports | Added, removed and changed evidence/findings distinguished |
| FR-21 | P0 | Configure CI failure policy | Blockers and unknown handling configurable; operational errors distinct |
| FR-22 | P0 | Operate offline | No HTTP, DNS, shell renderer or update requests unless explicitly opted in |
| FR-23 | P0 | Support explicit resource exclusions | Exclusions are listed with reasons; not counted as pass |
| FR-24 | P0 | Protect sensitive input | Secret object data omitted from reports and logs; no sensitive values by default |
| FR-25 | P1 | Accept external Helm/Kustomize output | Document pinned renderer versions and explicit namespace/values |
| FR-26 | P1 | Support multiple target profiles | Per-target results and matrix; no misleading aggregate score |
| FR-27 | P1 | Export SARIF and Markdown | Stable rule IDs, file paths and valid schema; sanitized output |
| FR-28 | P1 | Optional server dry run | Explicit flag and context, approved kinds/namespaces, no fallback to real writes |
| FR-29 | P1 | Report admission mutation deltas | Redacted field paths; dry-run request outcome distinguished from runtime |
| FR-30 | P1 | Snapshot staleness and integrity check | Timestamp and digest validation; stale evidence marked according to policy |
| FR-31 | P1 | Support operator-provided capability overrides | Source, confidence, expiry and reason recorded; observed data not silently replaced |
| FR-32 | P1 | Provide public library boundary | Versioned schema/API contracts, integration examples and license |
| FR-33 | P1 | Provide CI example | Pinned artifact verification, offline analysis, report retention |
| FR-34 | P2 | Consume external test evidence | Import explicitly versioned results with scope, digest and source attribution |
| FR-35 | P2 | Integrate migration tooling | Evidence export compatible with agreed upstream workflows; no automatic migration |
| FR-36 | P2 | Expand distribution coverage | Each new supported profile backed by source and maintained fixtures |

## 7. CLI contract

The command is `kubetraverse`. Do not publish an executable named `kubeport`, because it would conflict with the existing project. The examples in this chapter describe the design. The [quickstart](docs/quickstart.md) describes the actual behaviour.

### Commands

```text
kubetraverse version
kubetraverse snapshot --context target-kind --namespace demo --out target.json
kubetraverse profile validate target.json
kubetraverse assess --input ./rendered --target target.json --output text
kubetraverse assess --input - --target target.json --output json --out report.json
kubetraverse compare --before source.json --after target.json --output json
kubetraverse diff --before previous-report.json --after report.json
kubetraverse rules list
kubetraverse rules explain KT-STOR-001
kubetraverse validate --context disposable-kind --namespace demo --input ./rendered \
  --server-dry-run --confirm-context disposable-kind --out validation.json
```

### Common flags

| Flag | Contract |
|---|---|
| `--input PATH` | Single path or `-` for stdin; directory traversal sorted; symlinks ignored by default |
| `--target PATH` | Versioned target capability evidence, not kubeconfig |
| `--context NAME` | Required for live commands; never silently use current-context |
| `--kubeconfig PATH` | Explicit trusted config optional; kubeconfig may execute credential plugins |
| `--namespace NAME` | Explicit namespace scope, repeatable if supported |
| `--output text/json/sarif/markdown` | JSON output stable; later formats versioned |
| `--out PATH` | Output file written atomically; restrict default file permissions |
| `--fail-on blocker/warning/never` | Threshold for confirmed findings only |
| `--unknown-policy report/fail` | Report by default; strict CI may fail on unknown |
| `--max-evidence-age DURATION` | Optional freshness requirement |
| `--timeout DURATION` | Per operation or overall deadline; document both if distinct |
| `--config PATH` | Local config with strict schema, no implicit remote files |
| `--offline` | Enforced on assessment by default; no network fallback |
| `--verbose` | Additional redacted diagnostics on stderr |

### Exit codes

| Code | Meaning |
|---:|---|
| 0 | Completed; configured policy passed (unknowns may exist unless strict policy) |
| 1 | Completed; confirmed finding threshold or explicit unknown policy failed |
| 2 | Invalid CLI, input or incompatible schema |
| 3 | Operational failure, e.g. authentication, required evidence collection failure or timeout |
| 4 | Internal invariant failure |

Partial collection produces a report with `coverage: partial`. If a mandatory collection section fails, exit 3 after writing a safe partial report when possible. No result should conflate an API failure with an absent resource. Stdout contains only selected machine output when JSON/SARIF is selected. Human diagnostics go to stderr.

### Example workflow

```bash
# External rendering is deliberate and outside the scanner's trust boundary.
helm template demo ./chart --namespace demo --values values-demo.yaml > rendered.yaml
kubetraverse snapshot --context kind-target --namespace demo --out target.json
kubetraverse assess --input rendered.yaml --target target.json \
  --output json --out report.json --fail-on blocker --unknown-policy report
```

The project must not execute arbitrary Helm post-renderers, Kustomize exec plugins or remote bases by default. If native rendering is later introduced, it requires separate explicit trust decisions and sandboxing.

## 8. Data model and report contract

### 8.1 Conceptual types

- **ResourceKey:** group, version, kind, effective namespace (or cluster scope), name. API versions can refer to the same logical resource; retain both raw GVK and canonical group/kind/name identity where mapping is known.
- **ResourceOrigin:** local relative filename, document index, optional field location, rendered-input digest; no absolute home path in exported reports.
- **Capability:** typed value, status (`observed`, `declared`, `inferred`, `unknown`), evidence ID, collection time, scope and limitations.
- **EvidenceRecord:** source type, safe locator, digest where meaningful, timestamp, tool version, collection status and redaction state. A digest detects changes; it does not establish truth or authenticity without a trusted signature.
- **DependencyEdge:** source resource key, target key or capability requirement, relationship type, field path, confidence and evidence.
- **Finding:** stable ID, rule version, outcome, severity, target, resource, field, evidence IDs, graph path, explanation, remediation and limitations.
- **Assessment:** tool/schema versions, input digest, profile digest, coverage, findings, summary and policy outcome.

### 8.2 Sample profile (illustrative)

```json
{
  "schemaVersion": "0.1.0",
  "profileId": "kind-demo",
  "collectedAt": "2026-12-24T00:00:00Z",
  "collectorVersion": "0.1.0-dev",
  "coverage": {
    "apiDiscovery": "complete",
    "storageClasses": "complete",
    "ingressClasses": "forbidden",
    "namespacePolicies": "partial"
  },
  "capabilities": {
    "serverVersion": {"value": "v1.x.y", "status": "observed", "evidenceId": "ev-server"},
    "storageClasses": {
      "status": "observed", "evidenceId": "ev-storage",
      "value": [{"name": "standard", "provisioner": "example.io/driver", "default": true}]
    },
    "loadBalancer": {"status": "unknown", "reason": "implementation not independently verified"}
  },
  "evidence": [
    {"id": "ev-server", "source": "kubernetes-api", "locator": "/version"},
    {"id": "ev-storage", "source": "kubernetes-api", "locator": "storage.k8s.io/v1/storageclasses"}
  ],
  "redaction": {"secretValues": "excluded", "clusterEndpoint": "excluded"}
}
```

Profile sections must explicitly describe list completeness. An empty list obtained through a successful complete query differs from a forbidden query. If list pagination is interrupted, coverage is partial. Profile identifiers should be operator-selected opaque aliases, not raw endpoint URLs or customer names. Do not collect raw Node objects or all annotations into shareable evidence.

### 8.3 Sample finding (illustrative)

```json
{
  "id": "example-stable-id",
  "ruleId": "KT-STOR-001",
  "ruleVersion": "1",
  "outcome": "fail",
  "severity": "blocker",
  "resource": {"group": "apps", "version": "v1", "kind": "StatefulSet", "namespace": "demo", "name": "db"},
  "field": "/spec/volumeClaimTemplates/0/spec/storageClassName",
  "targetProfile": "kind-demo",
  "evidenceIds": ["ev-storage"],
  "dependencyPath": ["StatefulSet/demo/db", "PVC template/data", "StorageClass/gp3"],
  "message": "The declared storage class was not present in the complete target class inventory.",
  "remediation": "Choose and validate a target class with equivalent required capabilities; separately plan data transfer.",
  "limitations": ["No volume provisioning or data restore was attempted."]
}
```

### 8.4 Status semantics

| Outcome | Meaning |
|---|---|
| pass | Specific rule satisfied by evidence within its stated scope |
| fail | Concrete mismatch supported by sufficient evidence |
| unknown | Insufficient, stale, contradictory or inaccessible evidence |
| not_applicable | Rule genuinely does not apply to resource |
| skipped | Explicit scope exclusion, unsupported parser or opt-out; reason required |

Severity is independent of outcome: blocker, warning, information. An unknown can be important but cannot be presented as a confirmed blocker. A report with no blockers and unknown checks is not equivalent to a successful migration. Avoid a numerical portability score that obscures evidence gaps.

### 8.5 Versioning and deterministic output

Version schema separately from binary. Breaking schema changes require major version or documented pre-1.0 transition; migration tooling and fixtures accompany changes. Stable finding identity derives from rule ID, canonical resource identity, field path and target identifier, not message text or timestamp. Use sorted collections and a specified canonical JSON encoding for digest computation; define omitted volatile fields. Record timestamps separately from semantic comparison. Snapshot integrity verification does not replace a trust policy.

## 9. System architecture

### 9.1 Component diagram

```mermaid
flowchart TD
    M[Rendered manifests or stdin] --> I[Input reader and normalizer]
    I --> G[Resource index and dependency graph]
    K[Explicit kubeconfig context] --> C[Read-only capability collector]
    C --> S[Redacted versioned snapshot]
    P[Offline profile file] --> S
    R[Versioned built-in portability rules] --> E[Assessment engine]
    S --> E
    G --> E
    E --> F[Findings and coverage]
    V[Optional approved dry-run validation] --> F
    F --> O[Text, JSON, SARIF and Markdown]
    F --> D[Comparison and CI policy]
```

The collector is the only P0 component allowed to contact the Kubernetes API. The assessment engine receives snapshots as data and does not construct clients. The optional validation component has a separate boundary and credential model. Reports are generated entirely locally.

### 9.2 Component responsibilities

| Component | Inputs | Outputs | Key constraints |
|---|---|---|---|
| CLI / orchestration | Flags, config, files | Exit code, report | Explicit mode; no implicit cluster |
| Input reader | YAML, JSON, stdin | Indexed objects, parse diagnostics | Bounded parser; reject malformed and duplicate keys |
| Normalizer | Raw unstructured objects, scope resolver | Canonical keys and origins | Do not silently convert incompatible API versions |
| Discovery collector | Trusted kubeconfig, namespace scope | Minimal capability facts | GET/LIST and discovery only; cancellation and RBAC aware |
| Profile codec | Snapshot / profile files | Validated capability model | Schema validation, privacy and freshness |
| Graph builder | Normalized resources | Typed dependency edges | Bounded traversal, unresolved references preserved |
| Rule engine | Graph, profile, rules | Deterministic scoped outcomes | Pure functions, no network or shell |
| Validator | Explicitly approved objects and context | Dry-run evidence | Never persist, no fallback, sanitize results |
| Comparator | Two profiles or assessments | Semantic changes | Distinguish config, evidence and rule drift |
| Reporters | Findings, coverage | Stable text/JSON/SARIF/Markdown | Redact before render, no terminal escape injection |
| CI policy | Findings and explicit thresholds | Pass/fail and explanation | Unknown policy separate from confirmed findings |

### 9.3 Assessment sequence

```mermaid
sequenceDiagram
    actor U as User or CI
    participant A as CLI
    participant P as Profile codec
    participant M as Manifest reader
    participant G as Dependency graph
    participant R as Rule engine
    participant O as Reporter
    U->>A: assess --input --target
    A->>P: validate profile and freshness
    A->>M: read and normalize manifests
    M->>G: index resources and resolve references
    G->>R: workload graph
    P->>R: target facts plus coverage
    R->>R: evaluate rules and record unknowns
    R->>O: findings, evidence and coverage
    O-->>U: report and policy exit code
```

### 9.4 Architectural decisions

- **CLI before service:** no daemon, database, controller or frontend is required for MVP. A library/CLI boundary allows reuse without maintaining hosting infrastructure.
- **Unstructured Kubernetes objects:** use `unstructured.Unstructured` where practical; use typed APIs only when stable and necessary. Never lose fields in unknown custom resources by decoding to incomplete typed structs.
- **Read-only collector interface:** keep a small acquisition interface and separate client initialization. Test with fake transport and real cluster; client-go fake alone does not emulate server behavior.
- **Compiled rules first:** deterministic Go rules with small documented declarative configuration. Rego or CEL integration only if user validation justifies it; untrusted policy should not execute arbitrary code.
- **No profile inference from cloud names alone:** example profiles describe examples, not all installations. Real cluster facts and their provenance supersede assumptions; contradictions remain visible.
- **No universal scoring:** report a compatibility matrix and per-category findings, with denominators and unknown counts.
- **No storage engine until necessary:** versioned JSON files and streaming/atomic writes; SQLite only for a later local history feature backed by actual demand.

## 10. Input and capability discovery

### 10.1 Manifest intake

Support ordinary `.yaml`, `.yml` and `.json` files; ignore hidden directories and unrelated files by documented default. Sort traversal by relative path. Refuse symlinks by default, prevent root escape, and set bounds for total bytes, file count, document count, nesting, aliases and maximum object count. These limits should be adjustable only deliberately.

Proposed defaults: 10 MiB per file, 100 MiB aggregate, 10,000 objects, 64 nesting levels; measure parser behavior and adjust before freezing. Test alias expansion, deeply nested input and duplicate mapping keys rather than trusting decoder defaults. Fail closed for malformed documents; a later optional partial assessment must clearly identify omitted input and not return a passing CI gate by default.

Flatten Kubernetes `List` objects while preserving origin. Empty YAML documents are ignored with a documented count. Raw `Secret` values, `stringData`, token-like metadata and other sensitive data must never be persisted in intermediate exports. For assessment, extract only fields needed for rules. Do not dump arbitrary `spec`, `status`, annotations, environment or error bodies into logs.

A Kubernetes namespace is not a filesystem path. Validate resource names and scope where known; unknown custom resource scope remains unknown until discovered. A namespace default can be supplied explicitly; never assume a target's namespace exists. Do not silently rewrite manifests.

### 10.2 Helm and Kustomize

P0 accepts rendered output. The documentation should pin renderer version and capture the digest of rendered bytes. Helm rendering can differ with release name, namespace, Kubernetes version, API capabilities, chart dependencies and values. Hooks and templating functions may also affect semantics. Document these limitations; do not claim that `helm template` reproduces every install-time behavior.

For P1, investigate an optional renderer workflow that is local-only and requires opt-in. For a trusted local chart, record renderer version, command arguments (redact secrets), chosen API version assumptions and relevant digests. Do not download chart dependencies, execute post-renderers or enable plugins implicitly. External renderer commands are distinct from trusted assessment.

Kustomize builds may fetch remote bases or invoke plugins when configured. Prefer users supplying pre-rendered output; native integration needs an explicit safe-mode contract and tests. Do not accept arbitrary remote file URLs by default.

### 10.3 Collection plan

| Capability | API / source | Store | Exclude / caveat |
|---|---|---|---|
| Kubernetes server version | `/version` | Major/minor, safe version string | Raw endpoint, bearer token, CA |
| Served API resources | `/api`, `/apis`, discovery | GVK/GVR, scope, supported verbs as relevant | Discovery errors retained as coverage facts |
| StorageClass | `storage.k8s.io/v1` list | Name, provisioner, default annotation, binding/reclaim mode, expansion flag where needed | Parameters and arbitrary annotations; no assumed RWX support |
| CSI drivers | `storage.k8s.io/v1` list | Driver name, selected capability hints | Driver presence does not prove health or accessible capacity |
| IngressClass | `networking.k8s.io/v1` list | Name, controller, default flag | No raw controller config or DNS/IP |
| Gateway API | Discovery + optional class list | Served versions and safe selected facts | Controller feature support may need conformance evidence |
| Namespace | Explicit `get` for named namespace | Selected Pod Security labels, presence | No full namespace inventory by default |
| CRDs | Discovery; optional CRD list | Names/versions, scope if allowed | No full schemas or webhook endpoints by default |
| RuntimeClass | Optional list | Names and explicitly safe facts | Runtime availability not guaranteed |
| Load balancer | Operator-declared or scoped evidence | Capability with source and limits | Never infer simply from cloud vendor |
| Node architecture (P1) | Optional scoped aggregation | Set of OS/arch values | No node names, IPs, provider IDs, labels beyond allowlist |
| Resource quotas (P1) | Scoped list | Selected limits and observation time | No capacity guarantee; omit sensitive object metadata |
| External identity / services | Operator declaration | Required capability and safe aliases | No cloud credential or provider API discovery |

### 10.4 Read-only access and permissions

Create a documented example RBAC role with only required `get`/`list` permissions on selected resource types and explicit discovery non-resource URLs as needed. Namespaced facts use namespace-scoped Roles where possible; cluster-scoped facts require separately approved ClusterRoles. Do not require cluster-admin. Do not grant wildcard resources or verbs. Do not grant list/get on Secrets. Never install RBAC automatically.

Read-only collection must never POST, PATCH, PUT or DELETE resources. A credential plugin may execute external commands as part of kubeconfig authentication; warn users to use trusted configurations. Do not accept kubeconfig from untrusted repositories or pull requests. Respect TLS verification; insecure skip TLS verify requires an explicit documented policy decision, not an automatic workaround.

### 10.5 Collection algorithm

1. Validate context, scope, timeout and output path. Refuse ambiguous/missing context.
2. Initialize Kubernetes transport using trusted client-go config, bounded QPS/burst, context deadline and redacted logging.
3. Read version/discovery; record partial discovery results and group failures.
4. Run bounded concurrent collectors for allowed capability categories (e.g. max 4). Use pagination where applicable; cap pages and object counts.
5. Classify `403`, `404`, timeout, partial pagination and malformed API responses distinctly. Optional absent API is not the same as a forbidden API.
6. Transform into allowlisted capability structures immediately; discard raw API responses.
7. Record observation time, coverage, scope and safe evidence locators. Make uncertainty visible.
8. Validate schema, redact and atomically save profile with restrictive file permissions. Print a coverage summary; do not log raw data.

Suggested collection behavior: no retries on forbidden or malformed requests; bounded jittered retry for transient rate-limit or temporary server failures, respecting `Retry-After` and overall timeout. Cancellation propagates through goroutines; no goroutine leak. Avoid cached discovery ambiguity by recording cache policy and timestamp, and re-collect explicitly when freshness matters.

### 10.6 Profile merge and trust

Support operator-provided declarations as separate evidence (e.g. load balancer available, CSI class supports RWX). Every override must state reason, source and optional expiry. When observed and declared facts conflict, keep both and produce unknown/conflict rather than silently prefer either. Signed profiles may be added later using existing signature formats; cryptographic verification verifies a signature against a trust policy, not the correctness of the facts.

## 11. Dependency graph and policy engine

### 11.1 Graph structure

Represent workload and prerequisites as nodes. Distinguish in-bundle objects, external resource references, environmental capability requirements and unresolved nodes. Use namespace-aware keys and known scoping. Typed edges record source field and reference semantics. Nodes can have cycles (e.g. owner relationships); traversal uses visited sets, depth bounds and stable ordering.

| Edge type | Example |
|---|---|
| workload → service account | `spec.template.spec.serviceAccountName` |
| workload → PVC | `volumes[].persistentVolumeClaim.claimName` |
| StatefulSet → PVC template | `spec.volumeClaimTemplates[]` |
| PVC/template → StorageClass | `spec.storageClassName` |
| StorageClass → CSI driver | Target capability `provisioner` mapping when supported |
| workload → ConfigMap/Secret reference | envFrom, valueFrom, volumes, projected references; names only, no values |
| Ingress → IngressClass | `spec.ingressClassName` and documented legacy annotation if relevant |
| Ingress → Service | Backend service reference; same namespace per API semantics |
| Service → workload | Label-selector relationship; heuristic, not proof of endpoint availability |
| Custom object → API capability | Exact GVK and discovery facts |
| Pod template → RuntimeClass | `runtimeClassName` |
| Pod template → external capability | architecture, provider identity, device resources as selected rules |

Recognize Pod, Deployment, StatefulSet, DaemonSet, ReplicaSet, Job and CronJob template shapes. Unsupported controllers are explicitly skipped or partially inspected. Do not recursively guess semantics of arbitrary custom resources. Operator extensions require documented adapters or operator declarations.

### 11.2 Resolution rules

- Prefer objects in the supplied bundle when reference identity is exact. They may not yet exist on the target; record planned versus observed presence.
- References not in the bundle may be pre-existing; without safe evidence they are unknown, not automatically missing.
- Secret references are names only. Do not query target Secrets to resolve them. Report presence unknown unless user declares it in reviewed evidence; never query values.
- Optional references should not be treated as hard dependencies. Respect Kubernetes field semantics for optional flags, default ServiceAccount and storage defaults.
- Cross-namespace references require the actual API's rules. Do not infer permission from a name match.
- Explain root cause once and link dependent workloads. Multiple workloads depending on one missing class should retain impact paths without inflating root-cause count.

### 11.3 Evaluation model

A rule has an immutable ID, semantic version, category, applicability predicate, required capability types, severity policy, evaluation function, reference documentation and test fixtures. Evaluation returns a result for an applicable object/requirement; no external effects. A rule that cannot access complete required evidence returns unknown with an actionable acquisition hint. An exception/panic from a rule becomes an internal failure, not a pass.

```mermaid
flowchart LR
    A[Resource and graph path] --> B{Rule applies?}
    B -- No --> N[Not applicable]
    B -- Yes --> C{Evidence sufficient?}
    C -- No --> U[Unknown with reason]
    C -- Yes --> D{Requirement satisfied?}
    D -- Yes --> P[Scoped pass]
    D -- No --> F[Fail with evidence and remediation]
```

### 11.4 Suppressions and policy

Allow explicit local suppressions by stable rule ID and resource identity with mandatory reason, author (optional safe alias), optional expiry and scope. Suppressed findings remain in the report with status and reasons, and are counted separately. Do not allow broad suppression by default. Expired suppressions are flagged. A baseline feature may compare findings against an approved report so CI can fail on newly introduced blockers rather than hiding old ones; input and rule version differences must be visible.

## 12. Portability rule catalogue

IDs below are proposed, not borrowed from upstream kubeport. Begin with the smallest rule set needed to validate the differentiated workflow. A rule whose basic static check exists upstream should be reused or integrated if feasible, rather than reimplementing it solely to increase feature count.

| ID | Priority | Check | Evidence needed | Failure/unknown distinction |
|---|---|---|---|---|
| KT-API-001 | P0 | Exact workload API served on target | Complete applicable discovery group | Fail if absent in complete discovery; unknown if group failed |
| KT-API-002 | P0 | Required custom kind available | Discovery + supplied CRDs | If supplied CRD will introduce kind, prerequisite planned; never claim operator health |
| KT-API-003 | P1 | API lifecycle / deprecated version | Pinned Kubernetes lifecycle facts | Warn for deprecation; fail only if absent; version mapping caveat |
| KT-STOR-001 | P0 | Named StorageClass exists | Complete target class inventory | Fail if absent and not in bundle; unknown when forbidden/partial |
| KT-STOR-002 | P0 | Omitted default StorageClass | Target classes/default metadata | Unknown or warning if default absent/ambiguous; no assumption for explicit empty name |
| KT-STOR-003 | P0 | Source/target provisioner difference | Source and target profiles; mapping | Warn about data movement and semantic gap; no implicit incompatibility |
| KT-STOR-004 | P1 | Requested access modes/volume mode | Explicit driver/class support evidence | Fail only on verified unsupported mode; absent facts unknown |
| KT-STOR-005 | P1 | StatefulSet claim template references | Graph + storage facts | Trace from template; reuse root class findings |
| KT-STOR-006 | P1 | Volume snapshot capability | Snapshot API/driver declarations | API availability not proof of cross-provider restore |
| KT-STOR-007 | P1 | Node-local/hostPath dependency | Pod volume fields | Warn on portability risk; cannot infer data transfer |
| KT-NET-001 | P0 | Named IngressClass exists | IngressClass inventory + bundle | Fail if confirmed absent; unknown if inventory incomplete |
| KT-NET-002 | P0 | Cloud-specific service/ingress annotation | Allowlisted documented key patterns + target capabilities | Warn for dependency; fail only if verified missing required capability |
| KT-NET-003 | P0 | LoadBalancer capability | Explicit observed/declarative evidence | Unknown if implementation unverified; never assume from provider name |
| KT-NET-004 | P1 | Default IngressClass behavior | Target classes/default flags and policy | Warn on ambiguity; controller behavior may differ |
| KT-NET-005 | P1 | Gateway API kind/class | Discovery, class/controller facts, optional conformance evidence | API availability differs from supported features |
| KT-NET-006 | P1 | Service/backend reference | Bundle graph or scoped safe evidence | Missing in bundle alone is not proven missing on target |
| KT-ID-001 | P0 | Cloud workload identity annotation | Exact known annotation and target declaration | Warn/unknown unless missing capability verified; no external IAM probing |
| KT-ID-002 | P1 | Required ServiceAccount reference | Bundle or explicitly scoped name evidence | Missing is not implied by missing manifest |
| KT-ADM-001 | P0 | Namespace Pod Security label vs workload facts | Explicit labels and documented standards | Static mismatch advisory; actual admission may differ or have exemptions |
| KT-ADM-002 | P1 | API dry-run denial | Explicit dry-run evidence for approved object | Confirm denial within observed request context; not all runtime behavior |
| KT-ADM-003 | P1 | Admission mutation difference | Redacted returned field paths | Report change, not automatically an error |
| KT-COMP-001 | P1 | RuntimeClass reference | Complete target list | Fail if confirmed absent; unknown otherwise |
| KT-COMP-002 | P1 | Explicit OS/architecture selectors | Aggregated optional target evidence | Warn/fail only within evidence scope; no scheduling guarantee |
| KT-COMP-003 | P2 | GPU/device-specific dependencies | Explicit capability declaration or safe observed facts | Unknown without matching hardware/plugin evidence |
| KT-COMP-004 | P2 | Topology and affinity prerequisites | Approved aggregated topology evidence | Advisory; cannot predict resource availability |
| KT-GRAPH-001 | P0 | Unresolved important dependency | Bundle index + relevant evidence | Unknown unless absence proven |
| KT-EVID-001 | P0 | Evidence coverage and freshness | Metadata timestamps and statuses | Unknown/stale reported explicitly; CI may reject |
| KT-EVID-002 | P1 | Conflicting observed/declared capability | Multiple evidence records | Conflict with provenance, no silent overwrite |

### 12.1 Detailed acceptance examples

**StorageClass check:** A StatefulSet claims `gp3`, target inventory is complete and contains only `local-path`, no `gp3` in bundle. Emit a blocker for target class missing and attach the workload path. If list access is forbidden, emit unknown. If a mapping `gp3 -> local-path` is declared, show proposed mapping and verify the target class exists, but do not mark data/behavior portable; provisioning and restore remain untested.

**Default class check:** omitted `storageClassName` may receive a default, while `storageClassName: ""` explicitly requests no class. Preserve the distinction. If multiple defaults are present, describe documented selection semantics where applicable and warn about ambiguity. Do not claim provisioning success based solely on a default class.

**Cloud identity check:** detect a documented provider-specific annotation on a ServiceAccount (e.g. `eks.amazonaws.com/role-arn`) but never output its value by default. If target identity mechanism is unknown, output required capability and verification instructions. Do not try to discover the role, assume credentials or connect to cloud APIs.

**Ingress check:** explicit `ingressClassName` must resolve to target or planned class. The controller can be absent or unhealthy even when the class exists; mark controller functionality unknown unless separately supported. Do not probe public network endpoints.

**API check:** discovery of a group can be partial due to aggregated API availability; missing a kind in a partial group is not a confirmed unsupported API. Exact version support must be checked rather than only kind name.

### 12.2 Rule contribution standard

Each new rule must include: problem reference, scope, exact fields, target evidence requirements, limitations, user-safe explanation, remediation guidance, positive/negative/unknown cases, regression case, stable identifier and reviewer. Require an evidence source for provider-specific assumptions. Include examples from at least two environments where relevant; no universal claims based on a single distribution.

## 13. Validation and evidence

### 13.1 Four layers of confidence

| Layer | Mechanism | Can establish | Cannot establish |
|---|---|---|---|
| L0 declared | User/example profile | Intended capability assumptions | Actual cluster behavior |
| L1 observed | Read-only API discovery | Visible resources and selected facts at time of observation | Controller health, runtime reachability, complete external dependencies |
| L2 API evaluated | Explicit server-side dry run | API schema/admission behavior for a specific request and credential | Scheduling, image pull, traffic, volume provisioning, restore, end-to-end behavior |
| L3 observed runtime | External/disposable environment smoke test, explicitly imported later | Selected behavior tested under documented conditions | All workloads, all traffic, future operations |

The initial release should support L0/L1. L2 is optional P1; L3 is a future external evidence import rather than an automatic production test runner. Never imply evidence layers are interchangeable.

### 13.2 Optional server-side dry run

Kubernetes API documentation describes dry-run requests as non-persistent. The server still evaluates authentication, authorization, defaulting and eligible admission. Dry-run requires the relevant write authorization (e.g. create/patch), even though nothing is persisted. It can fail if webhooks do not declare acceptable dry-run behavior. Use separately scoped credentials. Do not change admission webhooks or bypass authorization to force a test.

Proposed constraints:

- Disabled by default. Require `--server-dry-run`, explicit context, confirmation of context name and explicitly allowed namespace.
- Recommend disposable kind/K3s or approved non-production environment; no automatic production validation.
- Start with a small allowlist of namespaced workload types (e.g. Deployment, Service, ConfigMap metadata-only fixture) after security review. Deny Secrets, RBAC objects, CRDs, namespaces, admission configuration, arbitrary custom resources and privileged control-plane objects in initial mode.
- Require a pre-existing target namespace; never create namespace, CRD or prerequisites automatically. If required objects are not already present, report dependency limitation.
- Use client-go `DryRun: []string{metav1.DryRunAll}` on every permitted request; tests assert query parameter. Choose and document create versus apply/patch semantics; no hidden changes to existing objects. MVP P1 should prefer create dry-run with explicit object naming policy and report conflicts instead of silently retrying with patch.
- No fallback to real write, even on unsupported dry run, webhook denial or API timeout.
- Validate objects individually; a dry-run object is not persisted and cannot satisfy the next object's existence requirement. Report sequence limitations.
- Sanitize request/response summaries and mutation field paths. Do not persist raw returned objects, webhook messages that may contain sensitive values, or raw input secret data.
- Admission hooks and external integrations are only as safe as their implementation; choose trusted test environments. No blanket guarantee of zero external side effects from third-party webhook bugs.

### 13.3 Evidence comparison

A compare operation should answer: what capability was added/removed/changed; whether coverage changed; which findings are new, resolved, unchanged or unknown; and whether rule/input version changes make comparisons non-equivalent. Do not classify a missing evidence record as a resolved problem. Report stale or missing comparisons as unknown. Avoid diffing raw manifests with secrets; compare stable identifiers and sanitized structured fields.

### 13.4 Representative end-to-end example

Source profile contains `gp3` backed by a provider CSI driver and a declared cloud identity integration. Target profile (K3s demonstration) contains a different storage class; ingress evidence may be incomplete. Workload references `gp3` and a provider-specific ServiceAccount annotation.

Expected outcome: explicit storage class mismatch with path; cloud identity advisory or unknown depending on evidence; ingress unknown if unavailable; supported Deployment GVK passes only its own API rule. A user may create an explicit target storage mapping, but still needs backup/restore validation and alternative identity setup. After re-collecting evidence, compare reports to establish which scoped checks changed. The final report must not advertise "migration complete".

## 14. Security, privacy and reliability

### 14.1 Threat model

| Threat | Example | Mitigation / test |
|---|---|---|
| Accidental write to production | Wrong context or dry-run omitted | Explicit context; separate validator; transport guard; test every method and dry-run flag |
| Credential exposure | Report contains kubeconfig token, endpoint or exec output | No raw config; allowlisted fields; redact diagnostics; synthetic canary tests |
| Secret leakage | Manifest contains Secret or literal credentials | Never persist raw objects; redact values; no Secret API permissions; test all report formats |
| Untrusted configuration execution | kubeconfig exec credential plugin, renderer plugins | Trusted inputs only; no implicit kubeconfig from repository; no native renderer execution by default |
| Malicious manifests | YAML alias bombs, large input, deep nesting | Resource limits, fuzzing, cancellation, symlink restrictions |
| Path traversal | Output/file reference escapes allowed path | Normalize paths; no arbitrary remote URI; atomic safe writes |
| Terminal/markup injection | Resource names or messages contain escape sequences | Sanitize text, escape Markdown, structured JSON, SARIF validation |
| Stale/forged evidence | Old profile claims capability exists | Freshness, source and digest; optional verified signing later; unknown on conflicts |
| API exhaustion | Excessive list requests or retries | Bounded concurrency, QPS, pagination and timeouts; no watch loops |
| False assurance | Missing evidence reported as pass | Explicit outcomes, coverage and limitations; test incomplete profiles |
| Supply chain compromise | Modified release binary or CI action | Pin dependencies/actions, SBOM, signed checksums, provenance and review |
| Cross-tenant topology disclosure | Shared report contains internal addresses or labels | Opaque aliases, minimal facts, redaction, review before sharing |

### 14.2 Security invariants

1. No telemetry, analytics or hidden network calls by default.
2. Offline commands cannot construct a cluster client or contact remote schema servers.
3. Snapshot collection must use only approved GET/LIST/discovery operations. No Secret reads, exec, logs, port-forward or watch privileges.
4. Dry-run validation must be opt-in, separately scoped, non-persistent and never fall back to real writes.
5. Reports and logs are built from sanitized typed facts, not raw objects. Avoid recording sensitive annotation values, environment values, URLs, node labels, raw webhook responses, tokens or private registry credentials.
6. Never suppress missing evidence merely to pass CI. Preserve scope and omissions.
7. Release artifacts must have integrity verification instructions. Avoid executing remote scripts as the primary installation path.

### 14.3 Operational design

Use structured error types (invalid input, unavailable evidence, unauthorized, operational timeout, internal error), context cancellation and bounded memory. Collectors should return a typed partial result with reason, not terminate the whole process for an optional failed query. An overall deadline and per-request timeout should be configurable. Report only sanitized diagnostic context. Close response bodies and cancel goroutines. Atomic output uses a temporary file in the destination directory and appropriate permissions; clean temporary files on failure. Windows behavior must be tested before claiming support.

Publish SECURITY.md with a private vulnerability reporting route, supported versions, acknowledgement target and coordinated disclosure expectations. Do not promise 24/7 response as a single maintainer. Document threat model changes and dependencies in release notes. Before stable release, seek independent security review if resources permit; record findings and remediation honestly.

## 15. Technology choices and repository

| Area | Proposed technology | Rationale / constraints |
|---|---|---|
| Language | Go (supported release at implementation time) | Portable CLI, Kubernetes ecosystem libraries |
| CLI | Cobra or standard flag package | Stable commands/help/completion; choose after dependency review |
| Kubernetes APIs | k8s.io/client-go, apimachinery, api | Native discovery and REST; align Kubernetes library versions |
| YAML/JSON | Kubernetes-compatible decoder plus strict validation | Preserve input semantics; test duplicate keys/limits |
| Schema validation | JSON Schema library, pinned version | Portable profile/report contracts |
| Graph | Small typed in-memory adjacency lists | No graph database necessary |
| Policy | Deterministic Go rules | Auditable, testable; no arbitrary plugins in MVP |
| Logging | log/slog or minimal structured diagnostics | Central redaction; logs on stderr |
| Test harness | Go testing, fuzzing, httptest, kind/K3s | Unit, transport and integration evidence |
| Release | GoReleaser or equivalent, CI | Cross-platform archives, checksums, signatures, SBOM |
| Documentation | Markdown static site if needed | Accessible and easy to host independently |
| Licence | Apache-2.0 proposed | Review compatibility and third-party notices; align if upstreaming |

Pin exact versions when development starts. Do not invent a future Kubernetes/Go support matrix. Define supported versions from tested releases and upstream policies; never advertise all distributions. Keep `go.mod` and `go.sum` committed and check dependency licensing. Prefer standard library where practical.

### 15.1 Suggested repository layout

```text
KubeTraverse/
├── cmd/kubetraverse/
│   └── main.go
├── internal/
│   ├── cli/                         # commands, config, exit policies
│   ├── input/                       # bounded reader, parser, normalizer
│   ├── discovery/                   # context/client factory and collectors
│   ├── evidence/                    # provenance, sanitization, digest
│   ├── profile/                     # schema, codec, merge, freshness
│   ├── graph/                       # resources, edges, dependency resolution
│   ├── rules/
│   │   ├── api/
│   │   ├── storage/
│   │   ├── networking/
│   │   ├── identity/
│   │   ├── admission/
│   │   └── compute/
│   ├── assess/                      # deterministic evaluation
│   ├── validate/                    # separate opt-in dry-run component
│   ├── compare/                     # profile/report semantic comparison
│   ├── report/                      # text, JSON, SARIF, Markdown
│   └── safety/                      # transport guard and redaction
├── pkg/                             # public reusable API only after stability decision
├── schemas/                         # versioned profile and report JSON schemas
├── profiles/examples/               # explicit illustrative profiles, not verified universal facts
├── testdata/
│   ├── manifests/
│   ├── profiles/
│   ├── golden/
│   └── malformed/
├── integration/                     # disposable cluster setup and test harness
├── examples/                        # Helm, Kustomize, CI, end-to-end demo
├── docs/
│   ├── architecture.md
│   ├── evidence-model.md
│   ├── permissions.md
│   ├── rules.md
│   ├── limitations.md
│   ├── compatibility.md
│   └── decisions/
├── .github/workflows/
├── README.md
├── CONTRIBUTING.md
├── CODE_OF_CONDUCT.md
├── SECURITY.md
├── GOVERNANCE.md
├── LICENSE
├── NOTICE                          # when applicable
├── CHANGELOG.md
├── go.mod
└── go.sum
```

If upstream maintainers accept the project, adapt to their repository structure and architecture rather than forcing this layout. The public library API is optional until consumers demonstrate need; versioned evidence schemas are the minimum interoperability contract.

### 15.2 Engineering conventions

Small packages with explicit dependencies; interfaces only where they improve testability or separation. Pass context for blocking operations. Prefer typed errors with safe public messages. Avoid globals for config or target. Separate pure rules from I/O. Format with gofmt, run go vet and selected linters; use `go test -race` for concurrent components. Document exported APIs and keep issue/PR links to requirements. Do not expose generated API code as a substitute for review. Deterministic code generation is separate from generative AI and must still comply with any grant conditions.

## 16. Testing and benchmarks

### 16.1 Test pyramid

| Layer | Focus | Tools | Release gate |
|---|---|---|---|
| Unit | Rules, parser, graph, IDs, schema, compare | Go testing/table tests | Every P0 case and unknown path |
| Property/fuzz | YAML/JSON limits, canonicalization, path safety | Go fuzzing | No panic or unbounded input handling on corpus |
| Transport | HTTP method allowlist, deadlines, dry-run query, retries | httptest, custom RoundTripper | All safety invariants pass |
| Integration | Real Kubernetes discovery, RBAC, admission | kind, K3s | Reproducible tests in documented versions |
| End-to-end | Render → snapshot → assess → compare | Disposable clusters, fixture app | Expected findings/unknowns and no persistence |
| Compatibility | OS/arch, Kubernetes versions | CI matrix | Only claim tested combinations |
| Acceptance/pilot | Independent workflows and report usability | User trials | Report actual outcomes, not synthetic endorsements |

### 16.2 Minimum acceptance test catalogue

| Test ID | Scenario | Expected result |
|---|---|---|
| AT-01 | Multi-document YAML including List | Stable resource count and origin |
| AT-02 | Invalid YAML / duplicate keys | Input error; no misleading report |
| AT-03 | Duplicate canonical resource identity | Explicit ambiguity; no silent overwrite |
| AT-04 | Omitted namespace for namespaced object | Explicit configured default; not applied to cluster-scoped kind |
| AT-05 | Unknown CRD scope | Unknown; no invented namespace semantics |
| AT-06 | Successful API discovery | Available exact GVK recognized |
| AT-07 | Partial aggregated discovery | Missing kind reported unknown in affected group |
| AT-08 | Forbidden StorageClass list | Unknown; not absent |
| AT-09 | Complete empty StorageClass list | Explicit absence for referenced class |
| AT-10 | Pagination interrupted | Partial coverage, no false missing inference |
| AT-11 | Named class missing | Blocker with graph path and remediation |
| AT-12 | Named class planned in input | Prerequisite planned; runtime unknown |
| AT-13 | Omitted vs explicit empty class | Distinct interpretation |
| AT-14 | Source/target provisioner changed | Advisory with no assumed data portability |
| AT-15 | Access mode unsupported with authoritative evidence | Scoped failure |
| AT-16 | Access mode evidence absent | Unknown, not guessed |
| AT-17 | IngressClass missing with complete evidence | Scoped failure |
| AT-18 | IngressClass present, controller health unverified | Class rule passes; runtime not claimed |
| AT-19 | LoadBalancer implementation unknown | Unknown with next verification step |
| AT-20 | Cloud identity annotation | Key detected, value not leaked |
| AT-21 | Optional ConfigMap/Secret ref | Correct dependency semantics; no Secret request |
| AT-22 | Multiple workloads use same missing class | Root finding linked to multiple impact paths |
| AT-23 | Cyclic reference graph | Bounded traversal and stable output |
| AT-24 | Conflicting evidence | Unknown/conflict with both sources |
| AT-25 | Stale profile | Freshness warning/unknown according to policy |
| AT-26 | Same semantic input twice | Stable IDs and canonical findings |
| AT-27 | Rule version change | Comparison labels non-equivalent semantics |
| AT-28 | New/resolved/unknown transitions | Resolved only when evidence supports it |
| AT-29 | Offline mode with network trap | No DNS or HTTP calls |
| AT-30 | Collector transport guard | No POST/PATCH/PUT/DELETE |
| AT-31 | Dry run disabled | No write-authorized request |
| AT-32 | Dry run enabled in approved namespace | Request has dryRun=All; object not persisted |
| AT-33 | Dry run denial or webhook rejection | Scoped failure; no fallback |
| AT-34 | Dry run without prerequisite | Explicit limitation, no automatic creation |
| AT-35 | Secret canary in YAML, annotations, error | No canary in reports/logs/profile |
| AT-36 | Huge input, alias expansion, deep nesting | Bounded failure |
| AT-37 | Symlink/path traversal fixture | No root escape |
| AT-38 | Malicious terminal / Markdown characters | Escaped or rejected |
| AT-39 | Cancellation while collecting | Bounded return; no leaked goroutines |
| AT-40 | CI threshold / unknown policy | Documented exit codes and valid JSON |
| AT-41 | Cross-target fixture on kind and K3s | Reproduce documented difference or revise hypothesis |
| AT-42 | Compare to existing kubeport output | Document actual differentiation, not just identical checks |
| AT-43 | Report schema and SARIF validation | Valid machine-readable output, no unsafe paths |
| AT-44 | Fresh installation from signed release | Verification instructions work on supported platform |
| AT-45 | Independent pilot walkthrough | User can complete workflow without author intervention or issues logged |

### 16.3 Fixture scenarios

- Minimal stateless application: Deployment, Service, ConfigMap, ServiceAccount; should have no confirmed blockers on compatible profiles but may have unknowns.
- Stateful database: StatefulSet with named PVC template, provider-specific class; compare to alternate provisioner.
- Ingress application: explicit IngressClass and backend Service; target with missing controller/class evidence.
- Custom controller application: CRD and custom resource; distinguish planned availability from live availability.
- Identity-dependent application: provider annotation with synthetic value; verify redaction.
- Restricted namespace fixture: workload configuration that violates a chosen admission constraint in disposable cluster; test API outcome independently of static advisory.
- Partial access fixture: credentials deny storage/ingress list; no false pass/fail.
- Hostile input fixture: duplicate keys, secrets, excessive aliases, path traversal and escape characters.

Keep all fixture credentials synthetic. Do not copy user production manifests into public tests without permission and review. Each fixture README records its purpose, setup, expected results, versions and known limitations. Use disposable clusters and teardown scripts with explicit context checks; test harness lifecycle is separate from the CLI's production safety contract.

### 16.4 Benchmark method

Generate deterministic bundles of 100, 1,000 and 10,000 small resources with fixed graph density; measure parse, graph, rules and serialization separately. Run at least five repetitions and report median and range, machine specs, OS, Go version, commit and memory. Profile CPU/heap for bottlenecks. Benchmark offline assessment separately from API latency. For collection, report API request count, retry count and time to completion under normal and induced partial failures. Publish raw benchmark scripts and outputs; do not claim target performance until measured.

### 16.5 Quality gates

- `go test ./...`, `go test -race ./...` for supported packages, `go vet ./...`, formatting and selected lint checks pass.
- P0 parser/graph/rules have explicit case coverage; suggested coverage target ≥80% for core packages, not a substitute for semantic tests.
- All public schemas validate reference samples; golden output diffs reviewed.
- Integration and security invariants tested against real API server and guarded transport.
- Dependency vulnerability findings reviewed, with exceptions documented and expiry.
- Documentation examples exercised in CI where feasible.

## 17. CI, integrations and developer experience

### 17.1 CI design

PR workflow: format/lint → unit/race → schema/golden → security checks → limited integration suite. Scheduled or manually approved workflow: expanded kind/K3s matrix, fuzz corpus, benchmarks and dependency review. Release workflow: reproducible build attempt, archive checksums, SBOM, signing/provenance where configured, clean-install smoke test and release notes. Pin third-party actions to reviewed immutable revisions. Use minimal token permissions. Never expose kubeconfig or secrets to untrusted fork PRs; do not run untrusted PR code with privileged `pull_request_target` credentials.

### 17.2 Consumer workflow

A consumer can render locally, supply a committed reviewed snapshot and run the offline scanner. Target snapshots may contain sensitive topology; publish only approved redacted fixtures. CI should store sanitized reports rather than raw manifests. Use a pinned release and verify digest/signature. A future reusable action should not need cluster credentials for ordinary assessment; snapshot creation happens separately on trusted infrastructure.

Illustrative steps (not a working published action):

```bash
helm template demo ./chart -n demo > rendered.yaml
kubetraverse assess --input rendered.yaml --target profiles/target.json \
  --output json --out portability.json --fail-on blocker --unknown-policy fail
```

Provide `--help`, example config, explanations for each rule, machine-readable output and friendly errors. No interactive prompts in CI; validation confirmation is an explicit flag. Support plain text without color, screen-reader friendly descriptions and avoid relying on color alone. A GitHub SARIF integration must use stable rule IDs and locations and disclose any upload of reports to third-party hosting.

### 17.3 Integration opportunities

| Project | Potential collaboration | Prerequisite |
|---|---|---|
| Existing kubeport | Live discovery/profile export, evidence-aware checks | Maintainer interest and schema compatibility |
| Velero | Link assessment findings to migration prerequisites | Agreed interface; no backup manipulation |
| Crane | Export dependency evidence before transformation | Confirm workflow need |
| Helm/Kustomize | Document rendered-input pipelines | No unsafe implicit execution |
| KubeStellar | Test multi-cluster portability examples | Project approval, actual use case |
| GitOps tools | Offline CI or pre-merge checks | User demand; no controller required initially |

No listed project is a confirmed partner or adopter. Prioritize one meaningful upstream integration over multiple superficial integrations.

## 18. Engineering backlog

Effort estimates are indicative engineering hours, not funding commitments. P0 tasks should be prioritized only after gate zero. Each task requires an issue, acceptance evidence, tests and documentation where appropriate. Dependencies are abbreviated task IDs. The estimates sum to a broad range; validate against actual pilot scope before committing. Optional tasks may exceed the 16-week target and should be removed or renegotiated rather than rushed.

| ID | Priority | Task | Depends on | Est. hours | Acceptance / output |
|---|---|---|---|---:|---|
| T01 | P0 | Audit existing kubeport source and roadmap | — | 6–10 | Versioned comparison and open questions |
| T02 | P0 | Reproduce three real portability cases | — | 8–12 | Fixtures, competitor commands and outputs |
| T03 | P0 | Interview users and contact upstream | T01 | 6–10 | Feedback log, opt-in pilot interest, go/no-go |
| T04 | P0 | Decide upstream vs companion, name/licence | T01–03 | 3–5 | ADR, reviewed licence/name decision |
| T05 | P0 | Define profile/evidence/report schema | T04 | 6–10 | Schema draft, sample data, version rules |
| T06 | P0 | Repository/CLI/test scaffolding | T04 | 4–6 | Build, help, test CI |
| T07 | P0 | Bounded manifest reader | T06 | 6–10 | Multi-doc/stdin/path/limit tests |
| T08 | P0 | Normalize keys, origin and scope | T07 | 6–10 | Duplicate/scope/location fixtures |
| T09 | P0 | Redaction and safe diagnostic layer | T05,06 | 6–10 | Canary leakage tests |
| T10 | P0 | Profile codec, canonicalization, validation | T05,09 | 6–10 | Deterministic schema validation |
| T11 | P0 | Explicit context and transport guard | T06,09 | 5–8 | No mutating calls; TLS/context tests |
| T12 | P0 | Version/API discovery collector | T11 | 6–10 | Partial group failure fixtures |
| T13 | P0 | StorageClass/CSI collector | T11 | 5–8 | Coverage + allowlist tests |
| T14 | P0 | Ingress/namespace capability collector | T11 | 5–8 | Scoped facts and forbidden results |
| T15 | P0 | Snapshot CLI, timeout and pagination | T10–14 | 6–10 | Profile export, partial results |
| T16 | P0 | Resource graph index and typed edges | T08 | 8–12 | PVC/SA/config refs, cycles |
| T17 | P0 | Rule interface and deterministic engine | T10,16 | 6–10 | Status semantics and stable results |
| T18 | P0 | API and CRD rules | T12,17 | 4–7 | Pass/fail/unknown cases |
| T19 | P0 | Storage rule set | T13,17 | 6–10 | Class/default/provisioner checks |
| T20 | P0 | Networking rules | T14,17 | 5–8 | Class/annotation/load balancer checks |
| T21 | P0 | Identity and admission advisory rules | T14,17 | 5–8 | Redacted, evidence-scoped results |
| T22 | P0 | Graph impact and coverage rules | T16,17 | 5–8 | Root cause grouping and unknowns |
| T23 | P0 | Text and JSON reporting | T09,17 | 5–8 | Schema and golden outputs |
| T24 | P0 | Comparison and stable finding IDs | T10,23 | 5–8 | New/resolved/unknown transitions |
| T25 | P0 | CI policy and exit codes | T23,24 | 3–5 | Blocker/unknown thresholds |
| T26 | P0 | Real kind/K3s fixtures and RBAC docs | T15,25 | 8–14 | End-to-end repeatable demo |
| T27 | P0 | Security/fuzz regression tests | T07,09,11 | 6–10 | Input bounds and leakage suite |
| T28 | P0 | v0.1 docs, release and benchmark | T23–27 | 6–10 | Verified artifact, install guide, measured results |
| T29 | P1 | Helm/Kustomize rendered-input examples | T28 | 4–6 | Reproducible pipelines |
| T30 | P1 | Evidence overrides/freshness/suppressions | T10,17 | 6–10 | Conflicts and expiry cases |
| T31 | P1 | Multi-target matrix and report export | T24 | 5–8 | JSON/Markdown/SARIF tests |
| T32 | P1 | Dry-run threat review and transport | T11,28 | 6–10 | Separate permissions and allowlist ADR |
| T33 | P1 | Dry-run execution and mutation evidence | T32 | 8–14 | No persistence/fallback tests |
| T34 | P1 | Additional rules from pilot feedback | T28 | 8–14 | Prioritized evidence-backed rule fixtures |
| T35 | P1 | CI consumer integration | T28,31 | 5–8 | Pinned example, sanitized artifacts |
| T36 | P1 | Pilot walkthroughs and usability fixes | T28 | 8–14 | Independent feedback, fixes or pivot |
| T37 | P1 | Release integrity, SBOM and governance | T28 | 6–10 | Signing instructions, security policy |
| T38 | P1 | Upstream interoperability prototype | T03,28 | 6–12 | Agreed schema/PR/demo or documented rejection |
| T39 | P1 | v0.2 pilot release, acceptance review | T29–38 | 6–10 | Release evidence and limitation review |
| T40 | P2 | External runtime evidence import | T39 | 8–14 | Scope/digest schema, no automated prod tests |
| T41 | P2 | Additional provider/distribution tests | T39 | 10–20 | Maintained tested support matrix |
| T42 | P2 | Krew/public library packaging | T39 | 6–12 | Verified publishing and API docs |
| T43 | P2 | Stable release and funding readiness | T39 + maturity | 8–14 | Adoption evidence, roadmap, maintenance budget |

### 18.1 Issue template

```text
Title: [component] observable outcome
Problem / user workflow:
Evidence or reproducer:
Requirement ID and priority:
Proposed scope and non-goals:
Dependencies:
Acceptance criteria (including unknown/failure cases):
Security/privacy considerations:
Tests and documentation:
Reviewer / maintainer decision:
```

Do not open dozens of issues on someone else's project without consent. If upstreaming, agree on milestones and use their contribution process. Avoid overstating readiness or asking users to install experimental tooling in production.

## 19. Timeline and final deliverables

### 19.1 Milestone schedule

| Milestone | Timing (relative) | Scope | Exit gate |
|---|---|---|---|
| M0 Validate and decide | Weeks 1–2 | T01–04 | Real gap, upstream decision, name and scoped use case; otherwise stop/pivot |
| M1 Core contracts | Weeks 3–4 | T05–11 | Schemas, bounded parser, redaction, CLI and safety tests |
| M2 Live evidence | Weeks 5–6 | T12–16 | Read-only profile, partial coverage, graph and real cluster fixture |
| M3 Offline assessment | Weeks 7–8 | T17–25 | Rules, comparison, reports and policy exit codes |
| M4 MVP release | Weeks 9–10 | T26–28 | Reproducible kind/K3s demo, security tests, public experimental release |
| M5 Pilot extensions | Weeks 11–13 | Selected T29–35 | User-driven additions, optional dry-run only if reviewed |
| M6 Adoption and hardening | Weeks 14–16 | T36–39 | Pilot feedback, interoperability, release evidence and limitations |
| M7 Mature project | Later, evidence dependent | T40–43 | Independently used stable software and sustainability plan |

Indicative schedule for a solo part-time developer. If M0 shows strong overlap with upstream, remaining milestones should become an upstream contribution plan or be revised. The complete P1 backlog is aspirational: prioritize according to measured effort; do not promise all extensions in 16 weeks. Do not start funded work assuming reimbursement without written agreement.

### 19.2 Final deliverables and acceptance

| ID | Deliverable | Target | Verification artifact |
|---|---|---|---|
| D01 | Research/competition report and decision | M0 | Actual versioned reproducer comparison and ADR |
| D02 | User validation notes | M0/M6 | Consented or anonymized feedback, unresolved objections |
| D03 | Open-source codebase or upstream accepted scope | M1 | Licence, build instructions, repository/PR links |
| D04 | Versioned capability snapshot schema | M1 | JSON Schema, sample profiles and validation tests |
| D05 | Versioned finding/report schema | M1/M3 | JSON Schema, reference outputs and compatibility notes |
| D06 | Go CLI and local assessment entry point | M3 | Buildable source, help, exit-code tests |
| D07 | Bounded manifest parsing and resource index | M1 | Parser fixtures, origin and duplicate tests |
| D08 | Read-only live capability collector | M2 | Transport guard, RBAC docs, integration results |
| D09 | Coverage and provenance model | M2 | Partial/forbidden/stale examples and redacted evidence |
| D10 | Dependency graph and impact paths | M2/M3 | Fixture graph assertions and explanation output |
| D11 | Minimum 10 documented evidence-aware rules | M3 | Positive/negative/unknown tests, source references |
| D12 | Text and JSON reports | M3 | Valid schemas, stable IDs, golden files |
| D13 | Profile/report comparison and CI gate | M3 | Transition tests and example pipeline |
| D14 | End-to-end reproducible demo | M4 | Setup and teardown docs, kind/K3s results |
| D15 | Security/privacy threat model and tests | M4 | No-write/no-secret/no-network checks and disclosure policy |
| D16 | Performance measurements | M4 | Benchmark scripts, raw measured results and environment |
| D17 | Experimental release artifacts | M4 | Tagged release, checksums and install verification |
| D18 | Documentation set | M4 | Quickstart, permissions, rules, schemas, limitations, troubleshooting |
| D19 | Rendered Helm/Kustomize and CI example | M5 | Runnable pinned examples |
| D20 | Optional multi-target/SARIF/Markdown | M5 | Schema tests and matrix demo; scope dependent |
| D21 | Optional server dry-run evidence | M5 | Approved threat review and no-persistence tests; scope dependent |
| D22 | Pilot feedback and prioritized fixes | M6 | Independent attempts, issue links, decisions |
| D23 | Upstream interoperability outcome | M6 | Accepted integration, prototype, or documented reason not pursued |
| D24 | Pilot release, security and governance docs | M6 | v0.2 artifacts, changelog, support policy |
| D25 | Maintenance and adoption roadmap | M6/M7 | Public backlog, responsibility model, verifiable metrics |

Only D01–D18 are baseline candidate development deliverables; D19–D25 are pilot/maturity work, with explicit scope gates. They are proposed outcomes, not completed work. For a grant, independently negotiate a smaller precise set with acceptance criteria and budget. A grant agreement may differ substantially from this plan.

## 20. Release, operations and governance

### 20.1 Release stages

- **v0.1 experimental:** two tested environments, read-only/offline, schemas marked experimental, no runtime certification. Support documented in README.
- **v0.2 pilot:** fixes from real users, optional additional evidence and reporting, clearer schema stability, signed artifacts and maintenance policy.
- **v1.0 stable:** only after support matrix, independent use, schema change policy, security review and operational ownership are sufficiently mature. No arbitrary deadline for v1.0.

Use semantic versioning for code and explicit schema/rule versions. A rule behavior change can change CI outcomes; document in changelog and provide migration notes. Avoid silent auto-updates of rules. Archive release artifacts and schemas publicly under suitable licences. Keep dependencies updated, review advisories, and avoid claiming reproducibility until independent rebuilds match or variance is documented.

### 20.2 Required documentation

README: one-sentence purpose, distinction from existing tools, installation, minimal example, support matrix, privacy and limitations. Quickstart: offline sample and separate live snapshot workflow. Security/RBAC guide: exact permissions, trusted kubeconfig warning, dry-run semantics. Rule guide: ID, evidence, applicability, limitations and remediation. Schema docs: versions, examples and canonicalization. Troubleshooting: missing permissions, stale evidence, wrong context, unsupported resources, parser errors. Contributor guide: setup, tests, issue process and code review. Governance: maintainers, decision process, release responsibility. Licence/NOTICE: third-party attribution. Accessibility: meaningful text output, no color-only signals, clear errors and keyboard-friendly docs.

### 20.3 Maintenance routine

Weekly review of issues and regressions when feasible; monthly dependency and rule-source review; periodic compatibility tests; releases driven by changes and security needs. Publish realistic response expectations, not guaranteed support SLAs. Add maintainers through documented trust and contribution process. Keep project governance transparent and avoid dependence on one proprietary CI platform by documenting local build/test commands. If upstreaming, follow existing governance and release cadence instead.

## 21. Adoption and market validation

### 21.1 Initial customer discovery

Talk to people who have actually migrated, maintained multi-distribution charts, or managed hybrid clusters. Start with K3s/Helm communities, platform engineers, self-hosters and existing upstream maintainers. Ask permission before promoting a project or recording a call. Suggested interview prompts:

- Describe the last time a Kubernetes workload failed when moving environments. What actually broke?
- How did you discover the issue? How long did resolution take?
- Which migration, policy, linter or inventory tools did you use? What remained manual?
- Would a live capability snapshot and evidence graph change your decision? Why or why not?
- What cluster permissions would be acceptable? Which data could not leave your environment?
- Would you run a check continuously in CI or only during migration? What would make it too noisy?
- Would you try a small demo? What result would make it worth keeping?

Do not pitch the solution before understanding the problem. Record negative feedback and existing satisfactory alternatives. Do not count likes, stars, chat reactions or downloads as confirmed production use.

### 21.2 Adoption funnel

| Stage | Tactic | Evidence to record |
|---|---|---|
| Discover | Technical write-up with real reproduction and comparison | Relevant feedback, issue links |
| Try | One-command offline demo and small binary | Voluntary feedback, reproducible setup |
| Integrate | CI example and upstream schema compatibility | Public integrations or consented reports |
| Return | Stable findings, baselines, versioned profiles | Repeated usage confirmed by users |
| Contribute | Good first issues, rule templates, review | Independent contributors and merged changes |
| Sustain | Transparent roadmap and maintenance | Real dependencies, maintainer burden, funding plan |

No telemetry by default. Use public GitHub metrics, opt-in surveys and explicit user testimonials only with consent. Never invent users, generate fake stars or claim affiliation/endorsement. Adoption targets are hypotheses: 3 pilots, 5 independent users, 2 useful ecosystem integrations, 5 external contributors over the first 6–12 months if the project proves useful. A mature project may need a different timeline.

### 21.3 Launch content

A credible launch demonstrates a specific problem and verified outcome, not claims to solve all Kubernetes portability. Publish the original fixture, target profile, existing tool comparison, resulting evidence and limitations. Invite feedback rather than asking for stars. Prioritize improving the tool for a real pilot over adding a dashboard, logo or large feature list. Do not imply that NLnet, CNCF or any upstream project endorses the work without permission.

## 22. NLnet and FLOSS/fund readiness

### 22.1 NLnet Restack fit — research notes, not an application

Restack supports open internet infrastructure, user autonomy and reduced vendor dependence. A portable evidence format and self-hosted/offline assessment could be relevant if they demonstrably help independent operators move between infrastructure providers. General-purpose Kubernetes tooling alone does not establish strategic relevance. Read the current eligibility and applicant guide, including open-source licensing, geographical conditions, assessment criteria and grant-specific requirements. Confirm the live deadline and applicant eligibility directly before submitting.

The original proposed standalone portability linter has direct overlap with existing kubeport. An upstream evidence extension or interoperable companion may be more convincing, but only after maintainer/user validation. Do not frame duplicate work as novel. Do not claim adoption or technical benchmarks that have not been measured.

**AI policy:** This document is AI-generated and must not be submitted as a proposal, used as a substitute for independent technical authorship or claimed as funded work. NLnet's policy limits generative AI use in applications and funded development; review current text and obtain clarification for any uncertain activity, including use of this planning material. Keep provenance records and disclose relevant existing generated content/code. Independently decide the scope, write application responses, implementation and funded documentation. Conventional deterministic automation may be permitted under the policy; confirm conditions.

### 22.2 Independent planning questions

Before drafting an application yourself, establish: specific user problem, public-interest relevance, existing alternatives and remaining gap, agreed upstream collaboration where applicable, minimum deliverables, credible effort/cost, maintenance responsibilities, licence, independent security review where needed, availability and eligibility, and how results remain openly usable. Verify current programme rules rather than relying on previous conversation dates or amounts. No sample grant narrative is provided here because the policy prohibits generated proposals.

### 22.3 Budget planning worksheet (blank)

| Work package | Independently estimated hours | Eligible cost basis | Cost | Acceptance evidence |
|---|---:|---|---:|---|
| Validation and technical research | | | | |
| Open schema and evidence model | | | | |
| Read-only discovery | | | | |
| Graph and scoped assessment | | | | |
| Tests, security and reproducibility | | | | |
| Documentation and integration | | | | |
| Pilot feedback and maintenance handoff | | | | |

Estimate effort based on actual scope and availability, including university commitments and other projects. Do not inflate requested amounts to fit a maximum. Verify which costs are eligible, whether any work may begin before agreement, payment terms and reporting obligations. Avoid double funding the same deliverables. Keep work and costs traceable. Consider tax and banking obligations independently; no financial/legal conclusion is implied here.

### 22.4 FLOSS/fund readiness

FLOSS/fund's FAQ focuses on existing widely used and impactful projects and excludes very new or minimally used projects. This is a future sustainability path, not an immediate launch grant. If the project becomes genuinely adopted, independently prepare a maintenance plan and publish the required `funding.json` manifest according to the official schema. Do not manufacture adoption metrics to qualify. If the work is an upstream extension, obtain authorization and agree who owns and receives funding; project funding is not automatically personal income.

Potential readiness evidence: independent organisations using it; active releases and security support; downstream projects relying on schema/library; maintainer workload; public contribution history; funding needs for distinct future maintenance; open licence and governance. Suggested milestones (not official thresholds): at least 6–12 months active maintenance, meaningful independent users, recurring integrations and stable releases. Stars alone are weak evidence. Read [FLOSS/fund FAQ](https://floss.fund/faq/) and [funding.json](https://fundingjson.org/) directly before applying.

## 23. Risks and decisions

| Risk | Likelihood / impact (qualitative) | Mitigation | Decision trigger |
|---|---|---|---|
| Existing kubeport already solves proposed gap | High / High | Gate zero, run latest code, contact maintainers | Upstream or stop if overlap is material |
| Users only migrate rarely | Medium / High | Validate recurring CI and evidence refresh use case | Pivot if no recurring need |
| Read-only permissions too broad for users | Medium / High | Offline profile, minimal RBAC, optional facts | Remove invasive collector categories |
| Static evidence overstates runtime behavior | High / High | Four evidence layers, explicit unknowns | Block release if false pass semantics |
| Cloud-specific rule drift | High / Medium | Versioned source references and narrow supported profiles | Deprecate unmaintained rules |
| Dry-run hooks trigger unexpected external behavior | Low–Medium / High | Separate credentials, trusted non-prod, allowlist, tests | Keep disabled or defer if review fails |
| Sensitive metadata leaks | Medium / High | Allowlist, no secrets, redaction, canary tests | Stop release and remediate |
| Cross-cluster integration expensive | Medium / Medium | Start with kind/K3s and limited matrix | Reduce scope rather than fake support |
| Solo-maintainer overload | High / Medium | Scope discipline, upstream collaboration, documented handoff | Defer P1/P2 work |
| Grant ineligibility or AI-policy conflict | Medium / High | Verify policy, independently authored work, disclose | Do not submit noncompliant application |
| No FLOSS adoption threshold met | High initially / Medium | Build for genuine usefulness; evidence before application | Delay sustainability request |

### 23.1 Open decisions / ADR backlog

- ADR-001: upstream extension vs companion vs cancellation (M0).
- ADR-002: unique project name and licence (M0).
- ADR-003: evidence schema canonicalization and identity (M1).
- ADR-004: Kubernetes scope/identity normalization (M1).
- ADR-005: collector RBAC and safe allowlist (M1/M2).
- ADR-006: deterministic rule representation and external rules (M3).
- ADR-007: dry-run semantics, approved resource kinds and permissions (M5, if pursued).
- ADR-008: profile trust/signature model (future).
- ADR-009: support matrix and release policies (M4).
- ADR-010: adoption metrics, privacy and governance (M6).

For each ADR record context, considered options, decision, consequences, evidence and review date. All proposed technology choices in this specification may be revised based on gate zero.

## 24. Definition of done

### MVP (v0.1 experimental)

- [ ] M0 confirms a meaningful gap, with existing kubeport comparison and upstream decision.
- [ ] Unique name or upstream integration agreed; licence compatible.
- [ ] Code builds from public repository with documented dependencies.
- [ ] Profile/report schema and sample fixtures validate.
- [ ] Offline assessment performs zero network requests.
- [ ] Live collection explicitly selects context and performs no mutating API requests.
- [ ] No Secret API reads or persisted secret values in synthetic tests.
- [ ] Partial, forbidden, unknown and stale facts are not represented as pass or confirmed absence.
- [ ] At least 10 evidence-aware rules with scoped pass/fail/unknown test cases.
- [ ] Dependency paths and root-cause grouping work on fixtures.
- [ ] Text/JSON reports and CI exit codes are stable and documented.
- [ ] Profile/report comparison distinguishes resolution from missing evidence.
- [ ] End-to-end examples run on documented versions of kind and K3s.
- [ ] Actual benchmarks and supported environment limitations published.
- [ ] Release artifacts, checksums, installation and troubleshooting documentation available.
- [ ] Security policy and threat model reviewed; known critical issues addressed.

### Pilot release

- [ ] Independent pilots attempted; results documented with consent or anonymized.
- [ ] User-prioritized improvements implemented or clearly deferred.
- [ ] Rendering/CI examples reproducible and safe.
- [ ] Optional dry-run, if included, passes guard/no-persistence tests and is separately documented.
- [ ] Optional report formats validated; no sensitive output.
- [ ] Upstream interoperability outcome recorded honestly.
- [ ] Changelog, support matrix, release integrity and governance available.

### Mature sustainability readiness

- [ ] Project has demonstrated independent usage beyond author's own demos.
- [ ] Stable release and schema lifecycle defined.
- [ ] Maintainer responsibilities and security support realistic.
- [ ] Funding request concerns distinct future maintenance, not duplicate paid work.
- [ ] Required funding metadata and evidence verified against programme rules.
- [ ] No invented adoption, endorsements or funding claims.

## 25. References

Primary materials for independent investigation. The funding and Kubernetes API references and existing kubeport documentation were checked while preparing this file; other links are research starting points and their latest details should be verified before implementation. External pages can change. Prefer version-pinned documentation for technical claims.

1. [Existing kubeport project source](https://github.com/vikozs/kubeport) — direct competitive overlap; inspect source/releases and maintainer roadmap.
2. [Existing kubeport website](https://kubeport.kosir.info/) — documented static checks, translation, profile and CI workflows.
3. [Existing kubeport profiles](https://github.com/vikozs/kubeport/blob/main/docs/profiles.md) — target profile model.
4. [Velero cluster migration documentation](https://velero.io/docs/main/migration-case/) — API and volume migration limitations.
5. [Kubernetes API concepts](https://kubernetes.io/docs/reference/using-api/api-concepts/) — dry-run, validation and request semantics.
6. [Kubernetes API overview](https://kubernetes.io/docs/concepts/overview/kubernetes-api/) — API discovery and versioning.
7. [Kubernetes dynamic admission control](https://kubernetes.io/docs/reference/access-authn-authz/extensible-admission-controllers/) — webhook dry-run behavior.
8. [Kubernetes RBAC](https://kubernetes.io/docs/reference/access-authn-authz/rbac/) — least-privilege permission model.
9. [Kubernetes StorageClass](https://kubernetes.io/docs/concepts/storage/storage-classes/) — defaults and storage provisioning metadata.
10. [Kubernetes Persistent Volumes](https://kubernetes.io/docs/concepts/storage/persistent-volumes/) — PVC and access mode semantics.
11. [Kubernetes Ingress](https://kubernetes.io/docs/concepts/services-networking/ingress/) — classes and controller requirements.
12. [Kubernetes Pod Security Standards](https://kubernetes.io/docs/concepts/security/pod-security-standards/) — scope of admission-related advisory rules.
13. [Gateway API conformance](https://gateway-api.sigs.k8s.io/concepts/conformance/) — controller feature support.
14. [client-go](https://github.com/kubernetes/client-go) — Go API client and compatibility information.
15. [Konveyor Crane](https://github.com/migtools/crane) — existing migration tooling.
16. [Pluto](https://github.com/FairwindsOps/pluto) — API deprecation detection.
17. [Kubeconform](https://github.com/yannh/kubeconform) — schema checking.
18. [kind](https://kind.sigs.k8s.io/) — disposable Kubernetes test clusters.
19. [K3s](https://docs.k3s.io/) — lightweight distribution and test environment.
20. [Helm template](https://helm.sh/docs/helm/helm_template/) — rendered input semantics.
21. [Kustomize](https://kubectl.docs.kubernetes.io/) — manifest generation workflows.
22. [SARIF standard](https://sarifweb.azurewebsites.net/) — machine-readable static analysis reporting.
23. [NLnet Restack](https://nlnet.nl/restack/) — strategic scope.
24. [NLnet Restack eligibility](https://nlnet.nl/restack/eligibility/) — eligibility and geographical conditions.
25. [NLnet Restack applicant guide](https://nlnet.nl/restack/guideforapplicants/) — evaluation and funding details.
26. [NLnet Restack FAQ](https://nlnet.nl/restack/faq/) — programme guidance.
27. [NLnet generative AI policy](https://nlnet.nl/foundation/policies/generativeAI/) — mandatory independent verification and compliance.
28. [FLOSS/fund FAQ](https://floss.fund/faq/) — established-project focus, funding conditions.
29. [funding.json](https://fundingjson.org/) — funding manifest standard.

---

**Next action:** Do not start by writing another linter or registering the name of an existing project. Independently reproduce the competitive gap, contact the existing maintainers, and choose the smallest contribution or complementary tool that users actually need. Only then commit to implementation or independently prepare a compliant funding proposal.
