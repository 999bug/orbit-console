#!/usr/bin/env bash
set -euo pipefail

SERVER=""
TOKEN=""
WORKER_NAME=""
WORKER_ID=""
WORKER_VERSION=""
INSTALL_ROOT="/opt/orbit-console"
DATA_ROOT="/var/lib/orbit-console-worker"
SERVICE_USER="orbit-worker"
PLATFORM="apache"
CAPABILITIES="kudu,hdfs,hive,hbase"
JAR_SHA256=""
PREBUILT_JAR=""
CHANGES_CONFIRMED=false

while [[ $# -gt 0 ]]; do
  case "$1" in
    --confirm-changes) CHANGES_CONFIRMED=true; shift ;;
    --server) SERVER="${2:-}"; shift 2 ;;
    --token) TOKEN="${2:-}"; shift 2 ;;
    --name) WORKER_NAME="${2:-}"; shift 2 ;;
    --worker-id) WORKER_ID="${2:-}"; shift 2 ;;
    --worker-version) WORKER_VERSION="${2:-}"; shift 2 ;;
    --install-root) INSTALL_ROOT="${2:-}"; shift 2 ;;
    --data-root) DATA_ROOT="${2:-}"; shift 2 ;;
    --service-user) SERVICE_USER="${2:-}"; shift 2 ;;
    --platform) PLATFORM="${2:-}"; shift 2 ;;
    --capabilities) CAPABILITIES="${2:-}"; shift 2 ;;
    --jar-sha256) JAR_SHA256="${2:-}"; shift 2 ;;
    --prebuilt-jar) PREBUILT_JAR="${2:-}"; shift 2 ;;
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
if [[ -z "$SERVER" || -z "$TOKEN" || -z "$WORKER_NAME" || ! "$WORKER_ID" =~ ^[0-9]+$ ]]; then
  echo "usage: install-worker.sh --confirm-changes --server URL --token TOKEN --name NAME --worker-id ID [--worker-version VERSION] [--install-root PATH] [--jar-sha256 SHA256] [--prebuilt-jar PATH]" >&2
  exit 2
