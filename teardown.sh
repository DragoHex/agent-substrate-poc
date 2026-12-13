#!/usr/bin/env bash
# ==============================================================================
# teardown.sh
#
# Idempotent full-cleanup script for the Agent Substrate + AX POC:
#   - Stops any lingering kubectl/ax port-forward processes for agent-poc
#   - Deletes Minikube profile "agent-poc"
#   - Stops and removes Podman VM "agent-poc"
#   - Restores previous default Podman connection from .poc-state/prev-connection
#   - Deletes .poc-state/, bin/, and /tmp/substrate-v1.0.0
#   - Restarts podman-machine-default (unless --no-start-default is passed)
# ==============================================================================
set -euo pipefail

PROFILE="agent-poc"
STATE_DIR=".poc-state"
START_DEFAULT=true

for arg in "$@"; do
  case "$arg" in
    --no-start-default) START_DEFAULT=false ;;
    -h|--help)
      sed -n '2,12p' "$0"
      exit 0
      ;;
    *) echo "Unknown flag: $arg" >&2; exit 1 ;;
  esac
done

log() { printf "\n\033[1;33m[teardown]\033[0m %s\n" "$*"; }

# 1. Stop lingering port-forward / tunnel helpers
log "Stopping any lingering kubectl / ax tunnel processes..."
pkill -f "kubectl.*${PROFILE}.*port-forward" 2>/dev/null || true

# 2. Delete Minikube profile
if minikube profile list -o json 2>/dev/null | grep -q "\"${PROFILE}\""; then
  log "Deleting Minikube profile '${PROFILE}'..."
  minikube delete -p "${PROFILE}"
else
  log "Minikube profile '${PROFILE}' not present (skipping)."
fi
podman rm -f "${PROFILE}" 2>/dev/null || true
podman volume rm -f "${PROFILE}" 2>/dev/null || true

# 3. Stop and remove dedicated Podman VM
if podman machine list --format '{{.Name}}' 2>/dev/null | grep -qE "^${PROFILE}\*?$"; then
  log "Stopping and removing Podman VM '${PROFILE}'..."
  podman machine stop "${PROFILE}" 2>/dev/null || true
  podman machine rm -f "${PROFILE}"
else
  log "Podman VM '${PROFILE}' not present (skipping)."
fi

# 4. Restore previous Podman default connection
if [[ -f "${STATE_DIR}/prev-connection" ]]; then
  PREV_CONN=$(cat "${STATE_DIR}/prev-connection" | tr -d '[:space:]')
  if [[ -n "${PREV_CONN}" ]] && podman system connection list --format '{{.Name}}' | grep -q "^${PREV_CONN}$"; then
    log "Restoring default Podman connection '${PREV_CONN}'..."
    podman system connection default "${PREV_CONN}"
  fi
fi

# 5. Remove local ephemeral state, downloaded CLIs, and temp upstream checkout
log "Cleaning ${STATE_DIR}, bin/, and /tmp/substrate-v1.0.0..."
rm -rf "${STATE_DIR}" bin /tmp/substrate-v1.0.0

# 6. Restart podman-machine-default so pre-existing containers resume cleanly
if [[ "${START_DEFAULT}" == "true" ]]; then
  if podman machine list --format '{{.Name}} {{.Running}}' | grep -qE '^podman-machine-default\*?\s+false'; then
    log "Restarting podman-machine-default..."
    podman machine start podman-machine-default
  fi
fi

log "Teardown complete. Host restored cleanly."
