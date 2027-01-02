#!/bin/bash
# TierDesk Windows 构建脚本（交叉编译 Windows 版，默认只构建 x64，可同时构建 ARM64）
#   1) 交叉编译 Go 管理器为 Windows GUI 程序（无控制台窗口，托盘 + 自动打开浏览器）
#   2) 下载并校验官方 EasyTier Windows 内核包（含 easytier-core.exe / easytier-cli.exe 与驱动组件）
#   3) 组装运行目录并打成 zip：dist/tierdesk_<版本>_windows_<架构>.zip
# 用法：bash scripts/build-windows.sh [--arch amd64|arm64|all]
# 可用环境变量：GO（go 路径）、CORE_VERSION、GITHUB_MIRROR
set -euo pipefail

BASE="$(cd "$(dirname "$0")/.." && pwd)"
cd "$BASE"

VERSION="$(tr -d '[:space:]' < VERSION)"
CORE_VERSION="${CORE_VERSION:-2.7.2}"
GITHUB_BASE="https://github.com/EasyTier/EasyTier/releases/download"
GITHUB_MIRROR="${GITHUB_MIRROR:-}"
GO_BIN="${GO:-/usr/local/go/bin/go}"
if [ ! -x "$GO_BIN" ]; then
  GO_BIN="$(command -v go || true)"
fi
if [ -z "$GO_BIN" ] || [ ! -x "$GO_BIN" ]; then
  echo "错误：找不到 Go 工具链（可用 GO=/path/to/go 指定）" >&2
  exit 1
fi
for tool in unzip curl sha256sum zip; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "错误：缺少命令 $tool，请先安装" >&2
    exit 1
  fi
done

ARCH_LIST="amd64"
while [ $# -gt 0 ]; do
  case "$1" in
    --arch)
      shift
      if [ $# -eq 0 ]; then
        echo "错误：--arch 需要参数（可选 amd64 / arm64 / all）" >&2
        exit 1
      fi
      case "$1" in
        amd64|x64|x86_64) ARCH_LIST="amd64" ;;
        arm64|aarch64) ARCH_LIST="arm64" ;;
        all) ARCH_LIST="amd64 arm64" ;;
        *)
          echo "错误：不支持的架构 $1（可选 amd64 / arm64 / all）" >&2
          exit 1
          ;;
      esac
      shift
      ;;
    *)
      echo "错误：未知参数 $1（用法：bash scripts/build-windows.sh [--arch amd64|arm64|all]）" >&2
      exit 1
      ;;
  esac
done


# pe_machine_hex <文件>：读取 PE 文件头的 machine 字段（十六进制，小写）。
# e_lfanew 位于 DOS 头偏移 60 处的 4 字节偏移；PE 签名后 2 字节即 machine。
pe_machine_hex() {
  local f="$1" off
  off="$(od -An -tu4 -j 60 -N 4 "$f" 2>/dev/null | tr -d ' ')"
  [ -n "$off" ] || return 1
  od -An -tx2 -j $((off + 4)) -N 2 "$f" 2>/dev/null | tr -d ' \n'
}

# 官方 v2.7.2 Windows 内核包摘要（来自 SHA256SUMS）；其他版本需通过 CORE_ZIP_SHA_WIN_AMD64 / CORE_ZIP_SHA_WIN_ARM64 提供。
arch_core_zip() {
  case "$1" in
    amd64) echo "easytier-windows-x86_64-v${CORE_VERSION}.zip" ;;
    arm64) echo "easytier-windows-arm64-v${CORE_VERSION}.zip" ;;
  esac
}

arch_core_sha() {
  if [ "$CORE_VERSION" = "2.7.2" ]; then
    case "$1" in
      amd64) echo "db80fa6721df18cd2a11df9a9ee5061fc39d6ce2ffca005f213eb2b5d9c8bc95" ;;
      arm64) echo "f6e7ccc25da79bcf8ee187625016cd0683795f06ee29c47231cc40a4e1ef6370" ;;
    esac
    return
  fi
  case "$1" in
    amd64) echo "${CORE_ZIP_SHA_WIN_AMD64:-}" ;;
    arm64) echo "${CORE_ZIP_SHA_WIN_ARM64:-}" ;;
  esac
}

# 下载内核包（带断点续传与重试），网络较慢时单次下载可能耗时数分钟。
fetch_core_zip() {
  local zip_path="$1"
  local url="$2"
  local part="${zip_path}.part"
  local attempt rc downloaded=0
  echo "    开始下载内核包：$url"
  for attempt in 1 2 3 4 5 6 7 8; do
    rc=0
    curl -fsSL -C - --connect-timeout 15 --max-time 1800 --speed-limit 512 --speed-time 90 -o "$part" "$url" || rc=$?
    if [ "$rc" = "0" ]; then
      downloaded=1
      break
    fi
    if [ "$rc" = "22" ] || [ "$rc" = "33" ] || [ "$rc" = "36" ]; then
      rm -f "$part"
    fi
    echo "    下载中断（退出码 ${rc}，第 ${attempt} 次），2 秒后续传…"
    sleep 2
  done
  if [ "$downloaded" != "1" ]; then
    echo "错误：下载内核包失败。可手动下载下面的地址保存为 $zip_path 后重试：" >&2
    echo "  $url" >&2
    exit 1
  fi
  mv "$part" "$zip_path"
  echo "    内核包下载完成"
}

