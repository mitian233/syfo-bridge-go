.PHONY: build test install install-skill install-pi clean

BIN_DIR ?= bin
INSTALL_DIR ?= $(HOME)/.local/bin
PI_AGENT_DIR ?= $(HOME)/.pi/agent
BASE_VERSION ?= $(shell sed -n 's/^var Version = "\([^"]*\)"/\1/p' internal/version/version.go)
EXACT_TAG := $(shell git describe --exact-match --tags HEAD 2>/dev/null)
GIT_SHA := $(shell git rev-parse --short HEAD 2>/dev/null)
GIT_DIRTY := $(shell git status --porcelain 2>/dev/null)
VERSION ?= $(if $(EXACT_TAG),$(EXACT_TAG)$(if $(GIT_DIRTY),-dirty,),v$(BASE_VERSION)$(if $(GIT_SHA),+g$(GIT_SHA)$(if $(GIT_DIRTY),.dirty,),))
LDFLAGS := -X github.com/mitian233/syfo-bridge-go/internal/version.Version=$(VERSION)

build:
	@mkdir -p $(BIN_DIR)
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/syfo-bridge ./cmd/syfo-bridge
	go build -ldflags "$(LDFLAGS)" -o $(BIN_DIR)/syfo-bridge-mcp ./cmd/syfo-bridge-mcp

test:
	go test -v -race ./...

install: build
	@mkdir -p $(INSTALL_DIR)
	rm -f $(INSTALL_DIR)/syfo-bridge $(INSTALL_DIR)/syfo-bridge-mcp
	cp $(BIN_DIR)/syfo-bridge $(INSTALL_DIR)/syfo-bridge
	cp $(BIN_DIR)/syfo-bridge-mcp $(INSTALL_DIR)/syfo-bridge-mcp

install-skill:
	@mkdir -p "$(HOME)/.agents/skills"
	@test "$(HOME)/.agents/skills/syfo-subagent" -ef "$(CURDIR)/skills/syfo-subagent" || \
		ln -sT "$(CURDIR)/skills/syfo-subagent" "$(HOME)/.agents/skills/syfo-subagent"

install-pi: install-skill
	@mkdir -p "$(PI_AGENT_DIR)/extensions"
	@test "$(PI_AGENT_DIR)/extensions/syfo-subagent.ts" -ef "$(CURDIR)/skills/syfo-subagent/pi.ts" || \
		ln -sT "$(CURDIR)/skills/syfo-subagent/pi.ts" "$(PI_AGENT_DIR)/extensions/syfo-subagent.ts"

clean:
	rm -rf $(BIN_DIR)
