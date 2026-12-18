#!/bin/bash
# Test + cross-compile Command Center for Joseph's Intel Mac.
set -euo pipefail
cd "$(dirname "$0")/.."
export PATH="$HOME/workspace/.tools/go/bin:$PATH"
go vet ./...
go test ./...
mkdir -p dist
GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" \
  -o dist/cyberman-command-center-mac-intel ./cmd/command-center
echo "Built dist/cyberman-command-center-mac-intel"
shasum -a 256 dist/cyberman-command-center-mac-intel 2>/dev/null || sha256sum dist/cyberman-command-center-mac-intel
