#!/usr/bin/env bash
# ==============================================================================
# scripts/deploy-facade.sh
#
# Builds & loads localhost/ax-facade:poc into Minikube (agent-poc),
# stores $AX_FACADE_API_KEY in ax-system/ax-facade-auth (never echoed),
# and deploys the ax-facade Deployment + NodePort Service (30880).
# ==============================================================================
set -euo pipefail

CTX="agent-poc"
log() { printf "\n\033[1;34m[deploy-facade]\033[0m %s\n" "$*"; }

# 1. Cross-compile ax-facade (linux/arm64)
log "Cross-compiling ax-facade (linux/arm64)..."
mkdir -p services/ax-facade/.bin
(
  cd services/ax-facade
  GOPROXY=https://proxy.golang.org,direct go mod tidy
  CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o .bin/ax-facade .
)

# 2. Build & load ARM64 image
log "Building localhost/ax-facade:poc..."
podman build --arch arm64 -t localhost/ax-facade:poc -f services/ax-facade/Containerfile .

log "Loading localhost/ax-facade:poc into Minikube '${CTX}'..."
podman save localhost/ax-facade:poc | minikube -p "${CTX}" image load -

# 2. Ensure Secret ax-facade-auth exists without echoing token
if [[ -z "${AX_FACADE_API_KEY:-}" ]]; then
  AX_FACADE_API_KEY="poc-facade-token"
fi
kubectl --context="${CTX}" create secret generic ax-facade-auth \
  -n ax-system \
  --from-literal=api-key="${AX_FACADE_API_KEY}" \
  --dry-run=client -o yaml | kubectl --context="${CTX}" apply -f - >/dev/null

# Sync OPENROUTER_API_KEY and GEMINI_API_KEY from env (or .env) without printing or reading them
if [[ ( -z "${OPENROUTER_API_KEY:-}" || -z "${GEMINI_API_KEY:-}" ) && -f .env ]]; then
  set -a; source .env; set +a
fi
if [[ -n "${OPENROUTER_API_KEY:-}" ]]; then
  kubectl --context="${CTX}" create secret generic openrouter-api-secret \
    -n ax-system \
    --from-literal=OPENROUTER_API_KEY="${OPENROUTER_API_KEY}" \
    --dry-run=client -o yaml | kubectl --context="${CTX}" apply -f - >/dev/null
  kubectl --context="${CTX}" label secret openrouter-api-secret -n ax-system ax.io/credential=true --overwrite >/dev/null
fi
if [[ -n "${GEMINI_API_KEY:-}" ]]; then
  kubectl --context="${CTX}" create secret generic gemini-api-secret \
    -n ax-system \
    --from-literal=GEMINI_API_KEY="${GEMINI_API_KEY}" \
    --dry-run=client -o yaml | kubectl --context="${CTX}" apply -f - >/dev/null
  kubectl --context="${CTX}" label secret gemini-api-secret -n ax-system ax.io/credential=true --overwrite >/dev/null
fi

# 3. Resolve researcher & writer digests from .poc-state (or env)
RES_DIGEST=$(cat .poc-state/ate-researcher.digest 2>/dev/null | tr -d '[:space:]' || true)
WRI_DIGEST=$(cat .poc-state/ate-writer.digest 2>/dev/null | tr -d '[:space:]' || true)
RES_REF="${RESEARCHER_IMAGE:-${RES_DIGEST:+localhost:5000/ate-researcher@${RES_DIGEST}}}"
WRI_REF="${WRITER_IMAGE:-${WRI_DIGEST:+localhost:5000/ate-writer@${WRI_DIGEST}}}"
RES_REF="${RES_REF:-localhost:5000/ate-researcher@sha256:fe89f3aba05589e5ea7ae59f58c1bac8ba08fe207b1432d83a9440b2b5824438}"
WRI_REF="${WRI_REF:-localhost:5000/ate-writer@sha256:27fac6329872677a7ff1531afe21fc1947520ea0132263ebff310b209f1b4dd4}"

log "Deploying ax-facade to ax-system (NodePort 30880)..."
sed -e "s|__RESEARCHER_IMAGE__|${RES_REF}|" -e "s|__WRITER_IMAGE__|${WRI_REF}|" \
  manifests/ax/ax-facade.yaml | kubectl --context="${CTX}" apply -f -

kubectl --context="${CTX}" rollout status deployment/ax-facade -n ax-system --timeout=120s
log "ax-facade is ready!"
