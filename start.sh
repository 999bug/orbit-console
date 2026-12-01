#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"

if [[ ! -f scripts/build-all.sh ]]; then
  echo "[Orbit Console] Build script not found; using prebuilt binaries." >&2
elif command -v go >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
  echo "[Orbit Console] Checking source changes and rebuilding when needed..."
  bash scripts/build-all.sh --startup
else
  echo "[Orbit Console] Go or npm not found; skipping build check and using existing binaries." >&2
fi

case "$(uname -m)" in
  x86_64|amd64) arch="amd64" ;;
  aarch64|arm64) arch="arm64" ;;
  *)
    echo "[Orbit Console] Unsupported architecture: $(uname -m)" >&2
    exit 1
    ;;
esac

control_bin="bin/orbit-console-control-linux-${arch}"
if [[ ! -f "$control_bin" ]]; then
  echo "[Orbit Console] Control binary not found: $control_bin" >&2
  echo "[Orbit Console] Run 'bash scripts/build-all.sh' first." >&2
  exit 1
fi
if [[ ! -x "$control_bin" ]]; then
  chmod +x "$control_bin"
fi

if [[ "${1:-}" == "--lan" ]]; then
  if [[ -z "${2:-}" ]]; then
    echo "[Orbit Console] Usage: ./start.sh --lan <control-host-ip-or-domain>" >&2
    exit 1
  fi
  export ORBITCONSOLE_LISTEN="0.0.0.0:8080"
  export ORBITCONSOLE_PUBLIC_URL="http://$2:8080"
fi

export ORBITCONSOLE_LISTEN="${ORBITCONSOLE_LISTEN:-127.0.0.1:8080}"
export ORBITCONSOLE_PUBLIC_URL="${ORBITCONSOLE_PUBLIC_URL:-http://127.0.0.1:8080}"
export ORBITCONSOLE_DATA_DIR="${ORBITCONSOLE_DATA_DIR:-./data}"
export ORBITCONSOLE_AGENT_BIN_DIR="${ORBITCONSOLE_AGENT_BIN_DIR:-./bin}"
export ORBITCONSOLE_ADMIN_USERNAME="${ORBITCONSOLE_ADMIN_USERNAME:-admin}"

mkdir -p "$ORBITCONSOLE_DATA_DIR" "$ORBITCONSOLE_AGENT_BIN_DIR"

echo "[Orbit Console] Starting at $ORBITCONSOLE_PUBLIC_URL"
echo "[Orbit Console] Remote Agents must be able to reach this URL; 127.0.0.1 and localhost only work on this machine."
echo "[Orbit Console] Press Ctrl+C to stop."
if [[ -n "${ORBITCONSOLE_ADMIN_PASSWORD:-}" ]]; then
  echo "[Orbit Console] Initial admin: $ORBITCONSOLE_ADMIN_USERNAME"
else
  echo "[Orbit Console] If this is the first startup, check the log below for the generated admin password."
fi

exec "$control_bin"
