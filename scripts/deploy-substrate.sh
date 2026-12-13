#!/usr/bin/env bash
# ==============================================================================
# scripts/deploy-substrate.sh
#
# Deploys the official upstream Agent Substrate v1.0.0 onto Minikube (agent-poc):
#   - Uses prebuilt GHCR images (ghcr.io/agent-substrate/substrate:v1.0.0)
#   - Deploys in-cluster RustFS (s3://ate-snapshots/) for actor hibernation
#   - Deploys Postgres, PodCertificateController, SandboxConfig (gvisor-default),
#     and ate-system (ate-api-server, ate-controller, atelet, atenet-router,
#     atenet-egress, ate-idp-server, k8s-credential-provider).
# ==============================================================================
set -euo pipefail

CTX="agent-poc"
SUBSTRATE_DIR="/tmp/substrate-v1.0.0"
SUBSTRATE_TAG="v1.0.0"

log() { printf "\n\033[1;34m[substrate]\033[0m %s\n" "$*"; }

kubectl config use-context "${CTX}" >/dev/null

if [[ ! -d "${SUBSTRATE_DIR}" ]]; then
  log "Cloning agent-substrate/substrate (${SUBSTRATE_TAG})..."
  git clone --depth 1 --branch "${SUBSTRATE_TAG}" https://github.com/agent-substrate/substrate.git "${SUBSTRATE_DIR}"
fi

log "Preparing Minikube node hostPath stub & arm64 base images (postgres, rustfs)..."
minikube -p "${CTX}" ssh -- "sudo mkdir -p /etc/srv/kubernetes && printf 'apiVersion: kubelet.config.k8s.io/v1\nkind: CredentialProviderConfig\nproviders: []\n' | sudo tee /etc/srv/kubernetes/cri_auth_config.yaml >/dev/null"
minikube -p "${CTX}" ssh -- "sudo ctr -n k8s.io images pull --platform linux/arm64 docker.io/library/postgres:18-alpine >/dev/null"
podman pull --arch arm64 docker.io/rustfs/rustfs:1.0.3 >/dev/null
podman save docker.io/rustfs/rustfs:1.0.3 | minikube -p "${CTX}" image load -

log "Deploying ate-system namespace, PodMonitoring CRD stub, and RustFS (S3 snapshot store)..."
kubectl --context="${CTX}" apply -f "${SUBSTRATE_DIR}/manifests/ate-install/ate-system-namespace.yaml"
kubectl --context="${CTX}" apply -f "${SUBSTRATE_DIR}/manifests/ate-install/kind/rustfs.yaml"
kubectl --context="${CTX}" set image deployment/rustfs -n ate-system rustfs=docker.io/rustfs/rustfs:1.0.3
kubectl --context="${CTX}" apply -f - >/dev/null <<'EOF'
apiVersion: apiextensions.k8s.io/v1
kind: CustomResourceDefinition
metadata:
  name: podmonitorings.monitoring.googleapis.com
spec:
  group: monitoring.googleapis.com
  names:
    kind: PodMonitoring
    plural: podmonitorings
    singular: podmonitoring
  scope: Namespaced
  versions:
    - name: v1
      served: true
      storage: true
      schema:
        openAPIV3Schema:
          type: object
          x-kubernetes-preserve-unknown-fields: true
EOF

cd "${SUBSTRATE_DIR}"

IMAGE_FLAGS=(--context="${CTX}" --image-repo="ghcr.io/agent-substrate/substrate" --image-tag="${SUBSTRATE_TAG}")

log "Deploying PodCertificateController..."
go run ./cmd/ate-setup deploy podcertificate-controller "${IMAGE_FLAGS[@]}" --rollout-timeout=3m

log "Deploying PostgreSQL (and scaling requests for 2-CPU Minikube)..."
go run ./cmd/ate-setup deploy postgres "${IMAGE_FLAGS[@]}" --rollout-timeout=20s || true
kubectl --context="${CTX}" patch statefulset postgres -n ate-system --type='json' \
  -p='[{"op":"replace","path":"/spec/template/spec/containers/0/resources","value":{"requests":{"cpu":"100m","memory":"256Mi"},"limits":{"cpu":"1","memory":"512Mi"}}}]'
