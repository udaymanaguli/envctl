#!/usr/bin/env bash
# Creates a kind cluster with Calico, builds and loads the controller image, and installs the chart.
# Optional extras: WITH_ARGO=1 installs Argo CD, WITH_MONITORING=1 installs kube-prometheus-stack.
set -euo pipefail

IMG="${IMG:-ghcr.io/udaymanaguli/envctl:dev}"
CALICO_VERSION="${CALICO_VERSION:-v3.28.0}"
cd "$(dirname "$0")/.."

if ! kind get clusters | grep -qx envctl; then
  kind create cluster --config hack/kind-config.yaml
fi

# Always operate on the demo cluster, including when it already exists.
kubectl() { command kubectl --context kind-envctl "$@"; }

echo "==> Installing Calico ${CALICO_VERSION}"
kubectl apply -f "https://raw.githubusercontent.com/projectcalico/calico/${CALICO_VERSION}/manifests/calico.yaml"
kubectl -n kube-system rollout status daemonset/calico-node --timeout=300s
kubectl wait --for=condition=Ready nodes --all --timeout=300s

if [[ "${WITH_ARGO:-0}" == "1" ]]; then
  echo "==> Installing Argo CD"
  kubectl create namespace argocd --dry-run=client -o yaml | kubectl apply -f -
  kubectl apply -n argocd --server-side -f https://raw.githubusercontent.com/argoproj/argo-cd/stable/manifests/install.yaml
  kubectl -n argocd rollout status deployment/argocd-server --timeout=300s
fi

HELM_EXTRA=()
if [[ "${WITH_MONITORING:-0}" == "1" ]]; then
  echo "==> Installing kube-prometheus-stack"
  helm repo add prometheus-community https://prometheus-community.github.io/helm-charts >/dev/null
  helm repo update >/dev/null
  helm --kube-context kind-envctl upgrade --install kube-prometheus-stack prometheus-community/kube-prometheus-stack \
    --namespace monitoring --create-namespace --wait
  HELM_EXTRA+=(--set serviceMonitor.enabled=true --set prometheusRule.enabled=true
               --set serviceMonitor.labels.release=kube-prometheus-stack
               --set prometheusRule.labels.release=kube-prometheus-stack)
fi

echo "==> Building and loading ${IMG}"
docker build -t "${IMG}" .
kind load docker-image "${IMG}" --name envctl

echo "==> Installing envctl chart"
REPO="${IMG%:*}"
TAG="${IMG##*:}"
helm --kube-context kind-envctl upgrade --install envctl charts/envctl \
  --namespace envctl-system --create-namespace \
  --set image.repository="${REPO}" --set image.tag="${TAG}" --set image.pullPolicy=Never \
  "${HELM_EXTRA[@]}" --wait

echo "==> Done. Try: go run ./cmd/envctl create --name demo --ttl 30m"
