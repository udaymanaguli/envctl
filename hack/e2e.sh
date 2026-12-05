#!/usr/bin/env bash
# End-to-end smoke test: create, verify, delete. Requires a cluster with envctl installed.
set -euo pipefail
cd "$(dirname "$0")/.."

KUBE_CONTEXT="${ENVCTL_E2E_CONTEXT:-kind-envctl}"
E2E_KUBECONFIG="$(mktemp)"
trap 'rm -f "$E2E_KUBECONFIG"' EXIT
kubectl --context "$KUBE_CONTEXT" config view --minify --flatten --raw > "$E2E_KUBECONFIG"
export KUBECONFIG="$E2E_KUBECONFIG"

NAME="e2e-$RANDOM"
NS="env-${NAME}"
PROBE="${NAME}-probe"

cleanup() {
  kubectl -n default delete pod "${PROBE}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
  kubectl delete devenv "${NAME}" --ignore-not-found --wait=false >/dev/null 2>&1 || true
  rm -f "$E2E_KUBECONFIG"
}
trap cleanup EXIT

echo "==> create ${NAME}"
go run ./cmd/envctl create --name "${NAME}" --owner e2e@example.com --size small --ttl 30m

echo "==> verify resources"
kubectl get namespace "${NS}" >/dev/null
kubectl -n "${NS}" get resourcequota envctl-quota >/dev/null
kubectl -n "${NS}" get limitrange envctl-defaults >/dev/null
kubectl -n "${NS}" get networkpolicy default-deny-ingress >/dev/null
kubectl -n "${NS}" get rolebinding envctl-owner-admin >/dev/null
[[ "$(kubectl get devenv "${NAME}" -o jsonpath='{.status.phase}')" == "Ready" ]]

echo "==> verify same-namespace access and cross-namespace ingress denial"
kubectl -n "${NS}" run web --image=nginx:1.27 --restart=Never --port=80 >/dev/null
kubectl -n "${NS}" wait --for=condition=Ready pod/web --timeout=120s >/dev/null
IP="$(kubectl -n "${NS}" get pod web -o jsonpath='{.status.podIP}')"
test -n "${IP}"

for namespace in "${NS}" default; do
  kubectl -n "${namespace}" run "${PROBE}" --image=busybox:1.36 --restart=Never -- sleep 300
  kubectl -n "${namespace}" wait --for=condition=Ready "pod/${PROBE}" --timeout=120s
done

# Confirm the server responds before interpreting a failed cross-namespace request.
kubectl -n "${NS}" exec "${PROBE}" -- wget -qO- -T 10 "http://${IP}" >/dev/null
# Return the remote result as text so a kubectl exec failure aborts the test.
result="$(kubectl -n default exec "${PROBE}" -- sh -c '
  if wget -qO- -T 5 "$1" >/dev/null; then
    echo reachable
  else
    echo blocked
  fi
' sh "http://${IP}")"
[[ "${result}" == blocked ]] || { echo "FAIL: expected blocked, got ${result}"; exit 1; }
echo "ok: same-namespace traffic allowed, cross-namespace traffic blocked"

echo "==> delete and wait for namespace removal"
go run ./cmd/envctl delete --name "${NAME}"
kubectl wait --for=delete "namespace/${NS}" --timeout=120s
kubectl wait --for=delete "devenv/${NAME}" --timeout=60s
echo "PASS"