export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
mkdir -p build/cache build/windows dist

for ARCH in $ARCH_LIST; do
  echo "===== 开始构建 Windows ${ARCH} ====="
  OUT_DIR="build/windows/${ARCH}"
  rm -rf "$OUT_DIR"
  mkdir -p "$OUT_DIR"

  echo "==> [1/3] 编译 TierDesk.exe（windows/${ARCH}，GUI 子系统）"
  CGO_ENABLED=0 GOOS=windows GOARCH="$ARCH" "$GO_BIN" build -trimpath \
    -ldflags "-s -w -H=windowsgui -X main.version=${VERSION}" \
    -o "$OUT_DIR/TierDesk.exe" .
  echo "    管理器已编译：$(du -h "$OUT_DIR/TierDesk.exe" | awk '{print $1}')"

  echo "==> [2/3] 获取 EasyTier Windows 内核 v${CORE_VERSION}（${ARCH}，带 SHA-256 校验）"
  ZIP_NAME="$(arch_core_zip "$ARCH")"
  CORE_SHA="$(arch_core_sha "$ARCH")"
  if [ -z "$CORE_SHA" ]; then
    echo "错误：CORE_VERSION=${CORE_VERSION} 未内置 Windows ${ARCH} 摘要，请通过 CORE_ZIP_SHA_WIN_$(echo "$ARCH" | tr '[:lower:]' '[:upper:]') 提供官方 SHA-256" >&2
    exit 1
  fi
  ZIP_PATH="build/cache/${ZIP_NAME}"
  if [ ! -f "$ZIP_PATH" ]; then
    URL="${GITHUB_MIRROR:+${GITHUB_MIRROR%/}/}${GITHUB_BASE}/v${CORE_VERSION}/${ZIP_NAME}"
    fetch_core_zip "$ZIP_PATH" "$URL"
  else
    echo "    使用缓存：$ZIP_PATH"
  fi
  ACTUAL_SHA="$(sha256sum "$ZIP_PATH" | awk '{print $1}')"
  if [ "$ACTUAL_SHA" != "$CORE_SHA" ]; then
    echo "错误：Windows ${ARCH} 内核包 SHA-256 不匹配！" >&2
    echo "  期望：$CORE_SHA" >&2
    echo "  实际：$ACTUAL_SHA" >&2
    rm -f "$ZIP_PATH" "$ZIP_PATH.part"
    exit 1
  fi
  echo "    内核包 SHA-256 校验通过：$ACTUAL_SHA"

  echo "==> 解压内核并收集运行所需文件"
  CORE_TMP="build/windows-core-tmp-${ARCH}"
  rm -rf "$CORE_TMP"
  mkdir -p "$CORE_TMP"
  unzip -q -o "$ZIP_PATH" -d "$CORE_TMP"
  # 需要随包分发的内核文件（含 TUN 与抓包驱动组件）。
  for f in easytier-core.exe easytier-cli.exe wintun.dll WinDivert64.sys Packet.dll; do
    src="$(find "$CORE_TMP" -type f -name "$f" | head -n 1 || true)"
    if [ -z "$src" ]; then
      echo "错误：内核压缩包内未找到 $f" >&2
      exit 1
    fi
    cp -f "$src" "$OUT_DIR/"
    echo "    已收集：$f"
  done
  # 直接读取 PE 头的 machine 字段校验架构（不依赖 file 版本，CI 的 file 不识别 ARM64 PE）。
  PE_MACHINE="$(pe_machine_hex "$OUT_DIR/easytier-core.exe" || true)"
  case "$ARCH" in
    amd64) EXPECT_MACHINE="8664" ;;
    arm64) EXPECT_MACHINE="aa64" ;;
  esac
  if [ "$PE_MACHINE" != "$EXPECT_MACHINE" ]; then
    echo "错误：解压出的 easytier-core.exe 架构不正确（PE machine=0x${PE_MACHINE:-未知}，期望 0x${EXPECT_MACHINE}）" >&2
    exit 1
  fi
  echo "    内核架构校验通过：${ARCH}（PE machine 0x${PE_MACHINE}）"

  echo "==> [3/3] 组装文件并打包 zip"
  cp -f packaging/windows/TierDesk.exe.manifest "$OUT_DIR/"
  cp -f packaging/windows/README-Windows.txt "$OUT_DIR/"
  OUT_ZIP="$BASE/dist/tierdesk_${VERSION}_windows_${ARCH}.zip"
  rm -f "$OUT_ZIP"
  (cd "$OUT_DIR" && zip -r -q -9 "$OUT_ZIP" .)
  rm -rf "$CORE_TMP"
  echo "    产物：$OUT_ZIP（$(du -h "$OUT_ZIP" | awk '{print $1}')）"
  echo "    摘要：$(sha256sum "$OUT_ZIP" | awk '{print $1}')"
done

echo "===== 全部完成 ====="
for f in dist/tierdesk_"${VERSION}"_windows_*.zip; do
  [ -f "$f" ] || continue
  echo "    产物：$f（$(du -h "$f" | awk '{print $1}')）"
done
echo "使用方式：解压后双击 TierDesk.exe（需管理员权限），程序会打开原生桌面窗口；未安装 WebView2 Runtime 时自动回退到浏览器。"
