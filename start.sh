#!/usr/bin/env bash
set -euo pipefail

cd "$(dirname "${BASH_SOURCE[0]}")"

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

export ORBITCONSOLE_LISTEN="${ORBITCONSOLE_LISTEN:-127.0.0.1:8080}"
export ORBITCONSOLE_PUBLIC_URL="${ORBITCONSOLE_PUBLIC_URL:-http://127.0.0.1:8080}"
export ORBITCONSOLE_DATA_DIR="${ORBITCONSOLE_DATA_DIR:-./data}"
export ORBITCONSOLE_AGENT_BIN_DIR="${ORBITCONSOLE_AGENT_BIN_DIR:-./bin}"
export ORBITCONSOLE_ADMIN_USERNAME="${ORBITCONSOLE_ADMIN_USERNAME:-admin}"

mkdir -p "$ORBITCONSOLE_DATA_DIR" "$ORBITCONSOLE_AGENT_BIN_DIR"

echo "[Orbit Console] Starting at $ORBITCONSOLE_PUBLIC_URL"
echo "[Orbit Console] Press Ctrl+C to stop."
if [[ -n "${ORBITCONSOLE_ADMIN_PASSWORD:-}" ]]; then
  echo "[Orbit Console] Initial admin: $ORBITCONSOLE_ADMIN_USERNAME"
else
  echo "[Orbit Console] If this is the first startup, check the log below for the generated admin password."
fi

exec "$control_bin"
