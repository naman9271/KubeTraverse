# Dry run

`validate` is optional. It sends each object to a real API server with `dryRun=All`, so admission runs and nothing is stored. Use it on a disposable or test cluster.

```bash
kubetraverse validate --server-dry-run --context kind-test --confirm-context kind-test \
  --namespace demo --input rendered.yaml --profile-id target --output json --out validation.json
kubetraverse assess --input rendered.yaml --target target.json --validation validation.json
```

The second command adds the outcome to the report as `KT-ADM-002`, and changed fields as `KT-ADM-003`.

## Safeguards

- Three things must agree: `--server-dry-run`, `--context`, and the same name in `--confirm-context`.
- The namespace must exist. It is never created. If it cannot be confirmed, nothing is sent.
- Only these kinds are sent: Deployment, StatefulSet, DaemonSet, Job, CronJob, Service and ConfigMap. Everything else is listed as skipped.
- The transport accepts a `POST` only if it creates one of these kinds in an approved namespace with exactly `dryRun=All`. There is no code path that patches, updates or deletes.
- A request is sent once. It is never retried or changed after an error.
- The content of ConfigMaps is removed first, and so is the `kubectl.kubernetes.io/last-applied-configuration` annotation, which holds a full copy of an earlier manifest.

Environment variables and arguments in Pod templates are sent, because the API server cannot evaluate the object without them. Other annotations are sent as well. The report contains only field paths and never values or server messages.

## Outcomes

| Outcome | Meaning | Exit code |
|---|---|---|
| `accepted` | The API server would have created the object | 0 |
| `denied` | Validation, a policy, a quota or a webhook refused it | 1 |
| `conflict` | An object with this name exists, so a create cannot be evaluated | 3 |
| `unauthorized` | The credential may not create this kind | 3 |
| `unsupported` | A webhook does not support dry run | 3 |
| `error` | Connection problem, unavailable webhook or server error | 3 |
| `skipped` | The object was not sent, and the reason is given | |

If nothing could be sent, the exit code is 3.

## Changed fields

The answer is compared with the object that was sent. Fields that Kubernetes fills in itself are marked `api-default`, and everything else is `unattributed`. A live test sends manifests with many explicit zero and empty values to check this list.

The comparison works on field paths. A webhook that sets a field which also has a default, such as `replicas`, cannot be told apart from the default. Resource requests count as a default only if they equal the limit, because that is what Kubernetes fills in. If the answer cannot be read, the report says so with `mutationsUnknown`, and `KT-ADM-003` is unknown.

## What it cannot show

- **Pods are not checked.** The Deployment is evaluated, but its Pods are created later and pass admission separately. Pod Security rejects Pods and not Deployments, so a Deployment can be accepted here and still never start. `KT-ADM-001` checks this statically.
- **References are not checked.** Nothing is stored, so a missing ServiceAccount or claim does not cause an error. The report lists the references that were not confirmed.
- **Webhooks still run.** Kubernetes requires them to declare that they have no side effects during a dry run, but it cannot verify that.
- **The result belongs to one moment and one credential.**
