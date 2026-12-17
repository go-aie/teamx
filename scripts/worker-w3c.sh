#!/bin/sh
# Prepare a separate native acceptance kit. No Go installation on the test device.
set -eu
cd "$(dirname "$0")/.."
os=darwin
case "${1:-}" in
  amd64|arm64) arch=$1 ;;
  linux-amd64|linux-arm64) os=linux; arch=${1#linux-} ;;
  *) echo "usage: $0 amd64|arm64|linux-amd64|linux-arm64" >&2; exit 2 ;;
esac
target=$os-$arch
name=w3c-$target
out="$PWD/dist/worker"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
kit="$tmp/$name"
mkdir "$kit"
node scripts/package-worker.mjs "$target" "$out"
cp "$out/teamx-worker-$target.tar.gz" "$out/teamx-worker-$target.tar.gz.sha256" "$kit/"
cp scripts/worker-w3b2.py "$kit/"
export GOOS="$os" GOARCH="$arch" CGO_ENABLED=0 GOWORK=off
for pkg in builtin/agents/codex internal/collaboration/workerlink cmd/teamx-worker; do
  go test -trimpath -c -o "$kit/${pkg##*/}.test" "./$pkg"
done
cp scripts/worker-w3c-check.sh "$kit/check.sh"
cd "$out"
COPYFILE_DISABLE=1 tar -czf "$name.tar.gz" -C "$tmp" "$name"
shasum -a 256 "$name.tar.gz" | tee "$name.tar.gz.sha256"
