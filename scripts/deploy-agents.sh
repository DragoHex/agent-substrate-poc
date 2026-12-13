#!/usr/bin/env bash
# ==============================================================================
# scripts/deploy-agents.sh
#
# Builds ate-researcher and ate-writer (ARM64), pushes them to a tiny in-cluster
# registry:2 (ate-registry.default.svc.cluster.local:5000) so atelet can pull by
# @sha256 digest without external registry auth, stores $OPENROUTER_API_KEY in
# ax-system/openrouter-api-secret (never echoed), and applies Gateways + Tasks.
# ==============================================================================
set -euo pipefail

export PATH="${PWD}/bin:${PATH}"
CTX="agent-poc"

log() { printf "\n\033[1;34m[deploy-agents]\033[0m %s\n" "$*"; }

# 1. Build ARM64 images
log "Building localhost/ate-researcher:poc and localhost/ate-writer:poc..."
podman build --arch arm64 -t localhost/ate-researcher:poc -f agents/researcher/Containerfile .
podman build --arch arm64 -t localhost/ate-writer:poc -f agents/writer/Containerfile .

# 2. Deploy lightweight in-cluster registry:2 (arm64) for atelet @sha256 pulls
log "Ensuring in-cluster registry:2 (ate-registry.default.svc.cluster.local:5000)..."
if ! minikube -p "${CTX}" ssh -- "sudo ctr -n k8s.io images ls -q | grep -q 'library/registry:2'"; then
  minikube -p "${CTX}" ssh -- "sudo ctr -n k8s.io images pull --platform linux/arm64 docker.io/library/registry:2 >/dev/null"
fi
kubectl --context="${CTX}" apply -f - >/dev/null <<'EOF'
apiVersion: apps/v1
kind: Deployment
metadata:
  name: ate-registry
  namespace: default
spec:
  replicas: 1
  selector:
    matchLabels:
      app: ate-registry
  template:
    metadata:
      labels:
        app: ate-registry
    spec:
      containers:
        - name: registry
          image: docker.io/library/registry:2
          imagePullPolicy: IfNotPresent
          ports:
            - containerPort: 5000
          resources:
            requests:
              cpu: "20m"
              memory: "32Mi"
            limits:
              cpu: "200m"
              memory: "96Mi"
---
apiVersion: v1
kind: Service
metadata:
  name: ate-registry
  namespace: default
spec:
  type: NodePort
  selector:
    app: ate-registry
  ports:
    - port: 5000
      targetPort: 5000
      nodePort: 32500
EOF
kubectl --context="${CTX}" rollout status deployment/ate-registry -n default --timeout=90s

# Point atelet's localhost registry replacement at ate-registry.default.svc.cluster.local:5000
if ! kubectl --context="${CTX}" get daemonset/atelet -n ate-system -o jsonpath='{.spec.template.spec.containers[0].args}' | grep -q "localhost-registry-replacement"; then
  log "Configuring atelet --localhost-registry-replacement=ate-registry.default.svc.cluster.local:5000..."
  kubectl --context="${CTX}" patch daemonset atelet -n ate-system --type=json \
    -p='[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--localhost-registry-replacement=ate-registry.default.svc.cluster.local:5000"}]'
  kubectl --context="${CTX}" rollout status daemonset/atelet -n ate-system --timeout=90s
  # Recycle worker pod so it re-registers with the restarted atelet
  kubectl --context="${CTX}" delete pod -n default -l ate.dev/workerpool=ax-pool --ignore-not-found=true >/dev/null 2>&1 || true
  sleep 5
fi

# 3. Push images into in-cluster registry via Minikube NodePort (reachable from Podman VM)
mkdir -p .poc-state
MINIKUBE_IP=$(minikube -p "${CTX}" ip)
for name in ate-researcher ate-writer; do
  log "Pushing localhost/${name}:poc -> ${MINIKUBE_IP}:32500/${name}:poc..."
  podman push --tls-verify=false --digestfile=".poc-state/${name}.digest" \
    "localhost/${name}:poc" "docker://${MINIKUBE_IP}:32500/${name}:poc"
done

RES_DIGEST=$(cat .poc-state/ate-researcher.digest | tr -d '[:space:]')
WRI_DIGEST=$(cat .poc-state/ate-writer.digest | tr -d '[:space:]')
[[ -n "${RES_DIGEST}" && -n "${WRI_DIGEST}" ]] || { echo "Failed to resolve registry digests" >&2; exit 1; }

RES_REF="localhost:5000/ate-researcher@${RES_DIGEST}"
WRI_REF="localhost:5000/ate-writer@${WRI_DIGEST}"
log "Resolved digests: ${RES_REF} | ${WRI_REF}"

# 4. Store OPENROUTER_API_KEY and GEMINI_API_KEY in ax-system Secrets without printing or reading them
if [[ ( -z "${OPENROUTER_API_KEY:-}" || -z "${GEMINI_API_KEY:-}" ) && -f .env ]]; then
  set -a; source .env; set +a
fi
kubectl --context="${CTX}" create secret generic openrouter-api-secret \
  -n ax-system \
  --from-literal=OPENROUTER_API_KEY="${OPENROUTER_API_KEY:-offline-placeholder-key}" \
  --dry-run=client -o yaml | kubectl --context="${CTX}" apply -f - >/dev/null
kubectl --context="${CTX}" label secret openrouter-api-secret -n ax-system ax.io/credential=true --overwrite >/dev/null

kubectl --context="${CTX}" create secret generic gemini-api-secret \
  -n ax-system \
  --from-literal=GEMINI_API_KEY="${GEMINI_API_KEY:-offline-placeholder-key}" \
  --dry-run=client -o yaml | kubectl --context="${CTX}" apply -f - >/dev/null
kubectl --context="${CTX}" label secret gemini-api-secret -n ax-system ax.io/credential=true --overwrite >/dev/null

kubectl --context="${CTX}" patch configmap k8s-credential-provider-namespace-policy \
  -n ate-system --type=merge \
  -p '{"data":{"default":"ax-system"}}' >/dev/null 2>&1 || true

# 5. Apply AX Gateways and Tasks
ax ctx "${CTX}" >/dev/null
ax apply -f manifests/ax/research-gw.yaml
ax apply -f manifests/ax/writer-gw.yaml

ax suspend task research-task >/dev/null 2>&1 || true
ax suspend task writer-task >/dev/null 2>&1 || true
ax delete task research-task >/dev/null 2>&1 || true
ax delete task writer-task >/dev/null 2>&1 || true

sed "s|__RESEARCHER_IMAGE__|${RES_REF}|" manifests/ax/research-task.yaml | ax apply -f -
sed "s|__WRITER_IMAGE__|${WRI_REF}|" manifests/ax/writer-task.yaml | ax apply -f -

log "Gateways and Tasks deployed cleanly."
