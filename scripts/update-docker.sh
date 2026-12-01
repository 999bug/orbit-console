#!/usr/bin/env bash
set -euo pipefail

usage() {
  cat <<'EOF' >&2
用法:
  sudo ./update-docker.sh <版本标签> [--yes] [--dry-run]

示例:
  sudo ./update-docker.sh v0.1.2

环境变量:
  CONTAINER       容器名，默认 orbit-console
  IMAGE_REPO      镜像仓库，默认 ghcr.io/999bug/orbit-console
  DATA_DIR        宿主机数据目录，默认 /opt/orbit-console/data
  PORT            宿主机端口，默认 8080
  BACKUP_DIR      备份目录，默认 /var/backups/orbit-console
  PUBLIC_URL      控制服务对外地址；默认从现有容器环境变量读取
  HEALTH_TIMEOUT  健康检查超时秒数，默认 90

说明:
  该脚本适用于部署文档中的单容器、宿主机目录绑定部署。
  使用命名卷、自定义网络或其他 docker run 参数的部署，请按文档手动更新。
EOF
}

VERSION="${1:-}"
if [[ -z "$VERSION" ]]; then
  usage
  exit 2
fi
shift

ASSUME_YES=false
DRY_RUN=false
while [[ $# -gt 0 ]]; do
  case "$1" in
    --yes|-y) ASSUME_YES=true; shift ;;
    --dry-run) DRY_RUN=true; shift ;;
    *) echo "unknown argument: $1" >&2; usage; exit 2 ;;
  esac
done

CONTAINER="${CONTAINER:-orbit-console}"
IMAGE_REPO="${IMAGE_REPO:-ghcr.io/999bug/orbit-console}"
DATA_DIR="${DATA_DIR:-/opt/orbit-console/data}"
PORT="${PORT:-8080}"
BACKUP_DIR="${BACKUP_DIR:-/var/backups/orbit-console}"
HEALTH_TIMEOUT="${HEALTH_TIMEOUT:-90}"
TARGET_IMAGE="$IMAGE_REPO:$VERSION"
PREVIOUS="$CONTAINER-previous"

for command in docker tar date grep sed realpath; do
  if ! command -v "$command" >/dev/null 2>&1; then
    echo "缺少命令: $command" >&2
    exit 2
  fi
done

if ! docker inspect "$CONTAINER" >/dev/null 2>&1; then
  echo "容器不存在: $CONTAINER" >&2
  echo "首次部署请使用部署文档中的 docker run 命令。" >&2
  exit 2
fi

CURRENT_IMAGE="$(docker inspect -f '{{.Config.Image}}' "$CONTAINER")"
if [[ "$CURRENT_IMAGE" == "$TARGET_IMAGE" ]]; then
  echo "容器 $CONTAINER 已在使用 $TARGET_IMAGE，无需更新。"
  exit 0
fi

if [[ ! -d "$DATA_DIR" ]]; then
  echo "数据目录不存在: $DATA_DIR" >&2
  echo "如果使用命名卷，请按部署文档手动更新。" >&2
  exit 2
fi

if [[ ! -r "$DATA_DIR" || ! -x "$DATA_DIR" ]]; then
  echo "无法读取数据目录: $DATA_DIR；请使用 sudo 运行。" >&2
  exit 2
fi

PUBLIC_URL_WAS_SET=false
if [[ -n "${PUBLIC_URL:-}" ]]; then
  PUBLIC_URL_WAS_SET=true
else
  PUBLIC_URL="$(docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$CONTAINER" | sed -n 's/^ORBITCONSOLE_PUBLIC_URL=//p' | tail -n1)"
fi
if [[ -z "$PUBLIC_URL" ]]; then
  echo "无法确定 PUBLIC_URL；请设置 PUBLIC_URL 环境变量后重试。" >&2
  exit 2
fi

