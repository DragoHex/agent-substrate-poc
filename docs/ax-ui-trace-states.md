# `ax-ui` Component State Counts & Trace States

In the live architecture diagram (`services/ax-ui/src/components/ArchCanvas.tsx`), each component card displays:

- **Border, icon, and label** (bottom-left): The **latest** `VisualStateSpec` mapped from `ax_state` via `mapAXStateToVisual` in `services/ax-ui/src/state.ts`.
- **`<N> states`** (bottom-right): `trace.nodeHistory[node.id].length` — the total number of trace events emitted for that component in the active run (shown only when `> 1`).
- **`N actor(s) tracked`** (on `ax-pool Actor` only): Count of distinct `task_name` values seen in `trace.actors`.

---

## Per-Component Breakdown

Events are emitted by `services/ax-facade/main.go` and streamed over SSE to `ax-ui`:

| Component (`node.id`) | Typical State Count | Emitted States & Meaning |
| :--- | :--- | :--- |
| **`ax-ui`** | `0` (always `Idle`) | Never targeted as `component` in backend events; only acts as `source: 'ax-ui'` on the initial `Queued` event. |
| **`ax-facade`** | `2–3` | `Queued` (`TASK_STATE_UNSPECIFIED`) on `POST /runs`; `Running` when loading intermediate research output in `both` mode; `Done` (`RUN_STATE_COMPLETED`) when the run completes. |
| **`ax-server`** | `1` (count hidden) | `Running` (`TASK_STATE_RUNNING`) when dispatching the task. |
| **`ax-postgres`** | `1` (count hidden) | `Running` (`TASK_STATE_RUNNING`) when recording initial task state. |
| **`ax-pool`** (`ax-pool Actor`) | `6–10+` per agent | Actor reuse/provisioning/creation, `atelet` resume, ready, `ateenv exec`, gVisor execution, and `Suspended` (warm), `Done` (`TASK_STATE_DELETING`, ephemeral), or `Error` (`TASK_STATE_CRASHED`). Doubled in `both` mode (`researcher` + `writer`). |
| **`ate-registry`** | `0–1` (count hidden) | `Running` when pulling the OCI image on cold task creation (`0` on warm reuse). |
| **`atenet-router`** | `1–2` | `Running` on mTLS ingress for each agent execution (`2` in `both` mode). |
| **`ate-idp-server`** | `1–4` | `Running` when issuing JWT/CA certs on cold task creation and when verifying SPIFFE mTLS identity on ingress (per agent). |
| **`ate-api-server`** | `1–4` | `Running` when scheduling a new task and `Resumed` (`TASK_STATE_RESUMING`) when resuming via `atelet` (per agent). |
| **`rustfs`** | `1–4+` | `Resumed` (`TASK_STATE_RESUMING`) on warm snapshot restore, `Suspended` (`TASK_STATE_SUSPENDING`) on warm snapshot checkpoint, and `Running` when saving intermediate or final artifacts. |
| **`atenet-egress`** | `0–2` | `Running` for secret-swapped egress per non-dry-run agent call (`0` in dry-run, `2` in `both` mode). |
| **`llm`** (`External LLM API`) | `0–2` | `Running` for the HTTPS call to OpenRouter or Gemini per non-dry-run agent call (`0` in dry-run, `2` in `both` mode). |
