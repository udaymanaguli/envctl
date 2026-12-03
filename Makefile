IMG ?= ghcr.io/udaymanaguli/envctl:dev
VERSION ?= dev

.PHONY: help
help: ## Show targets
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-14s %s\n", $$1, $$2}'

.PHONY: tidy
tidy: ## Resolve dependencies and write go.sum
	go mod tidy

.PHONY: fmt
fmt: ## Format code
	gofmt -s -w .

.PHONY: vet
vet: ## Static checks
	go vet ./...

.PHONY: test
test: ## Unit tests
	go test ./... -race -cover

.PHONY: build
build: ## Build manager and CLI into ./bin
	go build -o bin/manager ./cmd/manager
	go build -ldflags "-X main.version=$(VERSION)" -o bin/envctl ./cmd/envctl

.PHONY: sync-crd
sync-crd: ## Copy the CRD into the Helm chart
	cp config/crd/platform.envctl.io_devenvironments.yaml charts/envctl/crds/

.PHONY: helm-lint
helm-lint: ## Lint the Helm chart
	helm lint charts/envctl

.PHONY: docker-build
docker-build: ## Build the controller image
	docker build -t $(IMG) .

.PHONY: kind-up
kind-up: ## Create kind cluster (Calico), build image, install chart
	IMG=$(IMG) ./hack/setup.sh

.PHONY: e2e
e2e: ## Run the end-to-end smoke test against the current cluster
	./hack/e2e.sh

.PHONY: kind-down
kind-down: ## Delete the kind cluster
	kind delete cluster --name envctl
