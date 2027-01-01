# Ibn al-Haytham — developer entry point. Run `make help` for targets.

SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
COMMIT  ?= $(shell git rev-parse --short HEAD 2>/dev/null || echo none)
LDFLAGS := -s -w \
	-X github.com/forhad-h/haytham-platform/internal/version.Version=$(VERSION) \
	-X github.com/forhad-h/haytham-platform/internal/version.Commit=$(COMMIT)

GO_PKGS      := ./cmd/... ./internal/... ./db/...
BIN_DIR      ?= bin
KIND_CLUSTER   ?= haytham-dev
CILIUM_VERSION ?= ~1.18.0
IMAGE        ?= haytham-orchestrator:dev

.PHONY: help
help: ## Show this help
	@grep -hE '^[a-zA-Z0-9_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

## ---- Go ----

.PHONY: build
build: ## Build Go binaries into ./bin
	@mkdir -p $(BIN_DIR)
	CGO_ENABLED=0 go build -trimpath -ldflags '$(LDFLAGS)' -o $(BIN_DIR)/ ./cmd/...

.PHONY: test
test: ## Run Go unit tests with the race detector
	go test -race -count=1 $(GO_PKGS)

.PHONY: lint
lint: ## Lint Go code
	golangci-lint run $(GO_PKGS)

.PHONY: fmt
fmt: ## Format Go code
	golangci-lint fmt $(GO_PKGS)

.PHONY: tidy
tidy: ## Tidy Go modules
	go mod tidy

BENCH_HOSTS ?= 50

.PHONY: kind-bench-up
kind-bench-up: ## Create the 3-node benchmark kind cluster with Cilium
	kind create cluster --config deploy/kind/cluster-bench.yaml
	$(MAKE) cilium-install

.PHONY: bench
bench: build ## Time BENCH_HOSTS hosts to ready on the current cluster (cold), then again with images cached
	$(BIN_DIR)/haytham-orchestrator bench --hosts $(BENCH_HOSTS) --policy-engine cilium --json bench-cold.json
	$(BIN_DIR)/haytham-orchestrator bench --hosts $(BENCH_HOSTS) --policy-engine cilium --prepull --json bench-warm.json

TRAFFIC_IMAGE ?= haytham-traffic:dev

.PHONY: traffic-image
traffic-image: ## Build the background traffic agent image and load it into the kind cluster
	docker build -f Dockerfile.traffic -t $(TRAFFIC_IMAGE) --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) .
	kind load docker-image $(TRAFFIC_IMAGE) --name $(KIND_CLUSTER)

