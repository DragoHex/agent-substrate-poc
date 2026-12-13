#!/usr/bin/env bash
# ==============================================================================
# scripts/deploy-ui.sh
#
# Builds & loads localhost/ax-ui:poc into Minikube (agent-poc) and deploys
# the ax-ui Deployment + NodePort Service (30881) in ax-system.
# ==============================================================================
set -euo pipefail

CTX="agent-poc"
log() { printf "\n\033[1;34m[deploy-ui]\033[0m %s\n" "$*"; }

log "Building localhost/ax-ui:poc (linux/arm64)..."
podman build --arch arm64 -t localhost/ax-ui:poc -f services/ax-ui/Containerfile .

log "Loading localhost/ax-ui:poc into Minikube '${CTX}'..."
podman save localhost/ax-ui:poc | minikube -p "${CTX}" image load -

log "Deploying ax-ui to ax-system (NodePort 30881)..."
kubectl --context="${CTX}" apply -f manifests/ax/ax-ui.yaml
kubectl --context="${CTX}" rollout status deployment/ax-ui -n ax-system --timeout=120s
log "ax-ui is ready!"
