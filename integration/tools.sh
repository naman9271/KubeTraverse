#!/usr/bin/env bash
set -euo pipefail

[ $# -eq 1 ] || { echo "usage: integration/tools.sh DIRECTORY" >&2; exit 2; }
mkdir -p "$1"
out=$(cd "$1" && pwd)

fetch() {
  curl --fail --silent --show-error --location --proto '=https' --output "$out/$1" "$2"
  echo "$3  $out/$1" | sha256sum --check --quiet
}

fetch kind https://github.com/kubernetes-sigs/kind/releases/download/v0.33.0/kind-linux-amd64 aee6151561422756b764a4ae28e7f44cda5af5a9eead3cc9985112b1de8d8e0d
fetch kubectl https://dl.k8s.io/release/v1.38.0/bin/linux/amd64/kubectl 1926169e7cc6b4db41157ea544fb523ef2bf610602d2685839e5628fea9c6cdd
fetch k3d https://github.com/k3d-io/k3d/releases/download/v5.9.0/k3d-linux-amd64 06d8f25bc3a971c4eb29e0ff08429b180402db0f4dec838c9eac427e296800a0
fetch helm.tar.gz https://get.helm.sh/helm-v4.3.3-linux-amd64.tar.gz 6cdf79e68da335e67f615c89c9ff090ff4733dbfef5ee8fd5f93ffbdd7460656
fetch kustomize.tar.gz https://github.com/kubernetes-sigs/kustomize/releases/download/kustomize%2Fv5.8.3/kustomize_v5.8.3_linux_amd64.tar.gz cb9e31198d3f63b44848bd0afc4c8efc56e6cfef9c93a4a39a211940e6decd61
tar -xzf "$out/helm.tar.gz" -C "$out" --strip-components=1 linux-amd64/helm
tar -xzf "$out/kustomize.tar.gz" -C "$out" kustomize
chmod +x "$out/kind" "$out/kubectl" "$out/k3d"
