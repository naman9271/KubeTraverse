# Commands beyond assess

[The quickstart](quickstart.md) covers `snapshot`, `assess`, `compare` and `diff`. This page covers the rest. All of them work offline, except where it says otherwise, and all of them can write JSON that follows a [published schema](schemas.md).

| Question | Command |
|---|---|
| Did this change add a new portability problem? | [`drift`](#drift), [`monitor`](#monitor) |
| What would happen if I changed the manifests or the target? | [`simulate`](#simulate) |
| Which fix is mechanical? | [`remediate`](#remediate) |
| How does one application do on ten clusters? | [`matrix`](#matrix) |
| What breaks without this StorageClass? | [`impact`, `graph`](#impact-and-graph) |
| In which order do we prepare a move? | [`plan`](#plan) |
| Can I prove later what was checked? | [`passport`](#passport) |
| Do the images exist, and does it really start? | [`images`](#images), [`sandbox test`](#sandbox) |
| Can we add our own rules? | [`scan`, `rules`](#your-own-rules) |

## Drift

```bash
kubetraverse drift --base main --head HEAD --input deploy --target target.json
kubetraverse drift --base-input old.yaml --head-input new.yaml --target target.json
kubetraverse drift --input deploy --base-target last-month.json --head-target today.json
```

Only new confirmed problems fail the run, so an old blocker does not stop every later change. Add `--also-policy` to fail on old ones too. When a finding disappears because evidence is missing, it is reported as lost evidence and not as resolved.

Git is asked for stored files only. Nothing is checked out and no remote is contacted, so fetch both revisions first.

## Monitor

```bash
kubetraverse monitor --input deploy --context staging --state portability-state.json
```

`monitor` assesses again only if the manifests, the target, the rules or the settings changed since the last run. It needs nothing but the state file, so a scheduled CI job or cron can run it. `--interval 1h` repeats it on your own machine. With `--context` it reads the cluster like `snapshot`; with `--target` it stays offline.

## Simulate

```bash
kubetraverse simulate --input rendered.yaml --target target.json --patch examples/changes/storage-class.yaml
```

A change set patches copies of the manifests, or states what the target would offer after a change. The report lists what each change solves, what stays and what gets worse. A simulated capability is an assumption, and the report says so. Nothing is written back.

## Remediate

```bash
kubetraverse assess --input rendered.yaml --target target.json --output json --out report.json
kubetraverse remediate --report report.json --input rendered.yaml --target target.json
```

It suggests a change only where a safe mechanical one is known: class names, moved API versions, provider annotations that the target ignores, renamed node labels, and Pod Security settings that nothing in the manifest contradicts. Everything else is listed with the reason why a person has to decide. With `--input` and `--target` each suggestion is also simulated, and one that does not help is dropped.

| `--format` | Use |
|---|---|
| `text`, `json` | Read the reasons, preconditions and side effects |
| `patch` | JSON Patch for each object |
| `kustomize` | An overlay that expects your manifests in `../base` |
| `changes` | A change set for `simulate` |
| `velero` | The ConfigMap with which [Velero changes StorageClasses during a restore](https://velero.io/docs/main/restore-reference/#changing-pvpvc-storage-classes) |

`--map-storage-class gp2=standard` and `--map-ingress-class` choose the replacement yourself. Nothing is ever applied.

## Matrix

```bash
kubetraverse matrix ./manifests --targets ./profiles
kubetraverse matrix rendered.yaml --context staging-a --context staging-b --output html --out matrix.html
```

A target that cannot be read is shown as not assessed and does not change the results of the others. The exit code is then 3, or 1 if another target already failed the policy. "No known blocker" is not a promise that the application runs.

## Impact and graph

```bash
kubetraverse impact --input rendered.yaml --dependency storageclass/gp2
kubetraverse impact --input rendered.yaml --target target.json
kubetraverse graph --input rendered.yaml --format dot | dot -Tsvg > graph.svg
```

Without `--dependency`, external dependencies are ranked by the number of workloads that need them. Optional and inferred paths are kept apart from confirmed ones.

## Plan

```bash
kubetraverse plan --input rendered.yaml --profiles ./profiles --source eks --target selfhosted
```

`--source` and `--target` are profile names, so take a snapshot of both clusters first. The plan orders the open work: what to find out, what to install, what to change, which data to copy and what to check afterwards. Tasks in the same step do not depend on each other. No tool is started.

## Passport

```bash
kubetraverse passport create --input rendered.yaml --target target.json --subject shop --out passport.json
cosign sign-blob passport.json --bundle passport.sigstore.json
kubetraverse passport verify passport.json --input rendered.yaml --target target.json
```

A passport holds one report together with the digests of the manifests and profiles, the rule versions and the policy. `verify` checks that these agree, and with the original files it repeats the assessment. The digest only finds accidental edits. To prove who made the file, sign it: `verify` checks a plain ECDSA P-256 signature with `--signature` and `--public-key`, as `openssl dgst -sha256 -sign` writes it, and `cosign verify-blob` checks a Sigstore bundle. `passport inspect` shows what a passport contains, and `passport diff --before old.json --after new.json` shows what changed between two of them.

A passport describes one application against the listed evidence. It does not certify anything about other clusters or later versions.

## Images

This command contacts registries.

```bash
kubetraverse images --input rendered.yaml --allow-registry docker.io --out images.json
kubetraverse assess --input rendered.yaml --target target.json --evidence images.json
```

Only the hosts you name are asked, anonymously and over HTTPS. Private addresses are refused. No layer is downloaded. Some registries redirect to another host, and the result then names the host to allow. The answer is valid for your machine, not for the nodes of the target.

## Sandbox

This command starts containers on your machine. It needs kind and Docker.

```bash
kubetraverse sandbox test ./manifests --create-cluster --allow-image nginx:1.29
```

It creates a cluster with a random name, deploys the manifests, compares the outcome with the prediction, and removes the cluster again, also after an error or Ctrl-C. Only images that you name can run, plus the Kubernetes test images. Privileged Pods, host access, Secrets and custom kinds are never sent. `--fixtures` installs StorageClasses, CRDs and similar objects first. `--evidence-out` writes the result for `assess --evidence`.

The sandbox is not your target and does not imitate a cloud provider.

## Evidence from other tools

`assess --evidence FILE` imports results of your own tests. Each file names the producer, its version, the scope and the digest of every object that was tested, so a result for other content does not count. The format is [external-evidence](../schemas/v0.1/external-evidence.schema.json).

## Your own rules

```bash
kubetraverse rules validate examples/rules
kubetraverse scan ./manifests --rules examples/rules
kubetraverse assess --input rendered.yaml --target target.json --rules examples/rules
```

A rule pack is a YAML file with conditions on fields and required capabilities. [`examples/rules`](../examples/rules/organisation.yaml) has two rules. Packs cannot run code, read files or replace a built-in rule. `scan` works without a target: it evaluates the pack and lists dependencies on one cloud provider.

## HTML reports and badges

`--output html` writes one file without scripts or external resources. `assess`, `matrix` and `drift` support it.

```bash
kubetraverse badge --report report.json --out portability.svg
```

A badge names its target and the date of the evidence. There is no general score.