DATA_REAL="$(realpath -m "$DATA_DIR")"
BACKUP_REAL="$(realpath -m "$BACKUP_DIR")"
if [[ "$BACKUP_REAL" == "$DATA_REAL"/* ]]; then
  echo "BACKUP_DIR 必须位于 DATA_DIR 之外: $BACKUP_DIR" >&2
  exit 2
fi

ENV_FILE="$(mktemp)"
chmod 600 "$ENV_FILE"
cleanup() { rm -f "$ENV_FILE" "$ENV_FILE.tmp"; }
trap cleanup EXIT

docker inspect -f '{{range .Config.Env}}{{println .}}{{end}}' "$CONTAINER" \
  | grep -v -E '^(PATH|HOSTNAME|HOME|TERM)=' > "$ENV_FILE" || true

if $PUBLIC_URL_WAS_SET; then
  grep -v '^ORBITCONSOLE_PUBLIC_URL=' "$ENV_FILE" > "$ENV_FILE.tmp" || true
  mv "$ENV_FILE.tmp" "$ENV_FILE"
  printf 'ORBITCONSOLE_PUBLIC_URL=%s\n' "$PUBLIC_URL" >> "$ENV_FILE"
fi

BACKUP_FILE="$BACKUP_DIR/orbit-console-data-$(date +%Y%m%d-%H%M%S).tar.gz"

run_args=(run -d --name "$CONTAINER" --restart unless-stopped -p "$PORT:8080" -v "$DATA_DIR:/data")
if [[ -s "$ENV_FILE" ]]; then
  run_args+=(--env-file "$ENV_FILE")
fi
run_args+=("$TARGET_IMAGE")

print_cmd() {
  printf '  docker'
  printf ' %q' "$@"
  printf '\n'
}

if $DRY_RUN; then
  echo "将更新: $CONTAINER"
  echo "  当前镜像: $CURRENT_IMAGE"
  echo "  目标镜像: $TARGET_IMAGE"
  echo "  数据目录: $DATA_DIR"
  echo "  备份文件: $BACKUP_FILE"
  echo "命令:"
  echo "  docker pull $TARGET_IMAGE"
  echo "  docker stop -t 30 $CONTAINER"
  echo "  tar -C $(dirname "$DATA_DIR") -czf $BACKUP_FILE $(basename "$DATA_DIR")"
  echo "  docker rm -f $PREVIOUS"
  echo "  docker rename $CONTAINER $PREVIOUS"
  display_args=("${run_args[@]}")
  for i in "${!display_args[@]}"; do
    if [[ "${display_args[$i]}" == "$ENV_FILE" ]]; then
      display_args[$i]="<preserved-container-env>"
    fi
  done
  print_cmd "${display_args[@]}"
  exit 0
fi

if ! $ASSUME_YES; then
  if [[ ! -t 0 ]]; then
    echo "非交互环境请加 --yes。" >&2
    exit 2
  fi
  read -r -p "确认更新 $CONTAINER 到 $TARGET_IMAGE？[y/N] " answer
  [[ "$answer" =~ ^[Yy]$ ]] || { echo "已取消。"; exit 1; }
fi

echo "拉取 $TARGET_IMAGE ..."
docker pull "$TARGET_IMAGE"

echo "停止 $CONTAINER ..."
docker stop -t 30 "$CONTAINER" >/dev/null

echo "备份 $DATA_DIR 到 $BACKUP_FILE ..."
mkdir -p "$BACKUP_DIR"
chmod 700 "$BACKUP_DIR"
if ! tar -C "$(dirname "$DATA_DIR")" -czf "$BACKUP_FILE" "$(basename "$DATA_DIR")"; then
  echo "备份失败，重新启动旧容器。" >&2
  docker start "$CONTAINER" >/dev/null 2>&1 || true
  exit 1
fi
chmod 600 "$BACKUP_FILE"

echo "保留旧容器为 $PREVIOUS ..."
docker rm -f "$PREVIOUS" >/dev/null 2>&1 || true
if ! docker rename "$CONTAINER" "$PREVIOUS"; then
  echo "无法重命名旧容器，重新启动旧容器。" >&2
  docker start "$CONTAINER" >/dev/null 2>&1 || true
  exit 1
fi

echo "启动新容器 ..."
if ! docker "${run_args[@]}" >/dev/null; then
  echo "新容器启动失败，恢复旧容器。" >&2
  docker rename "$PREVIOUS" "$CONTAINER" >/dev/null 2>&1 || true
  docker start "$CONTAINER" >/dev/null 2>&1 || true
  exit 1
fi

echo "等待健康检查（最长 ${HEALTH_TIMEOUT}s）..."
deadline=$((SECONDS + HEALTH_TIMEOUT))
status=""
while (( SECONDS < deadline )); do
  status="$(docker inspect -f '{{if .State.Health}}{{.State.Health.Status}}{{else}}{{.State.Status}}{{end}}' "$CONTAINER" 2>/dev/null || true)"
  case "$status" in
    healthy|running) break ;;
    unhealthy|exited|dead) break ;;
  esac
  sleep 2
done

if [[ "$status" == "healthy" || "$status" == "running" ]]; then
  echo "更新完成: $TARGET_IMAGE"
  echo "备份: $BACKUP_FILE"
  echo "旧容器: $PREVIOUS（确认无误后可删除: docker rm -f $PREVIOUS）"
  exit 0
fi

echo "健康检查失败（状态: ${status:-unknown}）。" >&2
docker logs --tail 100 "$CONTAINER" >&2 || true
echo "恢复旧容器 $PREVIOUS ..." >&2
docker rm -f "$CONTAINER" >/dev/null 2>&1 || true
docker rename "$PREVIOUS" "$CONTAINER" >/dev/null 2>&1 || true
docker start "$CONTAINER" >/dev/null 2>&1 || true
echo "已恢复旧容器。数据备份位于: $BACKUP_FILE" >&2
echo "如果旧版本无法使用新版本迁移过的数据，请先恢复备份：" >&2
echo "  sudo rm -rf '$DATA_DIR'" >&2
echo "  sudo tar -C '$(dirname "$DATA_DIR")' -xzf '$BACKUP_FILE'" >&2
exit 1
