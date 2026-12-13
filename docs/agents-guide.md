# Specialized Agents Guide: ADK Researcher & Pi Writer on Agent Substrate + AX

Complete step-by-step documentation of how the **ADK Research Agent** and **Pi Writer Agent** are built, secured, deployed, and executed on **Agent Substrate (`v1.0.0`)** + **AX (`v0.4.0`)** in **Minikube + Podman**.

---

## Step 1: Agent Implementations & Vendored Skills

1. **ADK Research Agent (`agents/researcher/`):**
   - [agent.py](file:///Users/msp/MSP/Projects/agent-substrate/agents/researcher/agent.py): Uses Python `google-adk` (`LlmAgent`, `LiteLlm`, `Runner`, `InMemorySessionService`) with built-in stdlib tools `web_search` (DuckDuckGo HTML lite) and `fetch_url` (plain-text HTML extraction capped at 6000 chars).
   - Default model: `openrouter/nvidia/nemotron-3.5-lightning:free` (override via `ADK_MODEL` or `--model`).
   - Prompts the model to emit `=== FILE: <name> ===` blocks and parses them into a 4-file, no-fluff Markdown source package:
     - `00-index.md` (thesis, takeaways, reading order)
     - `01-core-concepts.md` (definitions, mechanics, trade-offs)
     - `02-evidence-and-benchmarks.md` (numbers, failure modes, examples)
     - `03-sources.md` (verified URLs + 1-line summaries)
   - [Containerfile](file:///Users/msp/MSP/Projects/agent-substrate/agents/researcher/Containerfile): `python:3.12-slim` (ARM64) with `google-adk` and `litellm`.
   - [test_agent.py](file:///Users/msp/MSP/Projects/agent-substrate/agents/researcher/test_agent.py): Unit test verifying multi-file parsing and output layout.

2. **Pi Writer Agent (`agents/writer/`):**
   - Vendored from `/Users/msp/MSP/Projects/agentforge/blogger/`:
     - `.pi/skills/` (`128 KiB`: `generate-teaching-article`, `generate-substack-article`, `generate-linkedin-post`, `review-article`, `ingest-content`, `create-visualization`, `validate-diagrams`, etc.)
     - `AGENTS.md` (stylistic constraints: no semicolons/em-dashes, no AI clichés, active voice, burstiness)
     - `templates/` (`12 KiB`)
   - [run_writer.py](file:///Users/msp/MSP/Projects/agent-substrate/agents/writer/run_writer.py):
     - Concatenates `/tmp/research-package/*.md` into `/tmp/output/extracted-source.md`.
     - Writes `~/.pi/agent/models.json` registering OpenRouter models (`nvidia/nemotron-3.5-lightning:free`, `google/gemma-4-31b-it:free`, `z-ai/glm-4.5-air:free`) using `OPENROUTER_API_KEY` from the sandbox environment (`placeholder`).
     - Invokes `pi --mode rpc --provider openrouter --model <model> --thinking off --no-session` inside `/workspace` (where `.pi/skills` and `AGENTS.md` live) with `/skill:<skill>`.
   - [Containerfile](file:///Users/msp/MSP/Projects/agent-substrate/agents/writer/Containerfile): `node:22-slim` (ARM64) + `python3` + `@mariozechner/pi-coding-agent` (`0.73.1`).
   - [test_writer.py](file:///Users/msp/MSP/Projects/agent-substrate/agents/writer/test_writer.py): Unit tests verifying vendored `.pi/skills`, `extracted-source.md` bundling, and `pi --mode rpc` delta parsing.

---

## Step 2: Zero-Secret `Gateway` & In-Cluster `@sha256` Registry (`scripts/deploy-agents.sh`)

1. **Out-of-Band `OPENROUTER_API_KEY` Injection:**
   - [research-gw.yaml](file:///Users/msp/MSP/Projects/agent-substrate/manifests/ax/research-gw.yaml) allows `openrouter.ai` (with `replaceHeaders` on `Authorization: Bearer ...`) plus read-only search/doc hostnames (`html.duckduckgo.com`, `en.wikipedia.org`, `kubernetes.io`, `github.com`, etc.).
   - [writer-gw.yaml](file:///Users/msp/MSP/Projects/agent-substrate/manifests/ax/writer-gw.yaml) strictly scopes egress to `openrouter.ai` only.
   - `scripts/deploy-agents.sh` reads `$OPENROUTER_API_KEY` from your shell (never echoing it) into `ax-system/openrouter-api-secret` (labeled `ax.io/credential=true`) and grants the `default` atespace access in `ate-system/k8s-credential-provider-namespace-policy`.
   - Inside both [research-task.yaml](file:///Users/msp/MSP/Projects/agent-substrate/manifests/ax/research-task.yaml) and [writer-task.yaml](file:///Users/msp/MSP/Projects/agent-substrate/manifests/ax/writer-task.yaml), `OPENROUTER_API_KEY=placeholder`. `atenet-egress` swaps the real key outside the gVisor sandbox.

2. **In-Cluster `registry:2` for `@sha256` Digests:**
   - Agent Substrate's `atelet` (`imageCache.EnsureImage`) requires `@sha256` digest-pinned images pulled from an OCI registry.
   - `scripts/deploy-agents.sh` deploys a lightweight `registry:2` (`ate-registry.default.svc.cluster.local:5000`, `NodePort 32500`, `96Mi` limit), patches `atelet` with `--localhost-registry-replacement=ate-registry.default.svc.cluster.local:5000`, pushes both ARM64 images via `podman push --tls-verify=false --digestfile`, and substitutes the exact `localhost:5000/ate-*@sha256:...` digests into the Task manifests.

---

## Step 3: Pipeline Execution & Handoff (`scripts/run-agents.sh`)

```bash
export OPENROUTER_API_KEY="sk-or-v1-..."
./build.sh
./scripts/deploy-agents.sh
./scripts/run-agents.sh "gVisor vs MicroVMs" "Compare latency, memory, and isolation"
```

Execution flow inside `scripts/run-agents.sh`:
1. Suspends `writer-task` (freeing the 1-replica `ax-pool` worker) and resumes `research-task`.
2. Runs `python3 /app/agent.py` inside `research-task` via `ax ssh`, writing `/tmp/research-package/*.md`.
3. Streams `research-package` locally to `./artifacts/run-<timestamp>/research-package`.
4. Hibernates `research-task` (`ax suspend`), resumes `writer-task` (`ax resume`), and pipes `research-package` into `writer-task` `/tmp` (`COPYFILE_DISABLE=1 tar --no-xattrs` $\rightarrow$ `tar --no-same-owner --no-same-permissions`).
5. Runs `python3 /app/run_writer.py --skill generate-teaching-article` inside `writer-task`, copies `/tmp/output` to `./artifacts/run-<timestamp>/output`, and suspends `writer-task`.

---

## Observed Verification Results

- **Unit Tests:** `test_agent.py` (`1/1 ok`), `test_writer.py` (`2/2 ok`).
- **Zero-Secret Check:** `ax ssh research-task -- env | grep OPENROUTER_API_KEY` $\rightarrow$ `OPENROUTER_API_KEY=placeholder`.
- **Live OpenRouter ADK Research Run (`nvidia/nemotron-3.5-lightning:free`):** Produced 4 live Markdown files (`00-index.md` 1249B, `01-core-concepts.md` 1495B, `02-evidence-and-benchmarks.md` 1874B, `03-sources.md` 1356B) in `artifacts/run-20261212-181651/research-package/`. (Subsequent live calls hit OpenRouter's `free-models-per-day` account limit on the key.)
- **End-to-End Pipeline (`./scripts/demo-agents.sh --dry-run`):** Verified full `research-task` $\rightarrow$ `ax suspend` $\rightarrow$ `writer-task` $\rightarrow$ `./artifacts/run-20261212-182402/` handoff inside `gVisor` (`2013 MiB` used / `1875 MiB` available in `agent-poc`, `0` OOMKills).
