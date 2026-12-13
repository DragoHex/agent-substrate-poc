#!/usr/bin/env bash
# ==============================================================================
# scripts/cluster-up.sh
#
# Purpose (Academic POC — Infrastructure & Upstream CLI Layer):
#   1. Provisions an isolated rootful Podman VM ("agent-poc", 3 CPUs, 4096 MiB)
#      while pausing podman-machine-default untouched.
#   2. Starts Minikube ("agent-poc") with containerd + Calico CNI (Kubernetes
#      v1.37.0, 2 CPUs, 3200m RAM) — satisfying AX/Substrate's K8s 1.36+
#      ClusterTrustBundle & PodCertificateRequest requirements.
#   3. Downloads official pinned upstream CLIs into ./bin/:
#        - ax (google/ax v0.4.0)
#        - kubectl-ate (agent-substrate/substrate v1.0.1)
# ==============================================================================
set -euo pipefail

PROFILE="agent-poc"
STATE_DIR=".poc-state"
BIN_DIR="${PWD}/bin"
AX_VERSION="v0.4.0"
SUBSTRATE_CLI_VERSION="v1.0.1"

log() { printf "\n\033[1;34m[cluster-up]\033[0m %s\n" "$*"; }

mkdir -p "${STATE_DIR}" "${BIN_DIR}"

# ------------------------------------------------------------------------------
# Step 1: Save active Podman connection & start dedicated rootful VM
# ------------------------------------------------------------------------------
if [[ ! -f "${STATE_DIR}/prev-connection" ]]; then
  PREV_CONN=$(podman system connection list --format '{{.Name}} {{.Default}}' 2>/dev/null | awk '$2=="true"{print $1; exit}' || true)
  echo "${PREV_CONN}" > "${STATE_DIR}/prev-connection"
fi

if podman machine list --format '{{.Name}} {{.Running}}' | grep -qE '^podman-machine-default\*?\s+true'; then
  log "Pausing existing podman-machine-default (your other containers remain intact)..."
  podman machine stop podman-machine-default
fi

if ! podman machine list --format '{{.Name}}' | grep -qE "^${PROFILE}\*?$"; then
  log "Creating dedicated rootful Podman VM '${PROFILE}' (3 CPUs, 4096 MiB RAM, 30 GiB disk)..."
  podman machine init "${PROFILE}" --cpus 3 --memory 4096 --disk-size 30 --rootful
fi

if ! podman machine list --format '{{.Name}} {{.Running}}' | grep -qE "^${PROFILE}\*?\s+true"; then
  log "Starting Podman VM '${PROFILE}'..."
  printf "y\n" | podman machine start "${PROFILE}" || true
fi

if podman system connection list --format '{{.Name}}' | grep -q "^${PROFILE}-root$"; then
  podman system connection default "${PROFILE}-root"
else
  podman system connection default "${PROFILE}"
fi

# ------------------------------------------------------------------------------
# Step 2: Start Minikube (containerd + Calico CNI, K8s 1.37+)
# ------------------------------------------------------------------------------
if ! minikube -p "${PROFILE}" status >/dev/null 2>&1; then
  minikube delete -p "${PROFILE}" >/dev/null 2>&1 || true
  podman rm -f "${PROFILE}" >/dev/null 2>&1 || true
  podman volume rm -f "${PROFILE}" >/dev/null 2>&1 || true
  log "Starting Minikube '${PROFILE}' (containerd + calico, 2 CPUs, 3200m RAM)..."
  # Pin kicbase v0.0.50: v0.0.51 arm64 image has a 0-byte /usr/local/bin/entrypoint under Podman.
  minikube start -p "${PROFILE}" \
    --driver=podman \
    --base-image="gcr.io/k8s-minikube/kicbase:v0.0.50" \
    --container-runtime=containerd \
    --cni=calico \
    --cpus=2 \
    --memory=3200m \
    --disk-size=18g
else
  log "Minikube profile '${PROFILE}' is already running."
fi

kubectl config use-context "${PROFILE}" >/dev/null

log "Waiting for Calico CNI pods in kube-system..."
for _ in $(seq 1 30); do
  kubectl --context="${PROFILE}" get pod -l k8s-app=calico-node -n kube-system -o name 2>/dev/null | grep -q . && break
  sleep 2
done
kubectl --context="${PROFILE}" wait --for=condition=Ready pod -l k8s-app=calico-node -n kube-system --timeout=180s

# ------------------------------------------------------------------------------
# Step 3: Install Official Upstream CLIs (ax v0.4.0 & kubectl-ate v1.0.1)
# ------------------------------------------------------------------------------
if [[ ! -x "${BIN_DIR}/ax" ]]; then
  log "Downloading official google/ax ${AX_VERSION} CLI..."
  curl -fsSL "https://github.com/google/ax/releases/download/${AX_VERSION}/ax_darwin_arm64.tar.gz" \
    | tar -xz -C "${BIN_DIR}" ax
  chmod +x "${BIN_DIR}/ax"
fi

if [[ ! -x "${BIN_DIR}/kubectl-ate" ]]; then
  log "Downloading official agent-substrate/substrate ${SUBSTRATE_CLI_VERSION} kubectl-ate CLI..."
  curl -fsSL "https://github.com/agent-substrate/substrate/releases/download/${SUBSTRATE_CLI_VERSION}/kubectl-ate-darwin-arm64" \
    -o "${BIN_DIR}/kubectl-ate"
  chmod +x "${BIN_DIR}/kubectl-ate"
fi

log "Cluster '${PROFILE}' and upstream CLIs (bin/ax, bin/kubectl-ate) are ready."
