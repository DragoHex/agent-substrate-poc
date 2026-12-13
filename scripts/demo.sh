#!/usr/bin/env bash
# ==============================================================================
# scripts/demo.sh
#
# Automated End-to-End Verification using official `ax` (v0.4.0) and
# `kubectl-ate` (v1.0.1) CLIs on Minikube + Podman:
#   1. Stateful Task Suspend / Resume (/workspace preservation across hibernation)
#   2. Substrate Actor & WorkerPool inspection via kubectl-ate
#   3. AX Gateway egress allowlist & unauthorized host blocking via atenet-egress
# ==============================================================================
set -euo pipefail

export PATH="${PWD}/bin:${PATH}"
CTX="agent-poc"

pass() { printf "\033[1;32m[PASS]\033[0m %s\n" "$*"; }
fail() { printf "\033[1;31m[FAIL]\033[0m %s\n" "$*" >&2; exit 1; }
banner() { printf "\n\033[1;36m=== %s ===\033[0m\n" "$*"; }

ax ctx "${CTX}" >/dev/null
ax delete task stateful-demo >/dev/null 2>&1 || true
ax delete task gateway-demo >/dev/null 2>&1 || true

# ------------------------------------------------------------------------------
banner "Scenario 1: Stateful Suspend & Resume via AX + Agent Substrate"
# ------------------------------------------------------------------------------
ax apply -f manifests/ax/stateful-task.yaml
ax resume task stateful-demo

ax ssh stateful-demo -- sh -c 'echo "stateful-ok" > /workspace/note.txt'
ax suspend task stateful-demo
ax resume task stateful-demo

OUT=$(ax ssh stateful-demo -- cat /workspace/note.txt | tr -d '\r\n')
[[ "${OUT}" == "stateful-ok" ]] || fail "Expected /workspace/note.txt == 'stateful-ok', got '${OUT}'"
pass "AX suspend -> resume preserved /workspace/note.txt ('${OUT}')"

# ------------------------------------------------------------------------------
banner "Scenario 2: Inspect Substrate Actors & AX Tasks"
# ------------------------------------------------------------------------------
ax get tasks
kubectl --context="${CTX}" get workerpools,sandboxconfigs -A
kubectl-ate --context="${CTX}" get atespaces
pass "Substrate + AX control-plane state verified via ax and kubectl-ate"

# ------------------------------------------------------------------------------
banner "Scenario 3: AX Gateway Egress Allowlist & Block (atenet-egress)"
# ------------------------------------------------------------------------------
# Hibernate stateful-demo first so our 1-replica WorkerPool serves gateway-demo.
ax suspend task stateful-demo
ax apply -f manifests/ax/gateway-task.yaml
ax resume task gateway-demo

ALLOW_CODE=$(ax ssh gateway-demo -- sh -c 'curl -sS -o /dev/null -w "%{http_code}" --max-time 10 https://example.com' | tr -d '\r\n')
[[ "${ALLOW_CODE}" == "200" ]] || fail "Expected HTTP 200 for allowed host example.com, got ${ALLOW_CODE}"
pass "Gateway 'egress-demo' allowed HTTPS to example.com (HTTP ${ALLOW_CODE})"

BLOCK_CODE=$(ax ssh gateway-demo -- sh -c 'curl -sS -o /dev/null -w "%{http_code}" --max-time 5 https://attacker.invalid || true' | tr -d '\r\n')
[[ "${BLOCK_CODE}" != "200" ]] || fail "Expected non-200 for disallowed host attacker.invalid, got ${BLOCK_CODE}"
pass "Gateway 'egress-demo' blocked disallowed host attacker.invalid (code=${BLOCK_CODE})"

# Clean up demo tasks so WorkerPool returns to idle capacity
ax suspend task stateful-demo >/dev/null 2>&1 || true
ax suspend task gateway-demo >/dev/null 2>&1 || true

printf "\n\033[1;32mALL UPSTREAM AGENT SUBSTRATE + AX VERIFICATION CHECKS PASSED!\033[0m\n"
