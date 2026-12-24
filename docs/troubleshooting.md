# Troubleshooting

Add `--verbose` for more detail on standard error. It never prints values from manifests or messages from the server.

## Snapshot

| Message | Cause and fix |
|---|---|
| `--context is required` | Name the context. `kubectl config get-contexts` lists them |
| `the requested context does not exist in the kubeconfig` | Check the spelling, or pass the right file with `--kubeconfig` |
| `the context disables TLS verification` | Add the CA certificate to the kubeconfig. For a throwaway cluster you can pass `--allow-insecure-tls` |
| `the credentials were rejected` | The token or certificate has expired. Sign in again |
| `TLS verification failed` | The CA in the kubeconfig does not match the server |
| `warning: storageClasses is forbidden` | The credential may not list this kind. Apply the [role](permissions.md) |
| `warning: apiDiscovery is partial` | An aggregated API, often metrics, did not answer. Check `kubectl get apiservices` and try again |
| `warning: ... is unavailable` | The request failed or timed out. Raise `--request-timeout` and `--timeout`, or try again |

`snapshot` still writes the profile when a section is incomplete. It returns exit code 3 only if you listed that section with `--require`, or if the API server could not be used at all.

## Assessment

| Message | Cause and fix |
|---|---|
| `duplicate mapping key` | The YAML file has the same key twice, and `kubectl` would silently use one of them. Remove the wrong one |
| `alias expansion exceeds the limit`, `nesting exceeds the limit` | The input is larger than the [limits](limitations.md#input-limits). Raise them in the configuration if you trust the file |
| `the profile content does not match its recorded digest` | Someone edited the profile. Review the change and run `kubetraverse profile seal`. For facts from an operator, use a declaration instead |
| `schemaVersion "..." is not supported` | Another version of the tool wrote the file. Collect it again |
| `the target profile was collected in the future` or stale evidence | The clocks differ, or the profile is older than `--max-evidence-age` |

### Everything is unknown

Look at the `gap` line. It names the section and its coverage. Usually the profile was taken without the role, or without `--namespace` for Pod Security.

### A resource is reported as missing, but it exists

1. Check the collection date and the profile name in the report header.
2. Take a new snapshot. If the resource is still missing, look at the coverage: only `complete` and `not_served` can lead to a missing result.
3. If the coverage is `complete` and the resource exists, this is a bug. Please report it.

### An object that is installed separately is reported as unknown

KubeTraverse does not read workloads, ServiceAccounts, Services or Secrets from the target. Include the object in the input, or [declare it](quickstart.md#answer-an-unknown).

### A finding is correct but accepted

Use a [suppression](ci.md#configuration-file) with a reason and an expiry date. The finding stays in the report.

## Dry run

| Message | Cause and fix |
|---|---|
| Outcome `conflict` | An object with this name exists. Use an empty namespace |
| Outcome `unauthorized` | The credential may not create this kind |
| `no object was eligible for a dry run` | The input contains only kinds that are never sent, or objects outside the chosen namespaces |

[Dry run](validation.md) explains the outcomes.

## Exit code 4

This is a bug. Please [open an issue](https://github.com/naman9271/KubeTraverse/issues) with the command, `kubetraverse version` and a small manifest without private data.
