#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/.."

startup=false
force=false
for arg in "$@"; do
  case "$arg" in
    --startup) startup=true ;;
    --force) force=true ;;
    *) echo "unknown argument: $arg" >&2; exit 2 ;;
  esac
done

mkdir -p bin

build_version="${ORBIT_BUILD_VERSION:-$(date +%Y%m%d.%H%M)-$(git rev-parse --short HEAD 2>/dev/null || echo nogit)}"
agent_ldflags="-X main.version=$build_version"
control_ldflags="-X main.buildVersion=$build_version"
echo "build version: $build_version"

compute_source_stamp() {
  {
    find cmd internal -type f \
      \( \( -name '*.go' ! -name '*_test.go' \) -o -name 'install_*.sh' -o -name 'install_*.ps1' \) \
      ! -path 'internal/control/web/dist/*'
    find web/src -type f
    for file in go.mod go.sum web/package.json web/package-lock.json web/vite.config.ts web/index.html scripts/build-all.sh scripts/build-all.ps1; do
      [[ -f "$file" ]] && echo "$file"
    done
    find web -maxdepth 1 -type f -name 'tsconfig*.json'
  } | LC_ALL=C sort | xargs sha256sum | sha256sum | cut -d' ' -f1
}

stamp_file="bin/.build-stamp.sh"
startup_outputs=(
  bin/orbit-console-control-windows-amd64.exe
  bin/orbit-console-agent-windows-amd64.exe
  bin/orbit-console-control-linux-amd64
  bin/orbit-console-control-linux-arm64
  bin/orbit-console-agent-linux-amd64
  bin/orbit-console-agent-linux-arm64
)

stamp="$(compute_source_stamp)"
if $startup && ! $force; then
  outputs_ready=true
  for output in "${startup_outputs[@]}"; do
    [[ -f "$output" ]] || outputs_ready=false
  done
  if $outputs_ready && [[ -f "$stamp_file" ]] && [[ "$(cat "$stamp_file")" == "$stamp" ]]; then
    echo "Source unchanged since the last build; skipping rebuild."
    exit 0
  fi
fi

(cd web && npm install)
(cd web && npm run build)
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$control_ldflags" -o bin/orbit-console-control-windows-amd64.exe ./cmd/control
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -ldflags "$agent_ldflags" -o bin/orbit-console-agent-windows-amd64.exe ./cmd/agent
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "$control_ldflags" -o bin/orbit-console-control-linux-amd64 ./cmd/control
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags "$control_ldflags" -o bin/orbit-console-control-linux-arm64 ./cmd/control
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "$agent_ldflags" -o bin/orbit-console-agent-linux-amd64 ./cmd/agent
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -ldflags "$agent_ldflags" -o bin/orbit-console-agent-linux-arm64 ./cmd/agent
printf '%s\n' "$stamp" > "$stamp_file"
echo "build complete: bin/"
