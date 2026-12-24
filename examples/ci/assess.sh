#!/usr/bin/env bash
set -euo pipefail

: "${KUBETRAVERSE:=kubetraverse}" "${RENDERED:?path to rendered manifests}" "${TARGET:?path to a reviewed profile}"
report=${REPORT:-portability.json}
status=0
"$KUBETRAVERSE" assess --input "$RENDERED" --target "$TARGET" --namespace "${NAMESPACE:-default}" \
  --fail-on blocker --unknown-policy "${UNKNOWN_POLICY:-report}" --output json --out "$report" || status=$?
case $status in
  0) echo "policy passed, see $report" ;;
  1) echo "policy failed, see $report" >&2 ;;
  2) echo "the input, the profile or an argument is invalid" >&2 ;;
  *) echo "the assessment could not be completed" >&2 ;;
esac
exit "$status"
