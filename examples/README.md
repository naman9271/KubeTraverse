# Examples

Run these from the root of the repository.

| Path | What it shows |
|---|---|
| `demo/run.sh` | Four offline assessments in one command. Needs only Go, or an installed binary through `KUBETRAVERSE=/path/to/kubetraverse` |
| `helm/`, `kustomize/`, `render.sh` | Render first, then assess. Tested with Helm v4.3.3 and Kustomize v5.8.3 |
| `config/kubetraverse.yaml` | Policy, mappings, exclusions and suppressions |
| `ci/` | GitHub Actions jobs for pull requests and for a weekly check, a GitLab job, and a shell script for other systems |
| `rules/organisation.yaml` | A rule pack with two rules of one organisation |
| `changes/storage-class.yaml` | A change set for `simulate` |
| `rbac/` | The smallest roles for `snapshot` and `validate` |

`render.sh` expects a binary in `bin/`, which `make build` creates.

KubeTraverse never runs Helm or Kustomize itself. Rendering can execute plugins and fetch files, so it stays under your control:

```bash
helm template demo examples/helm/chart --namespace demo --values examples/helm/values-edge.yaml |
  kubetraverse assess --input - --namespace demo --target profiles/examples/edge.json
```

Pin the renderer version, and pass the namespace and the values explicitly. Otherwise the same chart can give another result on another machine.
