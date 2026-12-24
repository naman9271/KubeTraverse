#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
cd "$root"
tool=${KUBETRAVERSE:-bin/kubetraverse}
target=profiles/examples/edge.json

expect() {
  local want=$1 label=$2 status=0
  "$tool" assess --input - --namespace demo --target "$target" >/dev/null 2>&1 || status=$?
  if [ "$status" -ne "$want" ]; then
    echo "$label: exit $status, expected $want" >&2
    exit 1
  fi
  echo "$label: exit $status as expected"
}

helm version --short
helm template demo examples/helm/chart --namespace demo | expect 1 "helm, default values"
helm template demo examples/helm/chart --namespace demo --values examples/helm/values-edge.yaml | expect 0 "helm, edge values"
kustomize version
kustomize build examples/kustomize/base | expect 1 "kustomize, base"
kustomize build examples/kustomize/overlays/edge | expect 0 "kustomize, edge overlay"
