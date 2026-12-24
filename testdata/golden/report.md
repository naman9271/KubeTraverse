# Portability assessment

Policy failed: standard mode, fail on blocker, unknown results report.

- target: confirmed findings at or above blocker: 2
- restricted: confirmed findings at or above blocker: 1

This report describes the supplied manifests and evidence only. It does not certify that a workload will run, and unknown results are not successes.

| Item | Value |
|---|---|
| Tool | KubeTraverse 0.1.0-dev, ruleset 0.1.0 |
| Assessed at | 2026-12-20T12:00:00Z |
| Input | 3 objects, digest sha256:8b5fd1e280bb2b3b21164c2e5c31d8d4911f27c4db5dfb74a0a10cebcd87108b |

## Matrix

| Category | target | restricted |
|---|---|---|
| admission | 6 checks passed | 6 checks passed |
| api | 1 blocker | 1 blocker |
| dependency | 1 check passed | 1 check passed |
| evidence | 9 checks passed | 1 unknown |
| networking | 1 unknown | 1 unknown |
| storage | 1 blocker, 1 warning, 1 unknown | 3 unknown |

## Target target

Collected 2026-12-20T10:00:00Z. Coverage complete.

| Evidence section | Coverage |
|---|---|
| serverVersion | complete |
| apiDiscovery | complete |
| storageClasses | complete |
| csiDrivers | complete |
| volumeSnapshotClasses | complete |
| ingressClasses | complete |
| gatewayClasses | complete |
| runtimeClasses | complete |
| namespacePolicies | complete |
| nodePlatforms | complete |
| resourceQuotas | complete |
| admissionPolicies | complete |
| priorityClasses | complete |
| controllers | complete |

### BLOCKER: API example.test/v1/Widget

Custom kind example.test/v1/Widget is not served by the target and the supplied manifests do not define it.

- Rules: KT-API-002
- Location: stdin:20, field /apiVersion
- Confidence: high
- Evidence: ev-api, ev-manifests
- Next step: Install the operator or CustomResourceDefinition that provides this kind, then collect the evidence again.
- Affected paths:
  - Widget/w

### BLOCKER: StorageClass/gp3

StorageClass "gp3" is not present in the complete target inventory. The target offers: local-path.

- Rules: KT-STOR-001, KT-STOR-005
- Location: stdin:13, field /spec/volumeClaimTemplates/0/spec/storageClassName
- Confidence: high
- Evidence: ev-manifests, ev-storage
- Next step: Choose and validate a target class with equivalent required capabilities; plan data transfer separately.
- Limitation: Pre-created PersistentVolumes on the target that use this class name were not inspected.
- Limitation: No volume provisioning, attachment or data restore was attempted.
- Affected paths:
  - StatefulSet/demo/db -&gt; PVC template/data -&gt; StorageClass/gp3

### UNKNOWN: LoadBalancer implementation

The Service needs a load balancer, and the target implementation is unknown: no implementation evidence was supplied.

- Rules: KT-NET-003
- Location: stdin:18, field /spec/type
- Confidence: low
- Evidence: ev-manifests
- Missing evidence: loadBalancer: unknown
- Next step: Create a test Service of type LoadBalancer on a non-production target or ask its operator, then record the answer as a declaration.
- Limitation: Address allocation and reachability were not tested.
- Affected paths:
  - Service/demo/db -&gt; LoadBalancer implementation

### UNKNOWN: storage modes of StorageClass/gp3

Whether StorageClass "gp3" supports ReadWriteOnce with volume mode Filesystem is unknown; the StorageClass API does not report it.

- Rules: KT-STOR-004
- Location: stdin:13, field /spec/volumeClaimTemplates/0/spec/accessModes
- Confidence: low
- Evidence: ev-manifests
- Missing evidence: storageClass support for gp3: not declared
- Next step: Check the driver documentation and record the supported modes in a declaration.
- Affected paths:
  - StatefulSet/demo/db -&gt; PVC template/data -&gt; StorageClass/gp3

## Target restricted

Collected 2026-12-20T10:00:00Z. Coverage partial.

| Evidence section | Coverage |
|---|---|
| serverVersion | complete |
| apiDiscovery | complete |
| storageClasses | forbidden |
| csiDrivers | complete |
| volumeSnapshotClasses | complete |
| ingressClasses | complete |
| gatewayClasses | complete |
| runtimeClasses | complete |
| namespacePolicies | complete |
| nodePlatforms | complete |
| resourceQuotas | complete |
| admissionPolicies | complete |
| priorityClasses | complete |
| controllers | complete |

### BLOCKER: API example.test/v1/Widget

Custom kind example.test/v1/Widget is not served by the target and the supplied manifests do not define it.

- Rules: KT-API-002
- Location: stdin:20, field /apiVersion
- Confidence: high
- Evidence: ev-api, ev-manifests
- Next step: Install the operator or CustomResourceDefinition that provides this kind, then collect the evidence again.
- Affected paths:
  - Widget/w

### UNKNOWN: LoadBalancer implementation

The Service needs a load balancer, and the target implementation is unknown: no implementation evidence was supplied.

- Rules: KT-NET-003
- Location: stdin:18, field /spec/type
- Confidence: low
- Evidence: ev-manifests
- Missing evidence: loadBalancer: unknown
- Next step: Create a test Service of type LoadBalancer on a non-production target or ask its operator, then record the answer as a declaration.
- Limitation: Address allocation and reachability were not tested.
- Affected paths:
  - Service/demo/db -&gt; LoadBalancer implementation

### UNKNOWN: StorageClass/gp3

Whether StorageClass "gp3" exists on the target is unknown: the collector was not permitted to read this inventory.

- Rules: KT-STOR-001, KT-STOR-005
- Location: stdin:13, field /spec/volumeClaimTemplates/0/spec/storageClassName
- Confidence: low
- Evidence: ev-manifests, ev-storage
- Missing evidence: storageClasses: forbidden
- Next step: Collect the StorageClass inventory with a role that may list storageclasses.
- Limitation: No volume provisioning, attachment or data restore was attempted.
- Affected paths:
  - StatefulSet/demo/db -&gt; PVC template/data -&gt; StorageClass/gp3

### UNKNOWN: evidence section storageClasses

Coverage of storageClasses is forbidden, so results that depend on it can be unknown.

- Rules: KT-EVID-001
- Confidence: low
- Evidence: ev-storage
- Missing evidence: storageClasses: forbidden
- Next step: Collect this section again with a role that may read it.
- Affected paths:
  - CapabilityProfile/restricted

### UNKNOWN: storage modes of StorageClass/gp3

Whether StorageClass "gp3" supports ReadWriteOnce with volume mode Filesystem is unknown; the StorageClass API does not report it.

- Rules: KT-STOR-004
- Location: stdin:13, field /spec/volumeClaimTemplates/0/spec/accessModes
- Confidence: low
- Evidence: ev-manifests
- Missing evidence: storageClass support for gp3: not declared
- Next step: Check the driver documentation and record the supported modes in a declaration.
- Affected paths:
  - StatefulSet/demo/db -&gt; PVC template/data -&gt; StorageClass/gp3

## Not assessed

- Widget/w: Only the availability of this custom kind was checked. Its specification was not interpreted.

## Limitations

- Results describe the supplied manifests and evidence only. They do not certify that a workload will run.
- Unknown results are gaps in evidence and must not be read as success.
- Images were not pulled. A registry is mentioned only when it is private, declared or covered by an imported check.
- The input digest covers sanitised content. Changes to Secret data, literal environment values, commands and arguments do not alter it.
