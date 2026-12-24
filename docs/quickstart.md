# Quickstart

This page takes you from a rendered manifest to a report. The first part needs no cluster.

## Offline sample

Build the command and assess a fixture against a recorded K3s profile:

```bash
make build
export PATH="$PWD/bin:$PATH"
kubetraverse assess --input testdata/fixtures/stateful/manifests --target testdata/profiles/k3s-1.37.json
```

The StatefulSet asks for the StorageClass `gp3`, which K3s does not have. The report has one blocker and the exit code is 1.

Read an entry like this:

| Line | Meaning |
|---|---|
| `BLOCKER KT-STOR-001 StorageClass/gp3` | Severity, rule, and the missing thing. `kubetraverse rules explain KT-STOR-001` describes the rule |
| `at` | File, line and field |
| `path` | How the workload depends on it |
| `gap` | The evidence that is missing. Only unknown results have it |
| `next` | What to do or check |
| `also` | Other rules that failed for the same reason. They are not counted as separate blockers |

`--verbose` adds the evidence, limits and passed checks.

## Your own cluster

1. Create the [read-only role](permissions.md), or use a credential that may list the same resources.

2. Take a snapshot. The context is always explicit, and the current context is never used:

   ```bash
   kubetraverse snapshot --context my-cluster --namespace demo --out target.json
   ```

   Warnings name each section that could not be read. The profile records the gap, so a later assessment says `unknown` instead of guessing.

   | Option | Adds |
   |---|---|
   | `--namespace NAME` | Pod Security labels of that namespace |
   | `--include-nodes` | Operating systems, architectures, sizes, zones, taints and device resources, without node names |
   | `--include-controllers` | Whether well-known controllers, such as ingress-nginx or cert-manager, have ready replicas |
   | `--include-quotas` | ResourceQuota limits of the namespaces |
   | `--require SECTION` | Exit code 3 if that section is incomplete |

3. Read `target.json` before you share it. Class names, controller names and custom API groups can reveal what you run.

4. Render your manifests and assess them:

   ```bash
   helm template demo ./chart --namespace demo > rendered.yaml
   kubetraverse assess --input rendered.yaml --target target.json
   ```

   Objects without a namespace stay without one unless you pass `--namespace`.

## Answer an unknown

Some facts cannot be read from the API, for example whether anything implements load balancers. If you know the answer, record it with its source:

```yaml
schemaVersion: 0.1.0
kind: CapabilityDeclarations
declarations:
  - id: decl-load-balancer
    capability: loadBalancer
    available: true
    reason: A test Service received an address
    source: Platform team, ticket 1234
    declaredAt: "2026-12-20T00:00:00Z"
    expiresAt: "2027-06-20T00:00:00Z"
```

```bash
kubetraverse assess --input rendered.yaml --target target.json --declarations declarations.yaml
kubetraverse profile merge --profile target.json --declarations declarations.yaml --out target-declared.json
```

A declaration never replaces an observation. If they disagree, the result is `unknown` and both are listed.

## Compare

Several targets in one report:

```bash
kubetraverse assess --input rendered.yaml --target kind.json --target k3s.json
```

What changed between two clusters, or between two snapshots of one cluster:

```bash
kubetraverse compare --before old.json --after new.json
```

What changed between two reports:

```bash
kubetraverse assess --input rendered.yaml --target target.json --output json --out report.json
kubetraverse diff --before previous-report.json --after report.json
```

A finding counts as `resolved` only if the later report has a passing result for the same check. If the evidence disappeared, it is `evidence_lost`. With `--fail-on blocker` the command exits with 1 when the later report has new or worse confirmed blockers that are not suppressed.

## More

[The other commands](commands.md) find new problems in a pull request, calculate the effect of a change, suggest fixes, assess many clusters at once, and more.

## Exit codes

| Code | Meaning |
|---|---|
| 0 | Finished, and the policy passed. There can still be unknown results |
| 1 | Finished, and the policy failed |
| 2 | Invalid argument, input, profile or configuration |
| 3 | An operation failed: connection, permission, required evidence or deadline |
| 4 | Internal error. Please report it |

`--fail-on` selects the severity that fails the run (`blocker`, `warning` or `never`). With `--unknown-policy fail`, unknown results of warning severity or higher fail it too, and with `--mode strict` every open question does. Standard output contains only the report, and messages go to standard error.
