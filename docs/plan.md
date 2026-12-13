# Implementation Plan: Minimal Agent Substrate (`v1.0.0`) + AX (`v0.4.0`) POC on Minikube + Podman

## Goal Description

Deploy a minimal, low-pressure, academic-ready Proof of Concept using the **official upstream projects**—[agent-substrate/substrate](https://github.com/agent-substrate/substrate) (`v1.0.0`) and [google/ax](https://github.com/google/ax) (`v0.4.0`)—on **macOS ARM64** using a dedicated rootful **Podman** VM (`agent-poc`, `4096 MiB` RAM, `3` CPUs) and **Minikube** (`containerd` + `calico`, `3200 MiB` RAM, Kubernetes `v1.37.0`).

Instead of reimplementing Substrate or AX services from scratch, this repository provides:
- **`build.sh` & `scripts/cluster-up.sh`**: Single-command bring-up installing official `ax` (`v0.4.0`) and `kubectl-ate` (`v1.0.1`) binaries into `bin/`, standing up Minikube on Podman, deploying upstream Agent Substrate (`ate-api-server`, `ate-controller`, `atelet`, `ate-idp-server`, `atenet-router`, `atenet-egress`, `pod-certificate-controller`, `postgres`, `rustfs`, `gvisor-default` `SandboxConfig`), running `ax install`, and applying a laptop-sized `WorkerPool` (`ate.dev/v1`).
- **`manifests/`**: Real upstream `ate.dev/v1` (`WorkerPool`) and `ax.io/v1alpha1` (`Gateway`, `Workspace`, `Task`) manifests tuned for low local memory pressure.
- **`scripts/demo.sh`**: Automated end-to-end verification using real `ax` and `kubectl ate` CLIs (`ax apply`, `ax resume`, `ax ssh`, `ax suspend`, `ax resume` state preservation, and `Gateway` egress policy).
- **`teardown.sh` & `README.md`**: Full cleanup restoring `podman-machine-default`, plus academic lab documentation.

---

## Cleanup of Prior Ground-Up Services

Remove the custom Go microservices (`go.mod`, `go.sum`, `services/`, and custom `manifests/k8s/00..06-*.yaml`) created before the upstream clarification so the repository stays clean and focused on Substrate + AX orchestration.

---

## Phased Implementation Plan

> [!IMPORTANT]
> **Phase Execution & Gate Protocol**
> Each phase ends with a **Proof-of-Work Gate**. Phase $N+1$ does not start until Phase $N$'s gate commands exit `0` and are verified.

### Phase 1: Cleanup, Cluster Lifecycle (`build.sh`, `teardown.sh`), & Docs Skeleton

- Remove `go.mod`, `go.sum`, `services/`, and custom `manifests/k8s/00..06-*.yaml`.
- Update `scripts/cluster-up.sh`:
  - Rootful Podman VM `agent-poc` (`3` CPUs, `4096 MiB` RAM), pausing `podman-machine-default`.
  - Minikube `agent-poc` (`--driver=podman --base-image=gcr.io/k8s-minikube/kicbase:v0.0.50 --container-runtime=containerd --cni=calico --cpus=2 --memory=3200m --disk-size=18g`).
  - Download/verify official `ax` (`v0.4.0` `ax_darwin_arm64.tar.gz`) and `kubectl-ate` (`v1.0.1` `kubectl-ate-darwin-arm64`) into `bin/`.
- Update `build.sh`, `teardown.sh`, `Makefile`, and `README.md`.

#### Phase 1 Proof-of-Work Gate
1. `bash -n build.sh teardown.sh scripts/cluster-up.sh` exits `0`.
2. `./build.sh --cluster-only` brings up Minikube `agent-poc` (`Running`, Calico `Ready`) and `./bin/ax version` + `./bin/kubectl-ate version` succeed.

---

### Phase 2: Deploy Upstream Agent Substrate (`v1.0.0`)

- Use upstream `agent-substrate/substrate` (`v1.0.0`) `cmd/ate-setup` / `manifests/ate-install/` against the Minikube `agent-poc` context:
  - Deploy `ate-system` (`ate-api-server`, `ate-controller`, `ate-idp-server`, `atelet`, `atenet-router`, `atenet-egress`, `pod-certificate-controller`, `postgres`, `rustfs`, `sandboxconfig-gvisor.yaml`).
  - Keep monitoring lightweight (skip heavy Prometheus/Grafana stack if optional in `ate-setup` to stay well under `3200m`).

#### Phase 2 Proof-of-Work Gate
1. `kubectl --context=agent-poc get pods -n ate-system` shows all Substrate control-plane and data-plane pods `Running`/`Ready` with `0` CrashLoops.
2. `kubectl --context=agent-poc get sandboxconfig gvisor-default` exists.
3. `./bin/kubectl-ate --context=agent-poc get atespaces` succeeds.

---

### Phase 3: Deploy Upstream AX (`v0.4.0`) & Low-Pressure `WorkerPool`

- Run `./bin/ax install` targeting the `agent-poc` context (deploys `ax-server` and `ax-postgres` in `ax-system`, wires Substrate caller authz and `atenet` ingress/egress permissions).
- Create `manifests/workerpool.yaml` (`ate.dev/v1` `WorkerPool` using `ghcr.io/agent-substrate/substrate/ateworker-gvisor:v1.0.0`, `replicas: 1` or `2` with `requests: cpu: 100m, memory: 256Mi`).
- Create `manifests/ax/stateful-task.yaml` (`ax.io/v1alpha1` `Task` with `ghcr.io/google/ax/ax-runner`) and `manifests/ax/gateway-task.yaml` (`Gateway` + `Workspace` + `Task`).

#### Phase 3 Proof-of-Work Gate
1. `kubectl --context=agent-poc get pods -n ax-system` shows `ax-server` and `postgres` `1/1 Running`.
2. `kubectl --context=agent-poc get workerpool` and `ateworker` pods reach `Ready`.
3. `podman machine ssh agent-poc free -m` confirms healthy free RAM inside `agent-poc` with zero `OOMKilling` events.

---

### Phase 4: End-to-End Verification (`scripts/demo.sh`), Academic Docs & Teardown

- Write `scripts/demo.sh` exercising real `ax` and `kubectl ate` commands:
  1. `ax apply -f manifests/ax/stateful-task.yaml` & `ax resume task ...`
  2. `ax ssh ... -- sh -c 'echo stateful-ok > /workspace/note.txt'`
  3. `ax suspend task ...` $\rightarrow$ `ax resume task ...` $\rightarrow$ `ax ssh ... -- cat /workspace/note.txt` (proving `/workspace` snapshot/restore across suspend/resume)
  4. `kubectl ate get actors` & `ax get tasks` inspection
  5. `Gateway` egress policy enforcement test (allowed host succeeds, unallowed host fails)
- Update `README.md` with observed commands, timings, and academic lab exercises.
- Run `./teardown.sh` and verify clean removal of `agent-poc` and restoration of `podman-machine-default`.

#### Phase 4 Proof-of-Work Gate
1. `./scripts/demo.sh` exits `0` with all real `ax` & `kubectl ate` checks passing.
2. `./teardown.sh` exits `0`, `minikube profile list` shows no `agent-poc`, and `podman machine list` shows `podman-machine-default` `Currently running`.
