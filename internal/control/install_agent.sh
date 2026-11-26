#!/usr/bin/env bash
set -euo pipefail

SERVER=""
TOKEN=""
INSTALL_ROOT="/usr/local"
DATA_DIR="/var/lib/orbit-console-agent"
SERVICE_USER="orbit-console"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --server) SERVER="${2:-}"; shift 2 ;;
    --token) TOKEN="${2:-}"; shift 2 ;;
    --install-root) INSTALL_ROOT="${2:-}"; shift 2 ;;
    --data-dir) DATA_DIR="${2:-}"; shift 2 ;;
    --service-user) SERVICE_USER="${2:-}"; shift 2 ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [[ -z "$SERVER" || -z "$TOKEN" ]]; then
  echo "usage: install-agent.sh --server https://control.example --token TOKEN" >&2
  exit 2
fi
if [[ "$(id -u)" -ne 0 ]]; then
  echo "run this installer as root or with sudo" >&2
  exit 2
fi
if ! command -v systemctl >/dev/null 2>&1; then
  echo "systemd is required" >&2
  exit 2
fi

SERVER="${SERVER%/}"
case "$(uname -m)" in
  x86_64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *) echo "unsupported architecture: $(uname -m)" >&2; exit 2 ;;
esac

DOWNLOAD_URL="$SERVER/api/agent/download/$TOKEN?arch=$ARCH"
BIN_DIR="$INSTALL_ROOT/bin"
BIN_PATH="$BIN_DIR/orbit-console-agent"
TMP_BINARY="$DATA_DIR/orbit-console-agent.download"

if ! getent group "$SERVICE_USER" >/dev/null 2>&1; then
  groupadd --system "$SERVICE_USER"
fi
if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  useradd --system --gid "$SERVICE_USER" --home-dir "$DATA_DIR" --shell /usr/sbin/nologin "$SERVICE_USER"
fi
install -d -o "$SERVICE_USER" -g "$SERVICE_USER" "$DATA_DIR"
install -d "$BIN_DIR"

if command -v curl >/dev/null 2>&1; then
  curl --fail --location --silent --show-error "$DOWNLOAD_URL" -o "$TMP_BINARY"
elif command -v wget >/dev/null 2>&1; then
  wget -q "$DOWNLOAD_URL" -O "$TMP_BINARY"
else
  echo "curl or wget is required" >&2
  exit 2
fi
chmod 0755 "$TMP_BINARY"
install -m 0755 "$TMP_BINARY" "$BIN_PATH"
rm -f "$TMP_BINARY"

escape_systemd() {
  printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'
}

cat > /etc/systemd/system/orbit-console-agent.service <<EOF
[Unit]
Description=Orbit Console Agent
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$SERVICE_USER
Group=$SERVICE_USER
ExecStart=$(escape_systemd "$BIN_PATH") -server "$(escape_systemd "$SERVER")" -token "$(escape_systemd "$TOKEN")" -state "$(escape_systemd "$DATA_DIR/state.json")"
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
systemctl enable --now orbit-console-agent
echo "Orbit Console Agent installed and started."
echo "Service: systemctl status orbit-console-agent"
echo "Ensure $SERVICE_USER can access the configured backup test directories."
