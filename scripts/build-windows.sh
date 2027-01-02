#!/bin/bash
# TierDesk Windows 构建脚本（交叉编译 Windows 版，默认只构建 x64，可同时构建 ARM64）
#   1) 生成 exe 资源（图标、管理员清单、版本信息）并交叉编译 GUI 程序 TierDesk.exe
#   2) 下载并校验官方 EasyTier Windows 内核包（含 easytier-core.exe / easytier-cli.exe 与驱动组件）
#   3) 用 NSIS 封装安装程序：安装到 Program Files、创建桌面与开始菜单快捷方式、注册卸载信息
# 用法：bash scripts/build-windows.sh [--arch amd64|arm64|all] [--portable]
#   --portable 额外产出便携 zip（默认只产出安装程序 setup.exe）
# 产物：dist/tierdesk_<版本>_windows_<架构>_setup.exe
# 可用环境变量：GO、CORE_VERSION、GITHUB_MIRROR、MAKENSIS、NSISDIR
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
export PATH="$(cd "$(dirname "$GO_BIN")" && pwd):$( "$GO_BIN" env GOPATH 2>/dev/null)/bin:$PATH"
for tool in unzip curl sha256sum; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "错误：缺少命令 $tool，请先安装" >&2
    exit 1
  fi
done

# 查找 NSIS 编译器：优先 MAKENSIS 环境变量，其次 PATH。
if [ -n "${MAKENSIS:-}" ] && [ -x "$MAKENSIS" ]; then
  MAKENSIS_BIN="$MAKENSIS"
elif command -v makensis >/dev/null 2>&1; then
  MAKENSIS_BIN="$(command -v makensis)"
else
  echo "错误：找不到 NSIS 编译器 makensis。Ubuntu 可执行 sudo apt-get install -y nsis；" >&2
  echo "      本地测试可用 MAKENSIS=/path/to/makensis NSISDIR=/path/to/nsis/share 指定。" >&2
  exit 1
fi
if [ -n "${NSISDIR:-}" ]; then
  export NSISDIR
fi

ARCH_LIST="amd64"
PORTABLE=0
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
    --portable)
      PORTABLE=1
      shift
      ;;
    *)
      echo "错误：未知参数 $1（用法：bash scripts/build-windows.sh [--arch amd64|arm64|all] [--portable]）" >&2
      exit 1
      ;;
  esac
done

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

# pe_machine_hex <文件>：读取 PE 文件头的 machine 字段（十六进制，小写）。
# e_lfanew 位于 DOS 头偏移 60 处的 4 字节偏移；PE 签名后 2 字节即 machine。
pe_machine_hex() {
  local f="$1" off
  off="$(od -An -tu4 -j 60 -N 4 "$f" 2>/dev/null | tr -d ' ')"
  [ -n "$off" ] || return 1
  od -An -tx2 -j $((off + 4)) -N 2 "$f" 2>/dev/null | tr -d ' \n'
}

# 调用 go-winres（未安装时通过 go run 临时下载指定版本）。
run_winres() {
  if command -v go-winres >/dev/null 2>&1; then
    go-winres "$@"
  else
    "$GO_BIN" run github.com/tc-hib/go-winres@v0.3.3 "$@"
  fi
}

export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
mkdir -p build/cache build/windows dist

echo "==> 生成 Windows 资源（图标、管理员清单、版本信息 ${VERSION}）"
run_winres make --in packaging/windows/winres.json --out ./rsrc \
  --arch amd64,arm64 --product-version "${VERSION}" --file-version "${VERSION}"
if [ ! -f rsrc_windows_amd64.syso ] || [ ! -f rsrc_windows_arm64.syso ]; then
  echo "错误：go-winres 未生成资源文件（rsrc_windows_*.syso）" >&2
  exit 1
fi
echo "    资源文件已生成"

