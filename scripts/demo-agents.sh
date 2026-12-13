#!/usr/bin/env bash
# ==============================================================================
# scripts/demo-agents.sh
#
# Automated end-to-end verification of the ADK Researcher -> Pi Writer pipeline
# running inside Agent Substrate + AX sandboxes on Minikube + Podman.
# Uses live OpenRouter if OPENROUTER_API_KEY is present in openrouter-api-secret
# (not offline-placeholder-key), otherwise runs --dry-run through the real sandboxes.
# ==============================================================================
set -euo pipefail

export PATH="${PWD}/bin:${PATH}"
CTX="agent-poc"

pass() { printf "\033[1;32m[PASS]\033[0m %s\n" "$*"; }
fail() { printf "\033[1;31m[FAIL]\033[0m %s\n" "$*" >&2; exit 1; }

TOPIC="gVisor vs MicroVMs for AI Agent Sandboxes"
PROMPT="Compare startup latency, memory density, syscall isolation, and snapshot/restore trade-offs"

MODE_FLAG="--dry-run"
if [[ "${1:-}" != "--dry-run" && -n "${OPENROUTER_API_KEY:-}" ]]; then
  MODE_FLAG=""
fi

LOG_FILE=$(mktemp)
./scripts/run-agents.sh "${TOPIC}" "${PROMPT}" ${MODE_FLAG} 2>&1 | tee "${LOG_FILE}"
OUT=$(cat "${LOG_FILE}")
rm -f "${LOG_FILE}"

RUN_DIR=$(echo "${OUT}" | awk '/Artifacts saved in /{gsub(":", "", $NF); print $NF}' | tail -n1)
[[ -d "${RUN_DIR}/research-package" ]] || fail "Missing research-package in ${RUN_DIR}"
[[ -f "${RUN_DIR}/research-package/00-index.md" ]] || fail "Missing 00-index.md"
[[ -f "${RUN_DIR}/research-package/01-core-concepts.md" ]] || fail "Missing 01-core-concepts.md"
[[ -f "${RUN_DIR}/research-package/02-evidence-and-benchmarks.md" ]] || fail "Missing 02-evidence-and-benchmarks.md"
[[ -f "${RUN_DIR}/research-package/03-sources.md" ]] || fail "Missing 03-sources.md"
[[ -f "${RUN_DIR}/output/extracted-source.md" ]] || fail "Missing output/extracted-source.md"
[[ -f "${RUN_DIR}/output/teaching-article.md" ]] || fail "Missing output/teaching-article.md"

pass "Verified 4-file research package + Pi teaching-article.md in ${RUN_DIR}"
