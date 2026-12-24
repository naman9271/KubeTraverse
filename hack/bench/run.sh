#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
mkdir -p bin
CGO_ENABLED=0 go build -trimpath -o bin/kubetraverse ./cmd/kubetraverse
go run ./hack/bench -runs "${RUNS:-9}" >docs/benchmarks/results.json
{
  echo "objects peak-rss-kib wall-seconds"
  for size in 100 1000 10000; do
    go run ./hack/bench -generate "$size" >bin/bench.yaml
    for _ in $(seq "${RUNS:-9}"); do
      { /usr/bin/time -f "$size %M %e" bin/kubetraverse assess --input bin/bench.yaml --namespace demo \
        --target testdata/profiles/k3s-1.37.json --output json --out bin/bench.json --fail-on never; } 2>&1
    done
  done
} >docs/benchmarks/memory.txt
