#!/usr/bin/env bash
# Build Glass Forge: the Windows exe (no console) and a Linux test binary.
set -euo pipefail
cd "$(dirname "$0")"
VERSION="${VERSION:-0.1.0-alpha.5.2}"
test -z "$(gofmt -l .)" || { gofmt -l .; echo "gofmt needed"; exit 1; }
go vet ./...
GOOS=windows GOARCH=amd64 go vet ./...
go test ./...
mkdir -p dist
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui -X main.version=$VERSION" -o dist/Glass-Forge.exe ./cmd/glassforge
CGO_ENABLED=0 go build -trimpath -buildvcs=false -ldflags "-X main.version=$VERSION" -o dist/glassforge-linux ./cmd/glassforge
echo "Glass Forge $VERSION built in dist/"