fi
if [[ "$SERVER" != http://* && "$SERVER" != https://* || "$SERVER" == *$'\n'* || "$WORKER_NAME" == *$'\n'* ]]; then
  echo "server must be an HTTP(S) URL and worker settings must not contain newlines" >&2
  exit 2
fi
if [[ "$INSTALL_ROOT" != /* || "$DATA_ROOT" != /* || "$INSTALL_ROOT" == *$'\n'* || "$DATA_ROOT" == *$'\n'* ]]; then
  echo "install and data roots must be absolute Linux paths without newlines" >&2
  exit 2
fi
if [[ -n "$JAR_SHA256" ]]; then
  JAR_SHA256="$(printf '%s' "$JAR_SHA256" | tr '[:upper:]' '[:lower:]')"
  if [[ ! "$JAR_SHA256" =~ ^[0-9a-f]{64}$ ]]; then
    echo "--jar-sha256 must be a 64-character hex SHA-256 digest" >&2
    exit 2
  fi
  if ! command -v sha256sum >/dev/null 2>&1 && ! command -v openssl >/dev/null 2>&1; then
    echo "sha256sum or openssl is required to verify Worker JAR checksum" >&2
    exit 2
  fi
fi
if [[ -n "$PREBUILT_JAR" ]]; then
  if [[ "$PREBUILT_JAR" != /* || "$PREBUILT_JAR" == *$'\n'* ]]; then
    echo "--prebuilt-jar must be an absolute Linux path without newlines" >&2
    exit 2
  fi
  if [[ -z "$JAR_SHA256" ]]; then
    echo "--prebuilt-jar requires --jar-sha256 for verification" >&2
    exit 2
  fi
fi
case "$PLATFORM" in
  apache|cdh6|cdp7|fi6.5.1) ;;
  *) echo "unsupported worker platform: $PLATFORM" >&2; exit 2 ;;
esac
if [[ -z "$CAPABILITIES" || "$CAPABILITIES" == *$'\n'* ]]; then
  echo "invalid worker capabilities" >&2
  exit 2
fi
for command in systemctl curl getent groupadd useradd install mktemp; do
  if ! command -v "$command" >/dev/null 2>&1; then
    echo "$command is required; install systemd, curl and Java 17 or newer before retrying" >&2
    exit 2
  fi
done

java_candidates=()
declare -A seen_java_candidates=()
add_java_candidate() {
  local candidate="$1"
  [[ -x "$candidate" ]] || return 0
  if [[ -z "${seen_java_candidates[$candidate]:-}" ]]; then
    seen_java_candidates["$candidate"]=1
    java_candidates+=("$candidate")
  fi
}

if [[ -n "${JAVA_HOME:-}" ]]; then
  add_java_candidate "$JAVA_HOME/bin/java"
fi
java_on_path="$(command -v java || true)"
if [[ -n "$java_on_path" ]]; then
  add_java_candidate "$java_on_path"
fi
shopt -s nullglob
for candidate in /usr/lib/jvm/*/bin/java /usr/java/*/bin/java /opt/*/bin/java /usr/local/openjdk-*/bin/java; do
  add_java_candidate "$candidate"
done
shopt -u nullglob

JAVA_BIN=""
JAVA_MAJOR=0
if (( ${#java_candidates[@]} > 0 )); then
  for candidate in "${java_candidates[@]}"; do
    version_output="$("$candidate" -version 2>&1)" || continue
    if [[ "$version_output" =~ \"([0-9]+)(\.[0-9]+)? ]]; then
      major="${BASH_REMATCH[1]}"
      minor="${BASH_REMATCH[2]:-}"
      if [[ "$major" == 1 && -n "$minor" ]]; then
        major="${minor#.}"
      fi
    elif [[ "$version_output" =~ openjdk[[:space:]]+([0-9]+) ]]; then
      major="${BASH_REMATCH[1]}"
    else
      continue
    fi
    if (( major > 21 )); then
      continue
    fi
    if (( major == 17 || major == 21 )); then
      JAVA_BIN="$candidate"
      JAVA_MAJOR="$major"
      break
    fi
  done
fi
if (( JAVA_MAJOR == 0 )); then
  echo "Java 17 or 21 is required; Java 24+ is not supported by the Kudu client (Subject.getSubject). Checked: ${java_candidates[*]:-none}" >&2
  exit 2
fi
printf 'Using Java %s: %s\n' "$JAVA_MAJOR" "$JAVA_BIN"

SERVER="${SERVER%/}"
JAR_PATH="$INSTALL_ROOT/lib/hadoop-worker.jar"
INSTANCE_DIR="$DATA_ROOT/$WORKER_ID"
STATE_FILE="$INSTANCE_DIR/worker-state.json"
ENV_DIR="/etc/orbit-console"
ENV_FILE="$ENV_DIR/worker-$WORKER_ID.env"
SERVICE="orbit-console-worker@$WORKER_ID.service"
DOWNLOAD_URL="$SERVER/api/worker/download?token=$TOKEN"

if ! getent group "$SERVICE_USER" >/dev/null 2>&1; then
  groupadd --system "$SERVICE_USER"
fi
if ! id "$SERVICE_USER" >/dev/null 2>&1; then
  useradd --system --gid "$SERVICE_USER" --home-dir "$DATA_ROOT" --shell /usr/sbin/nologin "$SERVICE_USER"
fi
install -d -m 0755 "$INSTALL_ROOT" "$INSTALL_ROOT/lib" "$ENV_DIR"
install -d -m 0750 -o root -g "$SERVICE_USER" "$ENV_DIR/keytabs"
install -d -m 0750 -o root -g "$SERVICE_USER" "$DATA_ROOT"
install -d -m 0700 -o "$SERVICE_USER" -g "$SERVICE_USER" "$INSTANCE_DIR"

TMP_JAR=""
trap 'if [[ -n "$TMP_JAR" ]]; then rm -f -- "$TMP_JAR"; fi' EXIT

file_sha256() {
  local path="$1"
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum -- "$path" | awk '{print $1}'
  elif command -v openssl >/dev/null 2>&1; then
    openssl dgst -sha256 -r "$path" | awk '{print $1}'
  else
    return 1
  fi
}

jar_matches_expected() {
  local candidate="$1"
  local actual
  if [[ -z "$JAR_SHA256" || ! -f "$candidate" || ! -r "$candidate" || ! -s "$candidate" ]]; then
    return 1
  fi
  if ! actual="$(file_sha256 "$candidate")"; then
    return 1
  fi
  actual="$(printf '%s' "$actual" | tr '[:upper:]' '[:lower:]')"
  [[ "$actual" == "$JAR_SHA256" ]]
}

JAR_READY=false
if [[ -n "$JAR_SHA256" ]]; then
  jar_candidates=()
  if [[ -n "$PREBUILT_JAR" && "$PREBUILT_JAR" != "$JAR_PATH" ]]; then
    jar_candidates+=("$PREBUILT_JAR")
  fi
  jar_candidates+=("$JAR_PATH")
  for candidate in "${jar_candidates[@]}"; do
    if jar_matches_expected "$candidate"; then
      if [[ "$candidate" != "$JAR_PATH" ]]; then
        install -m 0644 "$candidate" "$JAR_PATH"
      else
        chmod 0644 "$JAR_PATH"
      fi
      echo "Pre-staged Worker JAR verified (sha256=$JAR_SHA256); skipping download: $candidate"
      JAR_READY=true
      break
    fi
    if [[ -e "$candidate" ]]; then
      echo "Pre-staged Worker JAR does not match expected checksum; will download: $candidate" >&2
    fi
  done
fi

if [[ "$JAR_READY" != true ]]; then
  TMP_JAR="$(mktemp)"
  curl --fail --location --silent --show-error "$DOWNLOAD_URL" -o "$TMP_JAR"
  if [[ ! -s "$TMP_JAR" ]]; then
    echo "downloaded Worker JAR is empty" >&2
    exit 1
  fi
  if [[ -n "$JAR_SHA256" ]]; then
    actual_sha="$(file_sha256 "$TMP_JAR")" || {
      echo "failed to compute SHA-256 for downloaded Worker JAR" >&2
      exit 1
    }
    actual_sha="$(printf '%s' "$actual_sha" | tr '[:upper:]' '[:lower:]')"
    if [[ "$actual_sha" != "$JAR_SHA256" ]]; then
      echo "downloaded Worker JAR checksum mismatch: expected $JAR_SHA256, got $actual_sha" >&2
      exit 1
    fi
    echo "Downloaded Worker JAR checksum verified (sha256=$JAR_SHA256)."
  fi
  install -m 0644 "$TMP_JAR" "$JAR_PATH"
  rm -f -- "$TMP_JAR"
  TMP_JAR=""
fi

escape_unit() {
  local value="$1"
  value="${value//\\/\\\\}"
  value="${value//\"/\\\"}"
  value="${value//%/%%}"
  printf '%s' "$value"
}

cat > "$ENV_FILE" <<EOF
ORBIT_WORKER_SERVER="$(escape_unit "$SERVER")"
ORBIT_WORKER_ENROLLMENT_TOKEN="$(escape_unit "$TOKEN")"
ORBIT_WORKER_NAME="$(escape_unit "$WORKER_NAME")"
ORBIT_WORKER_VERSION="$(escape_unit "$WORKER_VERSION")"
ORBIT_WORKER_PLATFORM="$(escape_unit "$PLATFORM")"
ORBIT_WORKER_CAPABILITIES="$(escape_unit "$CAPABILITIES")"
ORBIT_WORKER_STATE_FILE="$(escape_unit "$STATE_FILE")"
EOF
chmod 0600 "$ENV_FILE"

cat > /etc/systemd/system/orbit-console-worker@.service <<EOF
[Unit]
Description=Orbit Console Hadoop Worker (%i)
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=$SERVICE_USER
Group=$SERVICE_USER
EnvironmentFile=/etc/orbit-console/worker-%i.env
WorkingDirectory=$(escape_unit "$INSTANCE_DIR")
ExecStart="$(escape_unit "$JAVA_BIN")" -jar "$(escape_unit "$JAR_PATH")"
Restart=on-failure
RestartSec=5
NoNewPrivileges=true
PrivateTmp=true
ProtectSystem=strict
ProtectHome=true
ReadWritePaths="$(escape_unit "$INSTANCE_DIR")"
CapabilityBoundingSet=
AmbientCapabilities=
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6

[Install]
WantedBy=multi-user.target
EOF

systemctl daemon-reload
rm -f "$STATE_FILE"
systemctl enable "$SERVICE" >/dev/null
systemctl restart "$SERVICE"

for ((attempt = 1; attempt <= 60; attempt++)); do
  if ! systemctl is-active --quiet "$SERVICE"; then
    echo "Worker service failed to start; recent logs:" >&2
    systemctl status "$SERVICE" --no-pager --lines 20 >&2 || true
    journalctl -u "$SERVICE" --no-pager --lines 30 >&2 || true
    exit 1
  fi
  if [[ -s "$STATE_FILE" ]]; then
    echo "Orbit Console Worker registered and started."
    echo "Service: systemctl status $SERVICE"
    exit 0
  fi
  sleep 1
done

echo "Worker service did not persist registration credentials within 60 seconds; recent logs:" >&2
journalctl -u "$SERVICE" --no-pager --lines 30 >&2 || true
exit 1
