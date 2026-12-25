# HarborMaster — developer entrypoint.
# `make help` lists targets. Windows: use Git Bash / WSL, or the
# underlying commands in CONTRIBUTING.md directly.

GO      ?= go
NPM     ?= npm
DOCKER  ?= docker
HELM    ?= helm

VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)

.PHONY: help all build frontend frontend-dev typecheck plugins apps \
        test vet fmt-check lint run docker helm-lint helm-template \
        helm-package clean

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## ' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  %-16s %s\n", $$1, $$2}'

all: build ## Build frontend + binary + plugins (default)

frontend: ## Build the React frontend into frontend/dist (embedded by Go)
	cd frontend && $(NPM) ci --no-audit --no-fund && $(NPM) run build

frontend-dev: ## Vite dev server with HMR (proxies /api to :8080)
	cd frontend && $(NPM) run dev

typecheck: ## TypeScript check (same as CI's frontend job)
	cd frontend && $(NPM) run typecheck

build: frontend plugins ## Full binary build (frontend must exist first: it is embedded)
	$(GO) build -trimpath -o harbormaster ./cmd/harbormaster

plugins: ## Build drydock plugin binaries into plugins/
	$(GO) run ./cmd/tools/buildplugins

apps: ## Generate the builtin app catalog (scripts/apps/apps.yaml -> apps/builtin; gitignored)
	$(GO) run ./cmd/tools/makebuiltinapps

bundles: ## Generate the builtin app bundles (scripts/bundles/bundles.yaml -> bundles/builtin; gitignored)
	$(GO) run ./cmd/tools/makebuiltinbundles

run: build ## Build everything and serve on 127.0.0.1:8080 (auth disabled, loopback only)
	./harbormaster serve --addr 127.0.0.1:8080

test: ## Go test suite
	$(GO) test ./...

vet: ## go vet
	$(GO) vet ./...

fmt-check: ## Fail if any Go file is unformatted
	@files=$$($(GO) fmt ./...); \
	if [ -n "$$files" ]; then echo "gofmt needed:"; echo "$$files"; exit 1; fi

lint: vet fmt-check typecheck ## All static checks (vet + gofmt + tsc)

docker: ## Build the container image (harbormaster:$(VERSION))
	$(DOCKER) build -f deploy/docker/Dockerfile -t harbormaster:$(VERSION) .

helm-lint: ## Lint the Helm chart
	$(HELM) lint deploy/helm/harbormaster

helm-template: ## Render the Helm chart (defaults) to stdout
	$(HELM) template deploy/helm/harbormaster

helm-package: ## Package the Helm chart into dist-chart/
	mkdir -p dist-chart
	$(HELM) package deploy/helm/harbormaster -d dist-chart

clean: ## Remove build outputs (keeps frontend/dist/.gitkeep)
	rm -f harbormaster
	rm -rf dist-chart
	find frontend/dist -mindepth 1 ! -name .gitkeep -exec rm -rf {} +
