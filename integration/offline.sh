#!/usr/bin/env bash
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
work=$(mktemp -d)
trap 'rm -f "${work:?}/kubetraverse" "${work:?}/trace" "${work:?}/kubeconfig"; rmdir "${work:?}"' EXIT

command -v strace >/dev/null || { echo "strace is required" >&2; exit 2; }
(cd "$root" && CGO_ENABLED=0 go build -o "$work/kubetraverse" ./cmd/kubetraverse)

check() {
  local label=$1 status=0
  shift
  strace -f -qq -e trace=network,execve -o "$work/trace" "$work/kubetraverse" "$@" >/dev/null 2>&1 || status=$?
  if [ "$status" -gt 1 ]; then
    echo "$label: exit $status" >&2
    exit 1
  fi
  if grep -E 'socket\(|connect\(|sendto\(|bind\(' "$work/trace"; then
    echo "$label: network system calls were made" >&2
    exit 1
  fi
  if [ "$(grep -c 'execve(' "$work/trace")" -ne 1 ]; then
    echo "$label: another program was started" >&2
    exit 1
  fi
  echo "$label: exit $status, no network system calls, no child processes"
}

cd "$root"
export KUBECONFIG=/nonexistent/config HTTPS_PROXY=http://127.0.0.1:1
for fixture in stateless stateful ingress custom-controller identity restricted-namespace partial-access; do
  for format in text json sarif markdown; do
    check "assess $fixture $format" assess --input "testdata/fixtures/$fixture/manifests" --target testdata/profiles/kind-1.37.json --target testdata/profiles/k3s-1.37.json --output "$format"
  done
done
check "compare" compare --before testdata/profiles/kind-1.37.json --after testdata/profiles/k3s-1.37.json
check "profile validate" profile validate profiles/examples/edge.json
check "rules list" rules list

printf '%s' '{"apiVersion":"v1","kind":"Config","clusters":[{"name":"c","cluster":{"server":"http://127.0.0.1:1"}}],"users":[{"name":"u","user":{}}],"contexts":[{"name":"c","context":{"cluster":"c","user":"u"}}]}' >"$work/kubeconfig"
strace -f -qq -e trace=network -o "$work/trace" "$work/kubetraverse" snapshot --context c --kubeconfig "$work/kubeconfig" --timeout 5s >/dev/null 2>&1 || true
grep -q 'connect(' "$work/trace" || { echo "control: the trap did not notice a live command" >&2; exit 1; }
echo "control: the trap notices the network calls of snapshot"
