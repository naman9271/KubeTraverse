# Continuous integration

A CI job needs the rendered manifests and a reviewed profile. It does not need a cluster credential. Take the snapshot elsewhere, on infrastructure you trust, and commit the profile.

```bash
helm template demo ./chart --namespace demo --values values.yaml > rendered.yaml
kubetraverse assess --input rendered.yaml --target profiles/target.json --namespace demo \
  --fail-on blocker --unknown-policy fail --max-evidence-age 720h --output json --out portability.json
```

[`examples/ci/github-actions.yaml`](../examples/ci/github-actions.yaml) is a full GitHub Actions job. It works once a release exists and you have filled in its checksum. [`examples/ci/assess.sh`](../examples/ci/assess.sh) does the same for any other system.

## Policy

| Setting | Effect |
|---|---|
| `--fail-on blocker` | Confirmed blockers fail the job. This is the default |
| `--fail-on warning` | Confirmed warnings fail it too |
| `--fail-on never` | Report only |
| `--unknown-policy fail` | Unknown results of warning severity or higher fail the job |
| `--max-evidence-age 720h` | Evidence older than 30 days becomes unknown |
| `--baseline report.json` | Only findings that are not in this earlier report can fail the job. The others stay in the report. A finding counts as new if it is more severe than before, if the same field now has a different problem, or if it was suppressed then and is not now |

Handle the exit codes separately: 1 means that the policy failed, while 2 and 3 mean that there is no valid result. [All exit codes](quickstart.md#exit-codes)

Start with `--fail-on never`, look at the results for a while, and tighten the policy afterwards.

## Configuration file

[`examples/config/kubetraverse.yaml`](../examples/config/kubetraverse.yaml) shows every section except `limits`. Pass it with `--config`. It is never searched for automatically, and options on the command line win.

| Section | Meaning |
|---|---|
| `storageClassMappings` | You accept that a class is replaced by another one on the target. The finding is evaluated for the new name |
| `exclusions` | Objects that are not assessed. The report lists them with the reason, and they never count as passed |
| `suppressions` | Accepted findings. They stay in the report, but do not fail the job. An expired suppression has no effect and is reported |
| `limits` | [Input limits](limitations.md#input-limits) |

Exclusions and suppressions name exactly one object. Wildcards are rejected, so that a rule cannot hide future problems.

## Formats

- `json` is the complete report, described by a [schema](schemas.md).
- `markdown` fits a job summary or a merge request comment.
- `sarif` fits code scanning. Uploading it sends file paths, object names and messages to that service.

Keep the report as an artifact rather than the rendered manifests, because these can contain Secrets.

## Verify the release

Download `checksums.txt`, its signature bundle and the archive from the release page, then check them:

```bash
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com \
  --certificate-identity-regexp '^https://github.com/naman9271/KubeTraverse/\.github/workflows/release\.yaml@refs/tags/v'
sha256sum --check --ignore-missing checksums.txt
```

Pin the version and the checksum in your job. There is no signed release yet.
