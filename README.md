# Agent Substrate (`v1.0.0`) + AX (`v0.4.0`) — Academic POC (Minikube + Podman)

A minimal, low-pressure Proof of Concept deploying the **official upstream [agent-substrate/substrate](https://github.com/agent-substrate/substrate) (`v1.0.0`)** and **[google/ax](https://github.com/google/ax) (`v0.4.0`)** onto a dedicated **rootful Podman VM (`4096 MiB`)** and **Minikube (`containerd` + `calico`, `3200 MiB`, K8s `v1.37`)**, leaving your existing `podman-machine-default` containers untouched.

---

## Architecture & Upstream Component Map

| Architectural Layer | Reference Section | Upstream Component | Deployed In |
| :--- | :--- | :--- | :--- |
| **Layer 1: Agent Substrate** | §3.1, §8 | `ate-api-server`, `ate-controller`, `atelet`, `pod-certificate-controller`, `postgres`, `rustfs`, `gvisor-default` `SandboxConfig`, `ateworker-gvisor` `WorkerPool` | `ate-system` / `default` |
| **Layer 2: Zero-Trust Network (`atenet`)** | §3.2 | `atenet-router`, `atenet-egress`, `ate-idp-server`, `ate-system-networkpolicies` | `ate-system` |
| **Layer 4: AX Orchestration** | §5 | `ax` CLI (`v0.4.0`), `ax-server`, `ax-postgres`, `ax-runner` (`Gateway`, `Workspace`, `Task`) | `ax-system` |

---

## Quickstart

```bash
# 1. Provision Podman VM, Minikube (Calico), bin/ax, bin/kubectl-ate, Substrate v1.0.0, and AX v0.4.0
./build.sh

# 2. Run automated verification using real `ax` and `kubectl ate` commands
./scripts/demo.sh

# 3. Deploy and run the specialized ADK Researcher + Pi Writer agents (export OPENROUTER_API_KEY first)
./scripts/deploy-agents.sh
./scripts/run-agents.sh "gVisor vs MicroVMs" "Compare latency, memory, and isolation"
# Or run automated verification: ./scripts/demo-agents.sh [--dry-run]

# 4. Clean up all POC resources and restore podman-machine-default
./teardown.sh
```

See [docs/agents-guide.md](docs/agents-guide.md) for the full step-by-step guide to the ADK Researcher and Pi Writer agents, and [docs/ax-ui-trace-states.md](docs/ax-ui-trace-states.md) for `ax-ui` component state counts and trace event meanings.

---

## Student Lab Inspection Exercises

1. **Inspect Substrate Control Plane & Workers:**
   `./bin/kubectl-ate --context=agent-poc get atespaces` and `kubectl --context=agent-poc get workerpools,sandboxconfigs -A`.
2. **Stateful Suspend / Resume with `ax`:**
   Use `./bin/ax apply`, `./bin/ax resume task ...`, `./bin/ax ssh ...`, and `./bin/ax suspend task ...` to observe `/workspace` state preserved across actor hibernation.
3. **Zero-Secret Egress Policy (`Gateway`):**
   Inspect `ax.io/v1alpha1` `Gateway` rules enforced by `atenet-egress` without placing raw secrets inside the task sandbox.

---

## Observed POC Footprint & Verification (macOS ARM64)

- **Podman VM (`agent-poc`):** `3` CPUs, `4096 MiB` RAM (`2139 MiB` used / `1749 MiB` available with `ate-system`, `ax-system`, `rustfs`, `postgres`, and `ax-pool` `ateworker-gvisor` all Running, `0` OOMKills).
- **Minikube Node:** `containerd` + `calico` CNI, `3200 MiB` RAM, Kubernetes `v1.37.0` (satisfying `ClusterTrustBundle` and `PodCertificateRequest` requirements).
- **Verified End-to-End (`./scripts/demo.sh`):**
  1. `ax apply`, `ax resume`, `ax ssh`, `ax suspend`, `ax resume` preserved `/workspace/note.txt` (`stateful-ok`) on `gvisor-default` `ateworker-gvisor`.
  2. `ax get tasks`, `kubectl get workerpools,sandboxconfigs`, and `kubectl-ate get atespaces` confirmed live Substrate + AX state.
  3. `Gateway` (`egress-demo`) allowed `https://example.com` (`HTTP 200`) and blocked disallowed egress (`attacker.invalid`).