.PHONY: scenarios-validate
scenarios-validate: ## Check every scenario in ./scenarios against format v1
	go run ./cmd/haytham scenario validate scenarios/*/

.PHONY: obs-validate
obs-validate: ## Check the shared-OpenObserve dashboard and alert definitions parse and carry the fields the importers read
	@for f in infra/observability/dashboards/*.json; do \
		jq -e '.title and (.tabs | type == "array") and ([.tabs[].panels[].queries[].query] | all(type == "string"))' "$$f" >/dev/null \
			|| { echo "dashboard invalid: $$f"; exit 1; }; \
		echo "dashboard ok: $$f"; \
	done
	@for f in infra/observability/alerts/*.json; do \
		jq -e '.name and .stream_type and (.query_condition.sql | type == "string") and (.trigger_condition.period | type == "number")' "$$f" >/dev/null \
			|| { echo "alert invalid: $$f"; exit 1; }; \
		echo "alert ok: $$f"; \
	done

.PHONY: run
run: ## Run the orchestrator locally
	go run ./cmd/haytham-orchestrator serve

.PHONY: image
image: ## Build the orchestrator container image
	docker build -t $(IMAGE) --build-arg VERSION=$(VERSION) --build-arg COMMIT=$(COMMIT) .

## ---- Web ----

.PHONY: web-install
web-install: ## Install web dependencies
	cd web && npm ci

.PHONY: web-lint
web-lint: ## Lint the web app
	cd web && npm run lint

.PHONY: web-typecheck
web-typecheck: ## Type-check the web app
	cd web && npm run typecheck

.PHONY: web-build
web-build: ## Build the web app
	cd web && npm run build

.PHONY: web-e2e
web-e2e: ## Playwright smoke test of the exported dashboard against a mocked API (run web-build first)
	cd web && npm run test:e2e

.PHONY: web-dev
web-dev: ## Run the web app in dev mode against a local orchestrator (make run-web-dev in another shell)
	cd web && NEXT_PUBLIC_HAYTHAM_API=http://127.0.0.1:8080 npm run dev

.PHONY: run-web
run-web: web-build ## Run the orchestrator serving the exported dashboard at http://127.0.0.1:8080
	go run ./cmd/haytham-orchestrator serve --addr 127.0.0.1:8080 --web-dir web/out

.PHONY: run-web-dev
run-web-dev: ## Run the orchestrator with CORS open to `make web-dev`
	go run ./cmd/haytham-orchestrator serve --addr 127.0.0.1:8080 --cors-origin http://localhost:3000

## ---- Local cluster ----

.PHONY: kind-up
kind-up: ## Create the local kind cluster with Cilium as its CNI
	kind get clusters | grep -qx $(KIND_CLUSTER) || kind create cluster --name $(KIND_CLUSTER) --config deploy/kind/cluster.yaml
	$(MAKE) cilium-install
	$(MAKE) access-install

.PHONY: access-install
access-install: ## Install the range access gateway (routes <run>.range.localhost to each run)
	kubectl apply -f deploy/access/gateway.yaml
	kubectl -n haytham-access rollout status deployment/haytham-gateway --timeout=300s

.PHONY: cilium-install
cilium-install: ## Install Cilium into the current cluster and wait for nodes to be ready
	helm repo add cilium https://helm.cilium.io/ --force-update >/dev/null
	helm upgrade --install cilium cilium/cilium --version '$(CILIUM_VERSION)' \
		--namespace kube-system -f deploy/cilium/values-kind.yaml
	kubectl -n kube-system rollout status daemonset/cilium --timeout=300s
	kubectl wait --for=condition=Ready nodes --all --timeout=300s

.PHONY: keycloak-up
keycloak-up: ## Start the dev Keycloak (realm haytham; users instructor1, trainee1, trainee2) on :8180
	docker compose -f deploy/keycloak/compose.yaml up -d

.PHONY: keycloak-down
keycloak-down: ## Stop the dev Keycloak
	docker compose -f deploy/keycloak/compose.yaml down

.PHONY: run-web-oidc
run-web-oidc: web-build ## Run orchestrator + dashboard with Keycloak login (make keycloak-up first)
	go run ./cmd/haytham-orchestrator serve --addr 127.0.0.1:8080 --web-dir web/out \
		--auth oidc --oidc-issuer http://localhost:8180/realms/haytham

.PHONY: temporal-up
temporal-up: ## Run a Temporal dev server on :7233 (UI on :8233); needs the temporal CLI
	temporal server start-dev --headless

.PHONY: run-web-temporal
run-web-temporal: web-build ## Run orchestrator + dashboard with the durable lifecycle (make temporal-up first)
	go run ./cmd/haytham-orchestrator serve --addr 127.0.0.1:8080 --web-dir web/out --temporal-address 127.0.0.1:7233

# Pinned: from v1.6 KubeVirt mounts containerDisks as Kubernetes image volumes, which kind's containerd does not
# serve ("failed to find disk file from ImageVolume" with v1.10 in CI). v1.5 uses the classic containerDisk path.
KUBEVIRT_VERSION ?= v1.5.2

.PHONY: kubevirt-install
kubevirt-install: ## Install KubeVirt (software emulation when the node has no /dev/kvm)
	@# Server-side apply: the KubeVirt CRD is too large for kubectl's last-applied annotation.
	kubectl apply --server-side -f https://github.com/kubevirt/kubevirt/releases/download/$(KUBEVIRT_VERSION)/kubevirt-operator.yaml
	kubectl apply --server-side -f https://github.com/kubevirt/kubevirt/releases/download/$(KUBEVIRT_VERSION)/kubevirt-cr.yaml
	@if ! docker exec $(KIND_CLUSTER)-control-plane test -e /dev/kvm 2>/dev/null; then \
		echo "no /dev/kvm on the kind node: enabling software emulation"; \
		kubectl -n kubevirt patch kubevirt kubevirt --type=merge -p '{"spec":{"configuration":{"developerConfiguration":{"useEmulation":true}}}}'; \
	fi
	kubectl -n kubevirt wait kubevirt kubevirt --for=condition=Available --timeout=600s

.PHONY: kind-down
kind-down: ## Delete the local kind cluster
	kind delete cluster --name $(KIND_CLUSTER)

.PHONY: helm-lint
helm-lint: ## Lint and render the orchestrator and image-policy Helm charts
	helm lint deploy/helm/haytham
	helm template haytham deploy/helm/haytham >/dev/null
	helm lint deploy/helm/image-policy
	helm template image-policy deploy/helm/image-policy >/dev/null

## ---- Aggregate ----

.PHONY: check
check: lint test build web-lint web-typecheck web-build ## Everything CI runs, except the kind e2e

.PHONY: clean
clean: ## Remove build output
	rm -rf $(BIN_DIR) web/.next web/out
