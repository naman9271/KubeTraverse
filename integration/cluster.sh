#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "usage: integration/cluster.sh up|down|test kind|k3s|k0s" >&2
  exit 2
}

[ $# -eq 2 ] || usage
action=$1
target=$2
name=kubetraverse-it
root=$(cd "$(dirname "$0")/.." && pwd)
state=${KUBETRAVERSE_IT_DIR:-$root/integration/.state}
kubeconfig=$state/$target.kubeconfig
kind_image=${KUBETRAVERSE_IT_KIND_IMAGE:-kindest/node:v1.37.0@sha256:a1ed56cfb0e7b93589bdf97c8cd566405a265939e3620fc4f5de89adff580ae5}
k0s_image=${KUBETRAVERSE_IT_K0S_IMAGE:-k0sproject/k0s:v1.34.2-k0s.0@sha256:4b96011b38a8d1bd729dee01bb144b18cf0544487578dd1a958dc68d90b29619}
k3s_image=${KUBETRAVERSE_IT_K3S_IMAGE:-rancher/k3s:v1.37.4-k3s1}

case $target in
  kind) context=kind-$name ;;
  k3s) context=k3d-$name ;;
  k0s) context=k0s-$name ;;
  *) usage ;;
esac

admin() {
  kubectl --kubeconfig "$kubeconfig" --context "$context" "$@"
}

exists() {
  case $target in
    kind) kind get clusters 2>/dev/null | grep -x "$name" >/dev/null ;;
    k3s) k3d cluster list --no-headers 2>/dev/null | awk '{print $1}' | grep -x "$name" >/dev/null ;;
    k0s) docker container inspect "$name-k0s" >/dev/null 2>&1 ;;
  esac
}

token_config() {
  local account=$1 out=$state/$target-$2.kubeconfig server ca token
  server=$(admin config view --raw --minify -o jsonpath='{.clusters[0].cluster.server}')
  ca=$(admin config view --raw --minify -o jsonpath='{.clusters[0].cluster.certificate-authority-data}')
  token=$(admin -n kubetraverse create token "$account" --duration=2h)
  (
    umask 077
    printf '{"apiVersion":"v1","kind":"Config","clusters":[{"name":"c","cluster":{"server":"%s","certificate-authority-data":"%s"}}],"users":[{"name":"u","user":{"token":"%s"}}],"contexts":[{"name":"%s","context":{"cluster":"c","user":"u"}}]}\n' \
      "$server" "$ca" "$token" "$context" >"$out"
  )
}

up() {
  if exists; then
    echo "the $target cluster $name already exists; run down first" >&2
    exit 1
  fi
  mkdir -p "$state"
  chmod 700 "$state"
  case $target in
    kind) kind create cluster --name "$name" --image "$kind_image" --kubeconfig "$kubeconfig" --wait 120s ;;
    k3s)
      k3d cluster create "$name" --image "$k3s_image" --no-lb --wait --timeout 180s \
        --kubeconfig-update-default=false --kubeconfig-switch-context=false
      (umask 077 && k3d kubeconfig get "$name" >"$kubeconfig")
      ;;
    k0s)
      docker run --detach --name "$name-k0s" --hostname "$name" --privileged --cgroupns=host \
        --volume /sys/fs/cgroup:/sys/fs/cgroup:rw --volume /var/lib/k0s --publish 127.0.0.1::6443 \
        "$k0s_image" k0s controller --enable-worker --no-taints '--kubelet-extra-args=--eviction-hard=nodefs.available<1%,imagefs.available<1%' >/dev/null
      for _ in $(seq 90); do
        docker exec "$name-k0s" k0s kubectl get node "$name" >/dev/null 2>&1 && break
        sleep 2
      done
      (umask 077 && docker exec "$name-k0s" k0s kubeconfig admin 2>/dev/null |
        sed "s#server: .*#server: https://$(docker port "$name-k0s" 6443/tcp)#" >"$kubeconfig")
      kubectl --kubeconfig "$kubeconfig" config rename-context "$(kubectl --kubeconfig "$kubeconfig" config current-context)" "$context" >/dev/null
      ;;
  esac
  admin wait --for=condition=Ready nodes --all --timeout=180s
  admin wait --for=condition=Available apiservices --all --timeout=180s
  if [ "$target" = k0s ]; then
    admin -n kube-system wait --for=condition=Available deployment --all --timeout=180s
  fi
  if [ "$target" = k3s ]; then
    for _ in $(seq 90); do
      admin get ingressclass traefik >/dev/null 2>&1 && break
      sleep 2
    done
    admin get ingressclass traefik
    for _ in $(seq 90); do
      admin -n kube-system get deployment traefik >/dev/null 2>&1 && break
      sleep 2
    done
    admin -n kube-system wait --for=condition=Available deployment/traefik --timeout=180s
    for _ in $(seq 90); do
      admin get --raw /apis/metrics.k8s.io/v1beta1 >/dev/null 2>&1 && break
      sleep 2
    done
    admin wait --for=condition=Available apiservices --all --timeout=180s
  fi
  admin create namespace demo
  admin label namespace demo pod-security.kubernetes.io/enforce=restricted pod-security.kubernetes.io/enforce-version=v1.37
  admin create namespace kubetraverse
  admin apply -f "$root/examples/rbac/snapshot.yaml" -f "$root/examples/rbac/snapshot-namespace.yaml" -f "$root/examples/rbac/snapshot-nodes.yaml" -f "$root/examples/rbac/snapshot-controllers.yaml" -f "$root/examples/rbac/dry-run.yaml"
  admin -n kubetraverse create serviceaccount kubetraverse-none
  admin apply -f "$root/integration/manifests/admission-policy.yaml"
  token_config kubetraverse-snapshot snapshot
  token_config kubetraverse-dry-run dry-run
  token_config kubetraverse-none none
}

down() {
  case $target in
    kind) kind delete cluster --name "$name" --kubeconfig "$kubeconfig" ;;
    k3s) k3d cluster delete "$name" ;;
    k0s) docker rm --force --volumes "$name-k0s" >/dev/null ;;
  esac
  rm -f "${state:?}/${target:?}.kubeconfig" "${state:?}/${target:?}-snapshot.kubeconfig" "${state:?}/${target:?}-dry-run.kubeconfig" "${state:?}/${target:?}-none.kubeconfig"
}

run_tests() {
  exists || { echo "the $target cluster $name does not exist; run up first" >&2; exit 1; }
  KUBETRAVERSE_IT_STATE=$state KUBETRAVERSE_IT_TARGET=$target go test -count=1 -v "$root/integration/..."
}

case $action in
  up) up ;;
  down) down ;;
  test) run_tests ;;
  *) usage ;;
esac