kubectl --context="${CTX}" set image statefulset/postgres -n ate-system postgres=docker.io/library/postgres:18-alpine tls-reloader=docker.io/library/postgres:18-alpine
kubectl --context="${CTX}" delete pod postgres-0 -n ate-system --ignore-not-found=true >/dev/null
kubectl --context="${CTX}" wait --for=condition=Ready pod/postgres-0 -n ate-system --timeout=180s

log "Deploying SandboxConfig..."
go run ./cmd/ate-setup deploy sandboxconfig "${IMAGE_FLAGS[@]}" --sandbox-classes=gvisor

log "Deploying Agent Substrate ${SUBSTRATE_TAG} (ate-system)..."
# Background helper: ate-setup re-applies postgres (2 CPUs) and default GCS objectstore-plugin.
# Patch postgres down to 100m CPU and switch objectstore-plugin to in-cluster RustFS S3 once created.
(
  for _ in $(seq 1 90); do
    if kubectl --context="${CTX}" get pod postgres-0 -n ate-system -o jsonpath='{.spec.containers[0].resources.requests.cpu}' 2>/dev/null | grep -qx "2"; then
      kubectl --context="${CTX}" patch statefulset postgres -n ate-system --type='json' \
        -p='[{"op":"replace","path":"/spec/template/spec/containers/0/resources","value":{"requests":{"cpu":"100m","memory":"256Mi"},"limits":{"cpu":"1","memory":"512Mi"}}}]' >/dev/null 2>&1 || true
      kubectl --context="${CTX}" set image statefulset/postgres -n ate-system postgres=docker.io/library/postgres:18-alpine tls-reloader=docker.io/library/postgres:18-alpine >/dev/null 2>&1 || true
      kubectl --context="${CTX}" delete pod postgres-0 -n ate-system >/dev/null 2>&1 || true
    fi
    for res in deployment/ate-api-server daemonset/atelet; do
      if kubectl --context="${CTX}" get "${res}" -n ate-system >/dev/null 2>&1; then
        kubectl --context="${CTX}" set env -n ate-system "${res}" -c objectstore-plugin \
          ATE_STORAGE_BACKEND=s3 \
          AWS_REGION=us-east-1 \
          AWS_ENDPOINT_URL="http://rustfs.ate-system.svc:9000" \
          AWS_S3_USE_PATH_STYLE=true \
          AWS_ACCESS_KEY_ID=rustfsadmin \
          AWS_SECRET_ACCESS_KEY=rustfsadmin >/dev/null 2>&1 || true
      fi
    done
    sleep 3
  done
) &
PATCH_PID=$!
trap 'kill ${PATCH_PID} 2>/dev/null || true' EXIT

go run ./cmd/ate-setup deploy ate-system \
  "${IMAGE_FLAGS[@]}" \
  --sandbox-classes=gvisor \
  --credential-provider='{"name":"k8s.io"}' \
  --ingress-allowed-spiffe-ids="spiffe://cluster.local/ns/ax-system/sa/ax-server" \
  --ateapi-authz-bootstrap-owners="system:serviceaccount:ax-system:ax-server,system:serviceaccount:ate-system:ate-client" \
  --snapshot-location="s3://ate-snapshots/" \
  --snapshot-transfer-gsa-name="unused" \
  --ateapi-expected-jwt-issuer="https://kubernetes.default.svc.cluster.local" \
  --gcp-project-id="local-poc" \
  --gcp-cluster-name="agent-poc" \
  --gcp-cluster-location="local" \
  --atenet-dataplane=envoy \
  --rollout-timeout=5m

kill "${PATCH_PID}" 2>/dev/null || true

kubectl --context="${CTX}" rollout status deployment/ate-api-server -n ate-system --timeout=180s
kubectl --context="${CTX}" rollout status daemonset/atelet -n ate-system --timeout=180s

log "Agent Substrate ${SUBSTRATE_TAG} deployed cleanly."
