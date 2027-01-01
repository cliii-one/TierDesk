#!/bin/bash
# 本地开发运行：以临时数据目录 + 127.0.0.1 TCP 启动管理器（跳过飞牛网关鉴权）。
# 用法：bash scripts/dev-run.sh [数据目录]
set -euo pipefail

BASE="$(cd "$(dirname "$0")/.." && pwd)"
cd "$BASE"

DATA_DIR="${1:-$BASE/.dev-data}"
ADDR="${DEV_ADDR:-127.0.0.1:18080}"

# 按本机架构选择构建产物目录（scripts/build.sh 输出在 build/arm 或 build/amd64）
if [ -z "${DEV_ARCH:-}" ]; then
  case "$(uname -m)" in
    aarch64|arm64) DEV_ARCH="arm" ;;
    x86_64|amd64) DEV_ARCH="amd64" ;;
    *)
      echo "无法识别本机架构 $(uname -m)，请通过 DEV_ARCH=arm 或 DEV_ARCH=amd64 指定" >&2
      exit 1
      ;;
  esac
fi
MANAGER="${MANAGER:-$BASE/build/$DEV_ARCH/tierdesk-manager}"
BIN_DIR="${BIN_DIR:-$BASE/build/$DEV_ARCH/core}"

if [ ! -x "$MANAGER" ]; then
  echo "未找到 $MANAGER，请先执行 bash scripts/build.sh --arch $DEV_ARCH" >&2
  exit 1
fi
mkdir -p "$BASE/.tmp" "$DATA_DIR"
export TMPDIR="$BASE/.tmp"
echo "开发模式：http://${ADDR}/  数据目录：${DATA_DIR}  内核目录：${BIN_DIR}"
# 显式指定 app-name 并清掉可能从其他飞牛应用继承的 TRIM_* 环境变量，避免网关前缀被带偏。
exec env -u TRIM_APPNAME -u TRIM_APPDEST -u TRIM_PKGVAR \
  "$MANAGER" --dev-addr "$ADDR" --data-dir "$DATA_DIR" --bin-dir "$BIN_DIR" --app-name tierdesk
