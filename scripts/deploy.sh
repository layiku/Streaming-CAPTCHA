#!/usr/bin/env bash
# deploy.sh -- Build LSDC Docker images and apply Kubernetes manifests.
#
# Usage:
#   ./scripts/deploy.sh [--registry REGISTRY] [--tag TAG]
#
# Examples:
#   ./scripts/deploy.sh                          # local build, no push
#   ./scripts/deploy.sh --tag v1.0.0             # tag images as v1.0.0
#   ./scripts/deploy.sh --registry ghcr.io/myorg --tag v1.0.0  # push to registry
#
# Prerequisites:
#   - docker (with buildx)
#   - kubectl configured to the target cluster

set -euo pipefail

REGISTRY=""
TAG="latest"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --registry) REGISTRY="$2"; shift 2 ;;
    --tag)      TAG="$2";      shift 2 ;;
    *) echo "Unknown option: $1" >&2; exit 1 ;;
  esac
done

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/.." && pwd)"

PRODUCER_IMG="lsdc-producer:${TAG}"
SERVER_IMG="lsdc-server:${TAG}"

if [[ -n "${REGISTRY}" ]]; then
  PRODUCER_IMG="${REGISTRY}/lsdc-producer:${TAG}"
  SERVER_IMG="${REGISTRY}/lsdc-server:${TAG}"
fi

# ── 1. Build images ───────────────────────────────────────────────────────────
echo "==> Building producer image: ${PRODUCER_IMG}"
docker build --target producer -t "${PRODUCER_IMG}" "${REPO_ROOT}"

echo "==> Building server image: ${SERVER_IMG}"
docker build --target server -t "${SERVER_IMG}" "${REPO_ROOT}"

# ── 2. Push images (if registry specified) ────────────────────────────────────
if [[ -n "${REGISTRY}" ]]; then
  echo "==> Pushing ${PRODUCER_IMG}"
  docker push "${PRODUCER_IMG}"

  echo "==> Pushing ${SERVER_IMG}"
  docker push "${SERVER_IMG}"
fi

# ── 3. Apply Kubernetes manifests in dependency order ─────────────────────────
K8S="${REPO_ROOT}/deploy/k8s"

echo "==> Applying namespace"
kubectl apply -f "${K8S}/namespace.yaml"

echo "==> Applying PVC"
kubectl apply -f "${K8S}/pool-pvc.yaml"

echo "==> Applying ConfigMap and Secret"
kubectl apply -f "${K8S}/configmap.yaml"
kubectl apply -f "${K8S}/secret.yaml"

echo "==> Running pool producer job"
# Delete a previous job if present (jobs are immutable once created)
kubectl delete job lsdc-producer -n lsdc --ignore-not-found=true
kubectl apply -f "${K8S}/pool-job.yaml"

echo "==> Waiting for pool job to complete (timeout 5m)..."
kubectl wait --for=condition=complete job/lsdc-producer -n lsdc --timeout=300s

echo "==> Deploying server"
kubectl apply -f "${K8S}/server-deployment.yaml"
kubectl apply -f "${K8S}/server-service.yaml"
kubectl apply -f "${K8S}/server-hpa.yaml"

echo "==> Waiting for rollout to complete..."
kubectl rollout status deployment/lsdc-server -n lsdc --timeout=120s

echo "==> Deployment complete."
kubectl get pods -n lsdc
