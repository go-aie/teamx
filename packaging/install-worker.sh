#!/bin/bash
# Release assembly pins the repository, version and archive digests together.
set -euo pipefail
main() (
  fail() { printf 'TeamX Worker: %s\n' "$*" >&2; exit 1; }
  version='@TEAMX_VERSION@'
  repository='@TEAMX_REPOSITORY@'
  bin_dir="$HOME/.local/bin"
  archive=''
  while (( $# )); do
    case $1 in
      -h|--help)
        echo '安装 TeamX Worker [--bin-dir 绝对目录] [--archive 本机归档]'
        echo '默认安装到 ~/.local/bin。离线安装开发包时需要同名 .sha256 文件。'
        exit 0 ;;
      --archive|--bin-dir)
        [[ $# -ge 2 && -n $2 ]] || fail "$1 缺少参数"
        if [[ $1 == --archive ]]; then archive=$2; else bin_dir=$2; fi
        shift 2 ;;
      *) fail "未知参数 $1" ;;
    esac
  done
  [[ $bin_dir == /* ]] || fail '请为 --bin-dir 指定绝对路径'
  case $(uname -s) in
    Darwin) os=darwin ;;
    Linux) os=linux ;;
    *) fail '只支持 macOS 和 Linux' ;;
  esac
  case $(uname -m) in
    x86_64|amd64) arch=amd64 ;;
    arm64|aarch64) arch=arm64 ;;
    *) fail '只支持 arm64 和 amd64' ;;
  esac
  target="$os-$arch"
  stem="teamx-worker-$target"
  name="$stem.tar.gz"
  if [[ $version == @* ]]; then
    [[ -n $archive ]] || fail '源码脚本仅用于离线安装，请指定 --archive'
    read -r expected filename < "$archive.sha256" || fail '缺少校验文件'
    [[ $filename == "$name" ]] || fail "请使用 $name"
  else
    case $target in
      # @WORKER_DIGESTS@
      *) fail "$version 未发布 $target 的 Worker 安装包" ;;
    esac
  fi
  [[ $expected =~ ^[a-f0-9]{64}$ ]] || fail '无效的 SHA-256'
  dest="$bin_dir/teamx-worker"
  [[ ! -L $dest && ( ! -e $dest || -f $dest ) ]] || fail "请先检查已有路径 $dest"
  mkdir -p "$bin_dir"
  tmp=$(mktemp -d "$bin_dir/.teamx-worker.XXXXXXXX")
  trap 'rm -rf "$tmp"' EXIT
  if [[ -z $archive ]]; then
    curl -fsSL --proto '=https' --proto-redir '=https' \
      "https://github.com/$repository/releases/download/$version/$name" -o "$tmp/package"
  else
    cp -- "$archive" "$tmp/package"
  fi
  if command -v sha256sum >/dev/null; then
    actual=$(sha256sum < "$tmp/package")
  else
    actual=$(shasum -a 256 < "$tmp/package")
  fi
  [[ ${actual%% *} == "$expected" ]] || fail '归档 SHA-256 不匹配'
  binary="$tmp/teamx-worker"
  tar -xOzf "$tmp/package" "$stem/teamx-worker" > "$binary"
  chmod 755 "$binary"
  info=$("$binary" version)
  [[ $version != @* ]] || version='*'
  [[ $info == "teamx-worker "$version" $os/$arch protocol="* ]] || fail '版本或架构不匹配'
  mv -f "$binary" "$dest"
  printf '已安装 %s\n%s\n' "$dest" "$info"
  if [[ $(command -v teamx-worker || true) != "$dest" ]]; then
    printf '请在当前终端运行 export PATH=%q:"$PATH"\n' "$bin_dir"
  fi
  echo '请安装并登录 Codex，再从 TeamX「设置 → 协作 → 添加设备」复制连接命令。'
)
main "$@"