for ARCH in $ARCH_LIST; do
  echo "===== 开始构建 Windows ${ARCH} ====="
  OUT_DIR="build/windows/${ARCH}"
  STAGE_DIR="$OUT_DIR/stage"
  rm -rf "$OUT_DIR"
  mkdir -p "$STAGE_DIR"

  echo "==> [1/4] 编译 TierDesk.exe（windows/${ARCH}，GUI 子系统，已嵌入图标/清单/版本信息）"
  CGO_ENABLED=0 GOOS=windows GOARCH="$ARCH" "$GO_BIN" build -trimpath \
    -ldflags "-s -w -H=windowsgui -X main.version=${VERSION}" \
    -o "$STAGE_DIR/TierDesk.exe" .
  echo "    管理器已编译：$(du -h "$STAGE_DIR/TierDesk.exe" | awk '{print $1}')"

  echo "==> [2/4] 获取 EasyTier Windows 内核 v${CORE_VERSION}（${ARCH}，带 SHA-256 校验）"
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

  echo "==> [3/4] 解压内核并收集运行所需文件"
  CORE_TMP="build/windows-core-tmp-${ARCH}"
  rm -rf "$CORE_TMP"
  mkdir -p "$CORE_TMP"
  unzip -q -o "$ZIP_PATH" -d "$CORE_TMP"
  for f in easytier-core.exe easytier-cli.exe wintun.dll WinDivert64.sys Packet.dll; do
    src="$(find "$CORE_TMP" -type f -name "$f" | head -n 1 || true)"
    if [ -z "$src" ]; then
      echo "错误：内核压缩包内未找到 $f" >&2
      exit 1
    fi
    cp -f "$src" "$STAGE_DIR/"
  done
  rm -rf "$CORE_TMP"
  # 校验内核 exe 架构（直接读取 PE machine 字段，不依赖 file 版本）。
  case "$ARCH" in
    amd64) EXPECT_MACHINE="8664" ;;
    arm64) EXPECT_MACHINE="aa64" ;;
  esac
  PE_MACHINE="$(pe_machine_hex "$STAGE_DIR/easytier-core.exe" || true)"
  if [ "$PE_MACHINE" != "$EXPECT_MACHINE" ]; then
    echo "错误：解压出的 easytier-core.exe 架构不正确（PE machine=0x${PE_MACHINE:-未知}，期望 0x${EXPECT_MACHINE}）" >&2
    exit 1
  fi
  echo "    内核架构校验通过：${ARCH}（PE machine 0x${PE_MACHINE}）"

  # 随包分发 WebView2Loader.dll（与 exe 同目录，优先从磁盘加载，避免内存加载被安全软件拦截）。
  WEBVIEW2_MOD_DIR="$("$GO_BIN" list -m -f '{{.Dir}}' github.com/jchv/go-webview2)"
  case "$ARCH" in
    amd64) WV2_LOADER="$WEBVIEW2_MOD_DIR/webviewloader/sdk/x64/WebView2Loader.dll" ;;
    arm64) WV2_LOADER="$WEBVIEW2_MOD_DIR/webviewloader/sdk/arm64/WebView2Loader.dll" ;;
  esac
  if [ ! -f "$WV2_LOADER" ]; then
    echo "错误：未找到 WebView2Loader.dll（$WV2_LOADER）" >&2
    exit 1
  fi
  cp -f "$WV2_LOADER" "$STAGE_DIR/WebView2Loader.dll"
  WV2_MACHINE="$(pe_machine_hex "$STAGE_DIR/WebView2Loader.dll" || true)"
  if [ "$WV2_MACHINE" != "$EXPECT_MACHINE" ]; then
    echo "错误：WebView2Loader.dll 架构不正确（PE machine=0x${WV2_MACHINE:-未知}，期望 0x${EXPECT_MACHINE}）" >&2
    exit 1
  fi
  echo "    WebView2Loader.dll 已收集（${ARCH}）"
  cp -f packaging/windows/README-Windows.txt "$STAGE_DIR/"

  echo "==> [4/4] 封装安装程序（NSIS）"
  SETUP_FILE="$BASE/dist/tierdesk_${VERSION}_windows_${ARCH}_setup.exe"
  rm -f "$SETUP_FILE"
  "$MAKENSIS_BIN" -V2 \
    -DVERSION="${VERSION}" \
    -DARCH="${ARCH}" \
    -DSTAGE_DIR="$BASE/$STAGE_DIR" \
    -DOUT_FILE="$SETUP_FILE" \
    -DICON_FILE="$BASE/internal/tray/tierdesk.ico" \
    "$BASE/packaging/windows/installer.nsi"
  if [ ! -f "$SETUP_FILE" ]; then
    echo "错误：NSIS 未产出安装程序" >&2
    exit 1
  fi
  echo "    安装程序：$SETUP_FILE（$(du -h "$SETUP_FILE" | awk '{print $1}')）"
  echo "    摘要：$(sha256sum "$SETUP_FILE" | awk '{print $1}')"

  if [ "$PORTABLE" = "1" ]; then
    OUT_ZIP="$BASE/dist/tierdesk_${VERSION}_windows_${ARCH}_portable.zip"
    rm -f "$OUT_ZIP"
    (cd "$STAGE_DIR" && zip -r -q -9 "$OUT_ZIP" .)
    echo "    便携包：$OUT_ZIP（$(du -h "$OUT_ZIP" | awk '{print $1}')）"
  fi
done

echo "===== 全部完成 ====="
for f in dist/tierdesk_"${VERSION}"_windows_*_setup.exe; do
  [ -f "$f" ] || continue
  echo "    产物：$f（$(du -h "$f" | awk '{print $1}')）"
done
echo "使用方式：双击 setup.exe 安装（需管理员权限），安装完成后桌面与开始菜单会出现 TierDesk 快捷方式。"
