#!/usr/bin/env bash
# ==============================================================================
# scripts/run-agents.sh
#
# Runs the two-agent pipeline on Agent Substrate + AX:
#   1. Resumes research-task (ADK + OpenRouter + web_search/fetch_url)
#   2. Generates /workspace/research-package/*.md
#   3. Hibernates research-task, pipes package into writer-task
#   4. Resumes writer-task (Pi + vendored .pi/skills + AGENTS.md)
#   5. Generates /workspace/output/teaching-article.md & saves locally to ./artifacts/
#
# Usage:
#   ./scripts/run-agents.sh "<topic>" "<prompt>" [--dry-run] [--skill <name>]
# ==============================================================================
set -euo pipefail

export PATH="${PWD}/bin:${PATH}"
CTX="agent-poc"

if [[ $# -lt 2 ]]; then
  echo "Usage: $0 \"<topic>\" \"<prompt>\" [--dry-run] [--skill <name>]" >&2
  exit 1
fi

TOPIC="$1"
PROMPT="$2"
shift 2

DRY_FLAG=""
SKILL="generate-teaching-article"
while [[ $# -gt 0 ]]; do
  case "$1" in
    --dry-run) DRY_FLAG="--dry-run"; shift ;;
    --skill) SKILL="$2"; shift 2 ;;
    *) echo "Unknown arg: $1" >&2; exit 1 ;;
  esac
done

RUN_DIR="${PWD}/artifacts/run-$(date +%Y%m%d-%H%M%S)"
mkdir -p "${RUN_DIR}"

log() { printf "\n\033[1;36m[run-agents]\033[0m %s\n" "$*"; }

ax ctx "${CTX}" >/dev/null

# Ensure 1-replica ax-pool is free before resuming research-task
ax suspend task writer-task >/dev/null 2>&1 || true

log "Step 1/4: Resuming research-task (ADK Research Agent)..."
ax resume task research-task

log "Step 2/4: Running ADK research compiler for topic: ${TOPIC}"
ax ssh research-task -- sh -c "rm -rf /tmp/research-package && python3 /app/agent.py --topic $(printf '%q' "${TOPIC}") --prompt $(printf '%q' "${PROMPT}") --out /tmp/research-package ${DRY_FLAG}"

log "Streaming research-package -> ${RUN_DIR}/research-package"
ax ssh research-task -- tar -C /tmp -cf - research-package | tar -C "${RUN_DIR}" -xf -

log "Step 3/4: Hibernating research-task & resuming writer-task (Pi Writer Agent)..."
ax suspend task research-task
ax resume task writer-task

log "Copying research-package into writer-task /tmp..."
ax ssh writer-task -- rm -rf /tmp/research-package /tmp/output
COPYFILE_DISABLE=1 tar --no-xattrs -C "${RUN_DIR}" -cf - research-package \
  | ax ssh writer-task -- tar --no-same-owner --no-same-permissions -C /tmp -xf -

log "Step 4/4: Running Pi writer with /skill:${SKILL}..."
ax ssh writer-task -- python3 /app/run_writer.py \
  --source-dir /tmp/research-package \
  --out-dir /tmp/output \
  --workdir /workspace \
  --skill "${SKILL}" \
  ${DRY_FLAG}

ax ssh writer-task -- tar -C /tmp -cf - output | tar -C "${RUN_DIR}" -xf -
ax suspend task writer-task >/dev/null 2>&1 || true

log "Done! Artifacts saved in ${RUN_DIR}:"
ls -la "${RUN_DIR}/research-package" "${RUN_DIR}/output"
