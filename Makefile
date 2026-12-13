# Academic POC Makefile — Agent Substrate (v1.0.0) + AX (v0.4.0) on Minikube + Podman

.PHONY: build cluster demo clean-k8s teardown

build:
	./build.sh

cluster:
	./build.sh --cluster-only

demo:
	./scripts/demo.sh

clean-k8s:
	kubectl --context=agent-poc delete ns ax-system ate-system --ignore-not-found=true

teardown:
	./teardown.sh
