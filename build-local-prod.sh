#!/bin/bash
set -euo pipefail

if [ -z "${VERSION:-}" ]; then
  if TAG="$(git describe --exact-match --tags HEAD 2>/dev/null)"; then
    VERSION="${TAG}"
  else
    BASE="$(sed -n 's/^var Version = "\([^"]*\)"/\1/p' internal/version/version.go)"
    SHA="$(git rev-parse --short HEAD 2>/dev/null || true)"
    VERSION="v${BASE}${SHA:++g${SHA}}"
  fi
  if [ -n "$(git status --porcelain 2>/dev/null)" ]; then
    VERSION="${VERSION}.dirty"
  fi
fi

LDFLAGS="-s -w -X github.com/mitian233/syfo-bridge-go/internal/version.Version=${VERSION}"

go build -trimpath -ldflags="${LDFLAGS}" -o ./bin/syfo-bridge-mcp ./cmd/syfo-bridge-mcp
go build -trimpath -ldflags="${LDFLAGS}" -o ./bin/syfo-bridge ./cmd/syfo-bridge
