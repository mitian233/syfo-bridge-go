.PHONY: build test install clean

BIN_DIR ?= bin
INSTALL_DIR ?= $(HOME)/.local/bin

build:
	@mkdir -p $(BIN_DIR)
	go build -o $(BIN_DIR)/syfo-bridge ./cmd/syfo-bridge
	go build -o $(BIN_DIR)/syfo-bridge-mcp ./cmd/syfo-bridge-mcp

test:
	go test -v -race ./...

install: build
	@mkdir -p $(INSTALL_DIR)
	cp $(BIN_DIR)/syfo-bridge $(INSTALL_DIR)/syfo-bridge
	cp $(BIN_DIR)/syfo-bridge-mcp $(INSTALL_DIR)/syfo-bridge-mcp

clean:
	rm -rf $(BIN_DIR)
