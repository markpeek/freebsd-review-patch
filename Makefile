GO ?= go
GOFMT ?= gofmt
GOLANGCI_LINT ?= golangci-lint

PREFIX ?= $(HOME)/.local
BINDIR ?= $(PREFIX)/bin
# Skill directories, expanded by the shell so that CODEX_HOME and
# CLAUDE_CONFIG_DIR are honored. Set one to empty to skip that CLI.
CODEX_SKILLS ?= $${CODEX_HOME:-$$HOME/.codex}/skills
CLAUDE_SKILLS ?= $${CLAUDE_CONFIG_DIR:-$$HOME/.claude}/skills

.PHONY: all build fmt fmt-check test test-race vet lint mod-check ci
.PHONY: install install-bin install-skills uninstall install-check

all: build

build:
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/freebsd-review ./cmd/freebsd-review

fmt:
	$(GOFMT) -w cmd internal skills

fmt-check:
	@unformatted=$$($(GOFMT) -l cmd internal skills) || exit $$?; \
	if [ -n "$$unformatted" ]; then \
		printf '%s\n' "$$unformatted"; \
		printf '%s\n' 'Run make fmt to format these files.'; \
		exit 1; \
	fi

test:
	FREEBSD_REVIEW_LIVE_REPO= FREEBSD_REVIEW_LIVE_REVIEWER= $(GO) test ./...

test-race:
	FREEBSD_REVIEW_LIVE_REPO= FREEBSD_REVIEW_LIVE_REVIEWER= $(GO) test -race ./...

vet:
	$(GO) vet ./...

lint:
	$(GOLANGCI_LINT) run --config .golangci.yml ./...

mod-check:
	$(GO) mod tidy -diff
	$(GO) mod verify

ci: fmt-check mod-check vet test-race lint build install-check

INSTALL_ENV = DESTDIR="$(DESTDIR)" BINDIR="$(BINDIR)" \
	CODEX_SKILLS="$(CODEX_SKILLS)" CLAUDE_SKILLS="$(CLAUDE_SKILLS)"

install: install-bin install-skills

install-bin: build
	@$(INSTALL_ENV) sh scripts/install-helper.sh bin

install-skills:
	@$(INSTALL_ENV) sh scripts/install-helper.sh skills

uninstall:
	@$(INSTALL_ENV) sh scripts/install-helper.sh uninstall

install-check: build
	@sh scripts/install-helper.sh check
