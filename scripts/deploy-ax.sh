#!/usr/bin/env bash
# ==============================================================================
# scripts/deploy-ax.sh
#
# Installs official google/ax v0.4.0 onto the agent-poc Minikube cluster
# (ax-system: ax-server + ax-postgres) and provisions the low-pressure
# Substrate WorkerPool (manifests/workerpool.yaml).
# ==============================================================================
set -euo pipefail

CTX="agent-poc"
AX_BIN="${PWD}/bin/ax"

log() { printf "\n\033[1;34m[ax]\033[0m %s\n" "$*"; }

kubectl config use-context "${CTX}" >/dev/null

log "Installing google/ax v0.4.0 onto context '${CTX}'..."
"${AX_BIN}" install --context "${CTX}"

log "Waiting for ax-system pods (ax-postgres, ax-server)..."
kubectl --context="${CTX}" wait --for=condition=Ready pod --all -n ax-system --timeout=180s

log "Applying low-pressure Substrate WorkerPool (manifests/workerpool.yaml)..."
kubectl --context="${CTX}" apply -f manifests/workerpool.yaml

log "Waiting for WorkerPool ateworker pod(s) to become Ready..."
for _ in $(seq 1 45); do
  kubectl --context="${CTX}" get pod -l ate.dev/workerpool=ax-pool -n default -o name 2>/dev/null | grep -q . && break
  kubectl --context="${CTX}" get pod -n default -o name 2>/dev/null | grep -q "ax-pool" && break
  sleep 2
done
kubectl --context="${CTX}" wait --for=condition=Ready pod --all -n default --timeout=180s

log "AX v0.4.0 and WorkerPool 'ax-pool' are ready."
