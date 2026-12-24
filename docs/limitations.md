# Limitations

A report describes the manifests and the evidence you supplied. It is not a certificate that a workload will run.

## Not checked

- **Controllers.** An IngressClass, a StorageClass or a custom resource definition can exist while its controller is missing or broken.
- **Data.** Volume contents, backups and restores are out of scope. The same provisioner on both sides does not move any data.
- **Admission on the target.** Webhooks, admission policies, LimitRanges, OpenShift SCCs and cluster-wide Pod Security defaults are not collected. The optional [dry run](validation.md) covers part of this.
- **Capacity.** Free resources, taints, quota usage and scheduling are not evaluated.
- **Network behaviour.** DNS, NetworkPolicy enforcement, certificates, address allocation and optional Gateway API features are not tested.
- **Images.** Registries, pull credentials and image architectures are not inspected.
- **Cloud permissions.** An identity annotation is detected, but IAM policies and trust settings are not.
- **External services.** Databases, object stores and secret managers that appear only as host names or environment variables are not found.
- **Existing objects.** A snapshot does not list workloads, claims, volumes, ServiceAccounts or Services on the target. Include them in the input or declare them.

## Known weak spots

- **The input digest does not cover sanitised values.** Secret data, ConfigMap values, literal environment values, commands and arguments are removed when the file is read. Changing only these does not change the digest.
- **Provider annotations come from a list.** Unlisted prefixes are not detected.
- **API lifecycles are those of upstream Kubernetes.** A distribution can keep or drop a version on its own schedule.
- **Service selectors are heuristics.** Pods outside the input can match them too. The dependency list holds at most 20,000 selector matches, and the report says when it was cut.
- **Quota scopes are not matched.** If only a quota with scopes would reject a Pod, the result is unknown.
- **DeviceClasses are not collected.** From Kubernetes 1.36 they can provide a device resource that no node advertises. The result is then unknown.
- **Controllers are recognised by name.** A second ingress-nginx instance or a managed offering can use its own controller name. Whether it reads the annotations of the known integration is then unknown.
- **Gateway listeners are compared in part.** Name, port, route kind and namespace are checked. Hostnames and certificates are not.
- **Old class APIs are not read.** On a cluster that serves IngressClass or RuntimeClass only as `v1beta1`, that section is `unavailable`.
- **Templates are not rendered.** Helm hooks are treated as ordinary objects because rendered output does not separate them reliably.
- **Generated objects are invisible.** Anything an operator creates later from a custom resource is not assessed.
- **A profile ages from the moment it is taken.** Use `--max-evidence-age` and collect it again after cluster changes.
- **Profiles are not signed.** The digest detects accidental edits only.

## Input limits

The input is untrusted, so it is bounded. A limit that is exceeded ends the run with exit code 2, never with a partial report.

| Limit | Default | Configuration key |
|---|---|---|
| Size of one file | 10 MiB | `maxFileBytes` |
| Size of all files | 100 MiB | `maxTotalBytes` |
| Files | 10,000 | `maxFiles` |
| Objects | 10,000 | `maxObjects` |
| Nesting | 64 levels | `maxDepth` |
| YAML aliases | 1,000 | `maxAliases` |
| Parsed nodes | 2,000,000 | `maxNodes` |

You can change them under `limits` in the [configuration file](ci.md#configuration-file). Symbolic links in an input directory are skipped.

A snapshot reads at most 10,000 items or 40 pages for each kind. Beyond that the section is `partial`.

## Project status

This is an experimental version with one author. Independent users have not confirmed the rules, and the schemas can change before 1.0. [Compatibility](compatibility.md) lists the few versions that were tested.
