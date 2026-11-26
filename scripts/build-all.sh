#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."
mkdir -p bin
(cd web && npm install)
(cd web && npm run build)
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o bin/orbit-console-control-windows-amd64.exe ./cmd/control
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -o bin/orbit-console-agent-windows-amd64.exe ./cmd/agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/orbit-console-control-linux-amd64 ./cmd/control
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o bin/orbit-console-control-linux-arm64 ./cmd/control
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o bin/orbit-console-agent-linux-amd64 ./cmd/agent
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -o bin/orbit-console-agent-linux-arm64 ./cmd/agent
echo "build complete: bin/"
