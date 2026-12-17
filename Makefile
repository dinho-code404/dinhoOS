# DinhoOS build orchestration
#
# Toolchain discovery: prefer project-local .toolchain, then PATH.
# No target in this file installs anything on the host.

SHELL := /bin/bash
.DEFAULT_GOAL := help

VERSION      ?= 1.0.1
GO           ?= $(shell command -v go 2>/dev/null || echo $(CURDIR)/.toolchain/go/bin/go)
NPM          ?= $(shell command -v npm 2>/dev/null || echo $(CURDIR)/.toolchain/node/bin/npm)
NODE_BIN     := $(dir $(NPM))
CORE_DIR     := core
WEB_DIR      := frontend
INSTALLER_DIR:= installer
DIST_DIR     := dist
BUILD_DIR    := build

export PATH := $(CURDIR)/.toolchain/go/bin:$(CURDIR)/.toolchain/node/bin:$(PATH)
export GOFLAGS ?= -mod=mod
export CGO_ENABLED ?= 0

.PHONY: help bootstrap tools check-go check-node deps fmt vet lint test test-core test-installer test-web build build-core build-installer build-web web build-all iso iso-verify verify-packages clean dev-core dev-web docs-check security-check

help: ## Show available targets
	@awk 'BEGIN {FS = ":.*## "} /^[a-zA-Z0-9_.-]+:.*## / {printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

bootstrap: tools deps ## Install project-local toolchains + dependencies
	@echo "Bootstrap complete. Run 'make test' and 'make build'."

tools: ## Download project-local Go and Node toolchains
	@./scripts/bootstrap-toolchain.sh

check-go:
	@test -x "$(GO)" || { echo "Go not found. Run 'make tools'."; exit 1; }

check-node:
	@test -x "$(NPM)" || { echo "npm not found. Run 'make tools'."; exit 1; }

deps: check-go check-node ## Resolve backend/frontend dependencies
	cd $(CORE_DIR) && $(GO) mod download
	cd $(INSTALLER_DIR) && $(GO) mod download
	cd $(WEB_DIR) && PATH="$(NODE_BIN):$$PATH" $(NPM) ci --no-audit --no-fund

fmt: ## Format Go and frontend sources
	cd $(CORE_DIR) && $(GO) fmt ./...
	cd $(INSTALLER_DIR) && $(GO) fmt ./...
	cd $(WEB_DIR) && PATH="$(NODE_BIN):$$PATH" $(NPM) run format 2>/dev/null || true

vet: check-go ## Run go vet
	cd $(CORE_DIR) && $(GO) vet ./...
	cd $(INSTALLER_DIR) && $(GO) vet ./...

lint: vet ## Run frontend lint
	cd $(WEB_DIR) && PATH="$(NODE_BIN):$$PATH" $(NPM) run lint

test: test-core test-installer test-web ## Run all automated tests

test-core: check-go ## Run backend tests
	cd $(CORE_DIR) && $(GO) test -race -count=1 ./...

test-installer: check-go ## Run installer tests
	cd $(INSTALLER_DIR) && $(GO) test -race -count=1 ./...

test-web: check-node ## Run frontend typecheck and build
	cd $(WEB_DIR) && PATH="$(NODE_BIN):$$PATH" $(NPM) run typecheck
	cd $(WEB_DIR) && PATH="$(NODE_BIN):$$PATH" $(NPM) run build

build: build-core build-installer build-web ## Build all artifacts (no ISO)

build-core: check-go ## Build dinhoos-core and dinhoos-helper
	mkdir -p $(BUILD_DIR)/bin
	cd $(CORE_DIR) && $(GO) build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o ../$(BUILD_DIR)/bin/dinhoos-core ./cmd/dinhoos-core
	cd $(CORE_DIR) && $(GO) build -trimpath -ldflags "-s -w" -o ../$(BUILD_DIR)/bin/dinhoos-helper ./cmd/dinhoos-helper

build-installer: check-go ## Build the DinhoOS installer
	mkdir -p $(BUILD_DIR)/bin
	cd $(INSTALLER_DIR) && $(GO) build -trimpath -ldflags "-s -w -X main.version=$(VERSION)" -o ../$(BUILD_DIR)/bin/dinhoos-installer ./cmd/dinhoos-installer

build-web: check-node ## Build the dashboard
	cd $(WEB_DIR) && PATH="$(NODE_BIN):$$PATH" $(NPM) run build
	rm -rf $(BUILD_DIR)/web && cp -a $(WEB_DIR)/dist $(BUILD_DIR)/web

build-all: build ## Alias: full non-ISO build

iso: ## Build ISO on Arch Linux (mkarchiso). Use sudo for mkarchiso.
	sudo ./iso/build.sh

iso-verify: ## Verify an existing ISO and its checksum
	./iso/verify.sh $(ISO)

verify-packages: ## Verify ISO package list against Arch Linux repositories
	./iso/scripts/verify-packages.sh

docs-check: ## Check documentation links and required docs
	./scripts/check-docs.sh

security-check: ## Run security-oriented static checks
	./scripts/security-check.sh

clean: ## Remove build artifacts (never removes dist releases without confirmation)
	rm -rf $(BUILD_DIR) $(CORE_DIR)/coverage.out frontend/dist
	@echo "Kept dist/ releases and local toolchains."

dev-core: ## Run core in development mode on :8080
	cd $(CORE_DIR) && DINHOOS_DEV=1 $(GO) run ./cmd/dinhoos-core

dev-web: ## Run Vite dev server on :5173
	cd $(WEB_DIR) && PATH="$(NODE_BIN):$$PATH" $(NPM) run dev
