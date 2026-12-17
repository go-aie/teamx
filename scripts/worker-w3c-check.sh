#!/bin/sh
# Run inside the extracted kit on the target device.
set -eu
cd "$(dirname "$0")"
case "$#:${1:-}" in
  0:|1:--offline) ;;
  *) echo "usage: sh check.sh [--offline]" >&2; exit 2 ;;
esac
case "$(uname -s)-$(uname -m)" in
  Linux-x86_64|Linux-aarch64)
    if [ "$(uname -m)" = aarch64 ]; then target=linux-arm64; else target=linux-amd64; fi
    uname -srmo
    test "$(id -u)" != 0 || { echo "Run as an ordinary user" >&2; exit 1; }
    : "${TEAMX_CODEX_BINARY:?Set the absolute path to the native Codex 0.178.0 executable}"
    export TEAMX_TEST_LINUX_SANDBOX=1
    sha256sum -c "teamx-worker-$target.tar.gz.sha256"
    ;;
  Darwin-*)
    arch=$(uname -m)
    if [ "$arch" = x86_64 ]; then
      if [ "$(sysctl -in sysctl.proc_translated)" = 1 ]; then
        echo "Rosetta cannot verify an Intel Mac" >&2
        exit 1
      fi
      arch=amd64
    fi
    target=darwin-$arch
    sw_vers
    shasum -a 256 -c "teamx-worker-$target.tar.gz.sha256"
    ;;
  *) exit 1 ;;
esac
name=teamx-worker-$target
tar -xzf "$name.tar.gz"
"./$name/teamx-worker" version
for probe in codex workerlink teamx-worker; do
  "./$probe.test" -test.v -test.timeout=60s
done
if [ "${1:-}" = --offline ]; then
  echo "Offline checks passed. Login and model preflight skipped."
  exit 0
fi
: "${TEAMX_CODEX_BINARY:?Set the absolute path to the native Codex 0.178.0 executable}"
export TEAMX_CODEX_AUTH="${TEAMX_CODEX_AUTH:-$HOME/.codex/auth.json}"
"./$name/teamx-worker" doctor
