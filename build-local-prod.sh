#!/bin/bash

go build -trimpath -ldflags="-s -w" -o ./bin/syfo-bridge-mcp ./cmd/syfo-bridge-mcp
go build -trimpath -ldflags="-s -w" -o ./bin/syfo-bridge ./cmd/syfo-bridge
