#!/usr/bin/env bash
# ==============================================================================
# build.sh
#
# Single-command academic bring-up for upstream Agent Substrate + AX on Minikube/Podman:
#   1. Checks/installs host prerequisites (podman, minikube, kubectl, go, curl).
#   2. Brings up rootful Podman VM + Minikube (Calico + containerd) + bin/ax + bin/kubectl-ate.
#   3. Deploys upstream Agent Substrate v1.0.0 into ate-system.
#   4. Installs upstream google/ax v0.4.0 into ax-system and applies manifests/workerpool.yaml.
#
# Flags:
#   --cluster-only   Only run steps 1-2 (VM, Minikube, upstream CLIs).
#   --skip-cluster   Skip step 2 (redeploy Substrate + AX onto running cluster).
# ==============================================================================
set -euo pipefail

PROFILE="agent-poc"
CLUSTER_ONLY=false
SKIP_CLUSTER=false

for arg in "$@"; do
  case "$arg" in
    --cluster-only) CLUSTER_ONLY=true ;;
    --skip-cluster) SKIP_CLUSTER=true ;;
    -h|--help)
      sed -n '2,16p' "$0"
      exit 0
      ;;
    *) echo "Unknown flag: $arg" >&2; exit 1 ;;
  esac
done

export PATH="${PWD}/bin:${PATH}"
log() { printf "\n\033[1;32m[build]\033[0m %s\n" "$*"; }

# ------------------------------------------------------------------------------
# Step 1: Check Prerequisites
# ------------------------------------------------------------------------------
log "Checking prerequisites (podman, go, curl, minikube, kubectl)..."
for cmd in podman go curl; do
  command -v "$cmd" >/dev/null 2>&1 || { echo "Missing required tool: $cmd" >&2; exit 1; }
done

for brew_pkg in minikube kubectl; do
  if ! command -v "$brew_pkg" >/dev/null 2>&1; then
    command -v brew >/dev/null 2>&1 || { echo "Missing $brew_pkg and Homebrew is not installed." >&2; exit 1; }
    log "Installing missing tool '$brew_pkg' via Homebrew..."
    HOMEBREW_NO_AUTO_UPDATE=1 yes | brew install "$brew_pkg"
  fi
done

# ------------------------------------------------------------------------------
# Step 2: Cluster & Official CLI Bring-Up
# ------------------------------------------------------------------------------
if [[ "${SKIP_CLUSTER}" == "false" ]]; then
  ./scripts/cluster-up.sh
fi

if [[ "${CLUSTER_ONLY}" == "true" ]]; then
  log "--cluster-only requested. Cluster and CLIs are ready."
  exit 0
fi

# ------------------------------------------------------------------------------
# Step 3: Deploy Upstream Agent Substrate (v1.0.0)
# ------------------------------------------------------------------------------
./scripts/deploy-substrate.sh

# ------------------------------------------------------------------------------
# Step 4: Install Upstream AX (v0.4.0) & WorkerPool
# ------------------------------------------------------------------------------
./scripts/deploy-ax.sh

log "Build complete! Run './scripts/demo.sh' to verify Agent Substrate + AX."
