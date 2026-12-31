.PHONY: web build build-pro release license-sign install init uninstall check clean

-include .chartrun-license.env

BIN_DIR        := bin
BINARY         := $(BIN_DIR)/chartrun
INSTALL_DIR    ?= $(shell if [ -d /opt/homebrew/bin ] && [ -w /opt/homebrew/bin ]; then echo /opt/homebrew/bin; elif [ -d /usr/local/bin ] && [ -w /usr/local/bin ]; then echo /usr/local/bin; else echo "$(HOME)/.local/bin"; fi)
BUILD_DATE     ?= $(shell date -u +%Y-%m-%d)
VERSION        ?= $(shell git describe --tags --exact-match 2>/dev/null || echo v0.1.0)
LICENSE_PUBKEY ?=
TIER           ?= pro_perpetual
FEATURES       ?= *
PRO_PKG        := github.com/pandanrain/chartrun/internal/pro

# Build embedded React console (skips npm install when node_modules already exists)
web:
	cd web && ([ -d node_modules ] || npm install) && npm run build

# Build unified single binary for local development (accepts external test public keys)
build:
	mkdir -p $(BIN_DIR)
	CGO_ENABLED=1 go build -ldflags "-X main.version=$(VERSION)" -o $(BINARY) ./cmd/chartrun

# Alias for backward compatibility
build-pro: build

# Hardened production release build: strips symbols/paths, pins Ed25519 public key, and embeds BuildDate
release: web
	@test -n "$(LICENSE_PUBKEY)" || (echo "Error: LICENSE_PUBKEY is required for release builds. Example: make release LICENSE_PUBKEY=<base64_ed25519_pubkey>" >&2; exit 1)
	mkdir -p $(BIN_DIR)
	CGO_ENABLED=1 go build -trimpath \
		-ldflags "-s -w -X main.version=$(VERSION) -X $(PRO_PKG).BuiltinPublicKeyB64=$(LICENSE_PUBKEY) -X $(PRO_PKG).BuildDate=$(BUILD_DATE)" \
		-o $(BINARY) ./cmd/chartrun
	@echo "Built hardened release binary -> $(BINARY) (Version=$(VERSION), BuildDate=$(BUILD_DATE), BuiltinPublicKey pinned)"

# Sign an offline Pro license using CHARTRUN_LICENSE_PRIVKEY from .chartrun-license.env
# Usage: make license-sign CUSTOMER="Acme Corp" [TIER=pro_perpetual] [FEATURES="*"]
license-sign:
	@test -n "$(CHARTRUN_LICENSE_PRIVKEY)" || (echo "Error: CHARTRUN_LICENSE_PRIVKEY is not set (check .chartrun-license.env)." >&2; exit 1)
	@test -n "$(CUSTOMER)" || (echo 'Error: CUSTOMER is required. Example: make license-sign CUSTOMER="Acme Corp"' >&2; exit 1)
	@test -x "$(BINARY)" || $(MAKE) build
	@$(BINARY) license sign \
		--priv "$(CHARTRUN_LICENSE_PRIVKEY)" \
		--customer "$(CUSTOMER)" \
		--tier "$(TIER)" \
		--features "$(FEATURES)"

# Install binary into global PATH (auto-detects /opt/homebrew/bin, /usr/local/bin, or ~/.local/bin)
# Automatically pins LICENSE_PUBKEY from .chartrun-license.env when present so local installs recognize Pro licenses.
install:
	@if [ -n "$(LICENSE_PUBKEY)" ]; then \
		mkdir -p $(BIN_DIR) && \
		CGO_ENABLED=1 go build -trimpath \
			-ldflags "-s -w -X main.version=$(VERSION) -X $(PRO_PKG).BuiltinPublicKeyB64=$(LICENSE_PUBKEY) -X $(PRO_PKG).BuildDate=$(BUILD_DATE)" \
			-o $(BINARY) ./cmd/chartrun; \
	else \
		$(MAKE) build; \
	fi
	mkdir -p "$(INSTALL_DIR)"
	install -m 755 $(BINARY) "$(INSTALL_DIR)/chartrun"
	@echo "Installed chartrun -> $(INSTALL_DIR)/chartrun"
	@case ":$$PATH:" in \
		*":$(INSTALL_DIR):"*) ;; \
		*) echo "Note: $(INSTALL_DIR) is not in your PATH. Add: export PATH=\"$(INSTALL_DIR):\$$PATH\"" ;; \
	esac

# One-shot setup: build web + binary, install to global PATH, and run chartrun init
init: web install
	"$(INSTALL_DIR)/chartrun" init

# Clean up server, MCP configs, ~/.chartrun, and global binary
uninstall:
	@if [ -x "$(INSTALL_DIR)/chartrun" ]; then \
		"$(INSTALL_DIR)/chartrun" uninstall && rm -f "$(INSTALL_DIR)/chartrun" && echo "Removed $(INSTALL_DIR)/chartrun"; \
	else \
		echo "chartrun binary not found in $(INSTALL_DIR)"; \
	fi

# Format, vet, and run backend + frontend tests
check:
	gofmt -w cmd ee internal
	go vet ./...
	go test -v -race ./...
	cd web && npm run test && npm run build

clean:
	rm -rf $(BIN_DIR)
