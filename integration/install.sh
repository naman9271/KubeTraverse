#!/usr/bin/env bash
set -euo pipefail

[ $# -eq 1 ] || { echo "usage: integration/install.sh DIST" >&2; exit 2; }
root=$(cd "$(dirname "$0")/.." && pwd)
dist=$(cd "$1" && pwd)
work=$(mktemp -d)
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
case $arch in
  x86_64) arch=amd64 ;;
  aarch64) arch=arm64 ;;
esac

archive=$(cd "$dist" && ls kubetraverse_*_"${os}_${arch}".tar.gz)
(cd "$dist" && sha256sum --check --quiet --ignore-missing checksums.txt)
grep -q "  $archive\$" "$dist/checksums.txt"
tar -xzf "$dist/$archive" -C "$work"
for file in kubetraverse LICENSE NOTICE THIRD_PARTY_LICENSES.txt README.md; do
  test -s "$work/$file"
done
cd "$work"
./kubetraverse version
status=0
./kubetraverse assess --input "$root/testdata/fixtures/stateful/manifests" --target "$root/profiles/examples/edge.json" --output json >report.json || status=$?
[ "$status" -eq 1 ]
grep -q KT-STOR-001 report.json
echo "installed from $archive in $work"
