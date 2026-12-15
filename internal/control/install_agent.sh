#!/usr/bin/env bash
set -euo pipefail

SERVER=""
TOKEN=""
INSTALL_ROOT="/usr/local"
DATA_DIR="/var/lib/orbit-console-agent"
SERVICE_USER="orbit-console"
PERMISSIONS_ONLY=false
CHANGES_CONFIRMED=false
PERMISSION_WARNINGS=false
ALLOWED_ROOTS=()

while [[ $# -gt 0 ]]; do
  case "$1" in
    --server) SERVER="${2:-}"; shift 2 ;;
    --token) TOKEN="${2:-}"; shift 2 ;;
    --install-root) INSTALL_ROOT="${2:-}"; shift 2 ;;
    --data-dir) DATA_DIR="${2:-}"; shift 2 ;;
    --service-user) SERVICE_USER="${2:-}"; shift 2 ;;
    --allowed-root) ALLOWED_ROOTS+=("${2:-}"); shift 2 ;;
    --confirm-changes) CHANGES_CONFIRMED=true; shift ;;
    --permissions-only) PERMISSIONS_ONLY=true; shift ;;
    *) echo "unknown argument: $1" >&2; exit 2 ;;
  esac
done

if [[ "$(id -u)" -ne 0 ]]; then
  echo "run this installer as root or with sudo" >&2
  exit 2
fi
if [[ "$CHANGES_CONFIRMED" != true ]]; then
  echo "target machine changes require explicit confirmation; re-run with --confirm-changes" >&2
  exit 2
fi
if [[ "$PERMISSIONS_ONLY" == false ]]; then
  if [[ -z "$SERVER" || -z "$TOKEN" ]]; then
    echo "usage: install-agent.sh --confirm-changes --server https://control.example --token TOKEN [--allowed-root PATH ...]" >&2
    echo "       install-agent.sh --confirm-changes --permissions-only --allowed-root PATH [--service-user USER]" >&2
    exit 2
  fi
  if ! command -v systemctl >/dev/null 2>&1; then
    echo "systemd is required" >&2
    exit 2
  fi
fi

