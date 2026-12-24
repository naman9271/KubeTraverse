#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
tool=${KUBETRAVERSE:-}
if [ -z "$tool" ]; then
  mkdir -p bin
  go build -o bin/kubetraverse ./cmd/kubetraverse
  tool=bin/kubetraverse
fi

show() {
  printf '\n$ kubetraverse %s\n\n' "$*"
  local status=0
  "$tool" "$@" || status=$?
  printf '\nexit code %s\n' "$status"
  [ "$status" -le 1 ] || exit "$status"
}

show assess --input testdata/fixtures/ingress/manifests --target testdata/profiles/kind-1.37.json --target testdata/profiles/k3s-1.37.json
show assess --input testdata/fixtures/stateful/manifests --source profiles/examples/cloud.json --target profiles/examples/edge.json
show assess --input testdata/fixtures/partial-access/manifests --target testdata/profiles/kind-1.37-forbidden.json
show compare --before testdata/profiles/kind-1.37.json --after testdata/profiles/k3s-1.37.json
