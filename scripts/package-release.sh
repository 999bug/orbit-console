#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "usage: $0 <version> [output-dir]" >&2
  echo "example: $0 v0.1.0 dist" >&2
  exit 2
}

version="${1:-}"
output_dir="${2:-dist}"
[[ -n "$version" ]] || usage
version="${version#v}"

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$repo_root"

mkdir -p "$output_dir"
output_dir="$(cd "$output_dir" && pwd)"

binaries=(
  orbit-console-control-windows-amd64.exe
  orbit-console-agent-windows-amd64.exe
  orbit-console-control-linux-amd64
  orbit-console-control-linux-arm64
  orbit-console-agent-linux-amd64
  orbit-console-agent-linux-arm64
  hadoop-worker.jar
  hadoop-worker-apache.jar
  hadoop-worker-cdh6.jar
  hadoop-worker-cdp7.jar
  hadoop-worker-fi6.5.1.jar
)
for name in "${binaries[@]}"; do
  if [[ ! -f "bin/$name" ]]; then
    echo "missing bin/$name; run 'bash scripts/build-all.sh' and 'make build-worker' first" >&2
    exit 1
  fi
done

stage="$(mktemp -d)"
trap 'rm -rf "$stage"' EXIT

rm -f \
  "$output_dir"/orbit-console_*.zip \
  "$output_dir"/orbit-console_*.tar.gz \
  "$output_dir"/hadoop-worker_*.jar \
  "$output_dir"/SHA256SUMS

copy_common() {
  local dest="$1"
  cp README.md LICENSE "$dest/"
  cp -R docs configs "$dest/"
}

copy_binary() {
  local dest="$1"
  local name="$2"
  cp "bin/$name" "$dest/bin/$name"
  chmod 0755 "$dest/bin/$name"
}

make_zip() {
  local parent="$1"
  local entry="$2"
  local dest="$3"
  if command -v zip >/dev/null 2>&1; then
    (cd "$parent" && zip -qr "$dest" "$entry")
  elif command -v python >/dev/null 2>&1 || command -v python3 >/dev/null 2>&1; then
    local python_bin="python"
    command -v python >/dev/null 2>&1 || python_bin="python3"
    "$python_bin" - "$parent" "$entry" "$dest" <<'PY'
import os
import sys
import zipfile

parent, entry, dest = sys.argv[1], sys.argv[2], sys.argv[3]
source = os.path.join(parent, entry)
with zipfile.ZipFile(dest, "w", zipfile.ZIP_DEFLATED) as archive:
    for root, _, files in os.walk(source):
        for name in sorted(files):
            path = os.path.join(root, name)
            archive.write(path, os.path.join(entry, os.path.relpath(path, source)))
PY
  else
    echo "zip or python is required to build the Windows package" >&2
    exit 1
  fi
}

to_crlf() {
  local file="$1"
  awk '{ sub(/\r$/, ""); printf "%s\r\n", $0 }' "$file" > "$file.tmp"
  mv "$file.tmp" "$file"
}

make_tar() {
  local parent="$1"
  local entry="$2"
  local dest="$3"
  tar -czf "$dest" -C "$parent" "$entry"
}

windows_name="orbit-console_${version}_windows_amd64"
linux_amd64_name="orbit-console_${version}_linux_amd64"
linux_arm64_name="orbit-console_${version}_linux_arm64"
windows_dir="$stage/$windows_name"
linux_amd64_dir="$stage/$linux_amd64_name"
linux_arm64_dir="$stage/$linux_arm64_name"
mkdir -p "$windows_dir/bin" "$linux_amd64_dir/bin" "$linux_arm64_dir/bin"

for dir in "$windows_dir" "$linux_amd64_dir" "$linux_arm64_dir"; do
  copy_common "$dir"
done

cp start.bat stop.bat "$windows_dir/"
chmod 0644 "$windows_dir/start.bat" "$windows_dir/stop.bat"
to_crlf "$windows_dir/start.bat"
to_crlf "$windows_dir/stop.bat"

for name in \
  orbit-console-control-windows-amd64.exe \
  orbit-console-agent-windows-amd64.exe \
  orbit-console-agent-linux-amd64 \
  orbit-console-agent-linux-arm64 \
  hadoop-worker.jar \
  hadoop-worker-apache.jar \
  hadoop-worker-cdh6.jar \
  hadoop-worker-cdp7.jar \
  hadoop-worker-fi6.5.1.jar; do
  copy_binary "$windows_dir" "$name"
done

for arch in amd64 arm64; do
  if [[ "$arch" == "amd64" ]]; then
    dir="$linux_amd64_dir"
  else
    dir="$linux_arm64_dir"
  fi
  cp start.sh "$dir/start.sh"
  chmod 0755 "$dir/start.sh"
  for name in \
    "orbit-console-control-linux-$arch" \
    orbit-console-agent-linux-amd64 \
    orbit-console-agent-linux-arm64 \
    orbit-console-agent-windows-amd64.exe \
    hadoop-worker.jar \
    hadoop-worker-apache.jar \
    hadoop-worker-cdh6.jar \
    hadoop-worker-cdp7.jar \
    hadoop-worker-fi6.5.1.jar; do
    copy_binary "$dir" "$name"
  done
done

make_zip "$stage" "$windows_name" "$output_dir/${windows_name}.zip"
make_tar "$stage" "$linux_amd64_name" "$output_dir/${linux_amd64_name}.tar.gz"
make_tar "$stage" "$linux_arm64_name" "$output_dir/${linux_arm64_name}.tar.gz"
cp bin/hadoop-worker.jar "$output_dir/hadoop-worker_${version}.jar"
for profile in apache cdh6 cdp7 fi6.5.1; do
  cp "bin/hadoop-worker-${profile}.jar" "$output_dir/hadoop-worker_${version}_${profile}.jar"
done

(
  cd "$output_dir"
  sha256sum ./*.zip ./*.tar.gz ./*.jar > SHA256SUMS
)

echo "release packages written to $output_dir:"
ls -lh "$output_dir"