validate_allowed_roots() {
  local root cleaned
  local normalized=()
  for root in "${ALLOWED_ROOTS[@]}"; do
    if [[ -z "$root" || "$root" != /* || "$root" == *$'\n'* ]]; then
      echo "allowed roots must be absolute Linux paths without newlines" >&2
      exit 2
    fi
    cleaned="$(realpath -m -- "$root")"
    if [[ "$cleaned" == "/" ]]; then
      echo "using the filesystem root is not allowed" >&2
      exit 2
    fi
    normalized+=("$cleaned")
  done
  if (( ${#normalized[@]} > 0 )); then
    ALLOWED_ROOTS=("${normalized[@]}")
  fi
}

resolve_setfacl() {
  if command -v setfacl >/dev/null 2>&1; then
    return 0
  fi
  local candidate
  for candidate in /usr/bin/setfacl /bin/setfacl /usr/sbin/setfacl /sbin/setfacl; do
    if [[ -x "$candidate" ]]; then
      PATH="$(dirname "$candidate"):$PATH"
      export PATH
      return 0
    fi
  done
  return 1
}

ensure_setfacl() {
  if resolve_setfacl; then
    return 0
  fi
  echo "setfacl not found; attempting to install the acl package..." >&2
  if command -v apt-get >/dev/null 2>&1; then
    if ! DEBIAN_FRONTEND=noninteractive apt-get update -qq >/dev/null 2>&1; then
      echo "warning: apt-get update failed while preparing acl installation; trying existing package lists" >&2
    fi
    DEBIAN_FRONTEND=noninteractive apt-get install -y -qq acl >&2 || true
  elif command -v dnf >/dev/null 2>&1; then
    dnf install -y acl >&2 || true
  elif command -v yum >/dev/null 2>&1; then
    yum install -y acl >&2 || true
  elif command -v microdnf >/dev/null 2>&1; then
    microdnf install -y acl >&2 || true
  elif command -v zypper >/dev/null 2>&1; then
    zypper --non-interactive install acl >&2 || true
  elif command -v apk >/dev/null 2>&1; then
    apk add --no-cache acl >&2 || true
  else
    echo "no supported package manager found to install acl" >&2
  fi
  if resolve_setfacl; then
    echo "acl package installed; setfacl is now available" >&2
    return 0
  fi
  echo "setfacl is required; install the acl package and retry (automatic installation failed)" >&2
  return 1
}

configure_permissions() {
  if (( ${#ALLOWED_ROOTS[@]} == 0 )); then
    return
  fi
  if ! ensure_setfacl; then
    exit 1
  fi

  local root
  for root in "${ALLOWED_ROOTS[@]}"; do
    if [[ ! -d "$root" ]]; then
      echo "allowed root is not an existing directory: $root" >&2
      exit 1
    fi
    if ! setfacl -R -P -m "u:${SERVICE_USER}:rwX" -- "$root"; then
      PERMISSION_WARNINGS=true
      echo "warning: failed to update ACLs for one or more entries under $root; continuing with access verification" >&2
      echo "check immutable attributes, read-only mounts, and filesystem ACL support for the paths reported above" >&2
    fi
    if ! find -P "$root" -type d -exec setfacl -m "d:u:${SERVICE_USER}:rwx" -- {} +; then
      PERMISSION_WARNINGS=true
      echo "warning: failed to set default ACLs for one or more directories under $root" >&2
    fi
    if command -v runuser >/dev/null 2>&1; then
      if ! runuser -u "$SERVICE_USER" -- sh -c 'test -r "$1" && test -w "$1" && test -x "$1"' sh "$root"; then
        echo "$SERVICE_USER cannot access $root; check parent directory permissions" >&2
        exit 1
      fi
    elif ! su -s /bin/sh "$SERVICE_USER" -c 'test -r "$1" && test -w "$1" && test -x "$1"' sh "$root"; then
      echo "$SERVICE_USER cannot access $root; check parent directory permissions" >&2
      exit 1
    fi
  done
}

validate_allowed_roots

if [[ "$PERMISSIONS_ONLY" == true ]]; then
  if ! id "$SERVICE_USER" >/dev/null 2>&1; then
    echo "service user does not exist: $SERVICE_USER" >&2
    exit 1
  fi
  if (( ${#ALLOWED_ROOTS[@]} == 0 )); then
    echo "--permissions-only requires at least one --allowed-root" >&2
    exit 2
  fi
  configure_permissions
  if [[ "$PERMISSION_WARNINGS" == true ]]; then
    echo "Agent directory permissions updated with warnings for ${#ALLOWED_ROOTS[@]} root(s); review setfacl errors above."
  else
    echo "Agent directory permissions updated for ${#ALLOWED_ROOTS[@]} root(s)."
  fi
  exit 0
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
configure_permissions

if command -v curl >/dev/null 2>&1; then
  curl --fail --location --silent --show-error "$DOWNLOAD_URL" -o "$TMP_BINARY"
elif command -v wget >/dev/null 2>&1; then
  wget -q "$DOWNLOAD_URL" -O "$TMP_BINARY"
else
  echo "curl or wget is required" >&2
  exit 1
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
systemctl enable orbit-console-agent
systemctl restart orbit-console-agent
if (( ${#ALLOWED_ROOTS[@]} > 0 )); then
  if [[ "$PERMISSION_WARNINGS" == true ]]; then
    echo "Configured ACL access for ${#ALLOWED_ROOTS[@]} allowed root(s) with warnings; review setfacl errors above."
  else
    echo "Configured ACL access for ${#ALLOWED_ROOTS[@]} allowed root(s)."
  fi
else
  echo "No allowed roots were supplied; ensure $SERVICE_USER can access the configured backup test directories."
fi
echo "Orbit Console Agent installed and started."
echo "Service: systemctl status orbit-console-agent"
