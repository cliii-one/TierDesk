#!/bin/bash
# TierDesk 构建脚本（支持 ARM64 与 x86_64）：
#   1) 按架构交叉编译 Go 管理器（静态链接）
#   2) 下载并校验官方 EasyTier 内核（easytier-core / easytier-cli）
#   3) 生成图标、按架构组装 fpk 目录、调用 fnpack 打出 .fpk
# 用法：bash scripts/build.sh [--signed] [--arch all|arm|amd64]
#   默认同时产出 arm 与 x86 两个安装包；默认 --nosign（本地安装会提示未经验证应用）。
# 可用环境变量：GO（go 路径）、GOPROXY、CORE_VERSION、GITHUB_MIRROR、FNOS_SIGN=1
set -euo pipefail

BASE="$(cd "$(dirname "$0")/.." && pwd)"
cd "$BASE"

VERSION="$(tr -d '[:space:]' < VERSION)"
CORE_VERSION="${CORE_VERSION:-2.7.2}"
GITHUB_BASE="https://github.com/EasyTier/EasyTier/releases/download"
GITHUB_MIRROR="${GITHUB_MIRROR:-}"
FNOS_TMPDIR="${FNOS_TMPDIR:-/tmp}"
GO_BIN="${GO:-/usr/local/go/bin/go}"
if [ ! -x "$GO_BIN" ]; then
  GO_BIN="$(command -v go || true)"
fi
if [ -z "$GO_BIN" ] || [ ! -x "$GO_BIN" ]; then
  echo "错误：找不到 Go 工具链（可用 GO=/path/to/go 指定）" >&2
  exit 1
fi
for tool in fnpack unzip curl sha256sum; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    echo "错误：缺少命令 $tool，请先安装" >&2
    exit 1
  fi
done

SIGNED=0
ARCH_LIST="arm amd64"
while [ $# -gt 0 ]; do
  case "$1" in
    --signed)
      SIGNED=1
      shift
      ;;
    --arch)
      shift
      if [ $# -eq 0 ]; then
        echo "错误：--arch 需要参数（可选 arm / amd64 / all）" >&2
        exit 1
      fi
      case "$1" in
        arm|aarch64) ARCH_LIST="arm" ;;
        amd64|x86|x86_64) ARCH_LIST="amd64" ;;
        all) ARCH_LIST="arm amd64" ;;
        *)
          echo "错误：不支持的架构 $1（可选 arm / amd64 / all）" >&2
          exit 1
          ;;
      esac
      shift
      ;;
    *)
      echo "错误：未知参数 $1（用法：bash scripts/build.sh [--signed] [--arch all|arm|amd64]）" >&2
      exit 1
      ;;
  esac
done
if [ "${FNOS_SIGN:-0}" = "1" ]; then
  SIGNED=1
fi

# ---------- 架构映射 ----------
# 内部架构名统一用 arm / amd64；对外文件后缀用 arm / x86。
arch_goarch() {
  case "$1" in
    arm) echo "arm64" ;;
    amd64) echo "amd64" ;;
  esac
}

arch_platform() {
  case "$1" in
    arm) echo "arm" ;;
    amd64) echo "x86" ;;
  esac
}

arch_suffix() {
  case "$1" in
    arm) echo "arm" ;;
    amd64) echo "x86" ;;
  esac
}

arch_core_zip() {
  case "$1" in
    arm) echo "easytier-linux-aarch64-v${CORE_VERSION}.zip" ;;
    amd64) echo "easytier-linux-x86_64-v${CORE_VERSION}.zip" ;;
  esac
}

arch_file_marker() {
  case "$1" in
    arm) echo "ARM aarch64" ;;
    amd64) echo "x86-64" ;;
  esac
}

arch_can_run() {
  local host_arch
  host_arch="$(uname -m 2>/dev/null || true)"
  case "$1" in
    arm) case "$host_arch" in aarch64|arm64) return 0 ;; esac ;;
    amd64) case "$host_arch" in x86_64|amd64) return 0 ;; esac ;;
  esac
  return 1
}

# 官方 v2.7.2 SHA256SUMS 中对应内核包摘要；其他版本需通过 CORE_ZIP_SHA_ARM / CORE_ZIP_SHA_AMD64 提供。
arch_core_sha() {
  if [ "$CORE_VERSION" = "2.7.2" ]; then
    case "$1" in
      arm) echo "61e122eb92a778f8128629ebf4e606ba9f16adf1ca734e0b8a120cef0cd22234" ;;
      amd64) echo "5778924eea15fc83f5019cbc26f578bb7d20e9e597c9306244d3561304b1329f" ;;
    esac
    return
  fi
  case "$1" in
    arm) echo "${CORE_ZIP_SHA_ARM:-${CORE_ZIP_SHA:-}}" ;;
    amd64) echo "${CORE_ZIP_SHA_AMD64:-${CORE_ZIP_SHA:-}}" ;;
  esac
}

# fetch_core_zip <缓存路径> <URL>：网络较慢时单次下载可能耗时数分钟，支持断点续传与重试。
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
    # 22/33/36 通常表示 Range 不被支持/范围非法：删除半截文件从头开始
    if [ "$rc" = "22" ] || [ "$rc" = "33" ] || [ "$rc" = "36" ]; then
      rm -f "$part"
    fi
    echo "    下载中断（退出码 ${rc}，第 ${attempt} 次），已下载 $(stat -c%s "$part" 2>/dev/null || echo 0) 字节，2 秒后续传…"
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
export TMPDIR="$BASE/.tmp"
mkdir -p "$TMPDIR" build/cache dist

echo "==> [1/3] 生成图标与同步版本"
"$GO_BIN" run ./tools/genicon -out fpk
sed -i -E "s/^version[[:space:]]*=.*/version               = ${VERSION}/" fpk/manifest
grep -q "^version[[:space:]]*= ${VERSION}$" fpk/manifest || {
  echo "错误：fpk/manifest 版本同步失败" >&2
  exit 1
}
if [ ! -f go.sum ] || [ go.mod -nt go.sum ]; then
  "$GO_BIN" mod tidy
fi

# ---------- 逐架构构建与打包 ----------
for ARCH in $ARCH_LIST; do
  GOARCH="$(arch_goarch "$ARCH")"
  PLATFORM="$(arch_platform "$ARCH")"
  SUFFIX="$(arch_suffix "$ARCH")"
  CORE_ZIP_NAME="$(arch_core_zip "$ARCH")"
  CORE_SHA="$(arch_core_sha "$ARCH")"
  if [ -z "$CORE_SHA" ]; then
    ENV_NAME="CORE_ZIP_SHA_$(echo "$ARCH" | tr '[:lower:]' '[:upper:]')"
    echo "错误：CORE_VERSION=${CORE_VERSION} 未内置 ${ARCH} 摘要，请通过 ${ENV_NAME} 提供官方 SHA-256" >&2
    exit 1
  fi

  ARCH_OUT="build/${ARCH}"
  rm -rf "$ARCH_OUT"
  mkdir -p "$ARCH_OUT/core"
  echo "===== 开始构建 ${ARCH}（GOARCH=${GOARCH}，fpk platform=${PLATFORM}） ====="

  echo "==> [2/3] 编译 Go 管理器与路由助手（linux/${GOARCH}，静态链接）"
  CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" "$GO_BIN" build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" \
    -o "$ARCH_OUT/tierdesk-manager" .
  chmod 0755 "$ARCH_OUT/tierdesk-manager"
  # 最小权限路由助手：运行时由 root 生命周期脚本授予 cap_net_admin，仅用于添加 WireGuard 回程路由。
  CGO_ENABLED=0 GOOS=linux GOARCH="$GOARCH" "$GO_BIN" build -trimpath \
    -ldflags "-s -w" \
    -o "$ARCH_OUT/core/tierdesk-route" ./tools/routehelper
  chmod 0755 "$ARCH_OUT/core/tierdesk-route"
  echo "    管理器已编译：$(du -h "$ARCH_OUT/tierdesk-manager" | awk '{print $1}')；路由助手：$(du -h "$ARCH_OUT/core/tierdesk-route" | awk '{print $1}')"

  echo "==> 获取 EasyTier 内核 v${CORE_VERSION}（${ARCH}，带 SHA-256 校验）"
  ZIP_PATH="build/cache/${CORE_ZIP_NAME}"
  if [ ! -f "$ZIP_PATH" ]; then
    URL="${GITHUB_MIRROR:+${GITHUB_MIRROR%/}/}${GITHUB_BASE}/v${CORE_VERSION}/${CORE_ZIP_NAME}"
    fetch_core_zip "$ZIP_PATH" "$URL"
  else
    echo "    使用缓存：$ZIP_PATH"
  fi
  ACTUAL_SHA="$(sha256sum "$ZIP_PATH" | awk '{print $1}')"
  if [ "$ACTUAL_SHA" != "$CORE_SHA" ]; then
    echo "错误：${ARCH} 内核包 SHA-256 不匹配！" >&2
    echo "  期望：$CORE_SHA" >&2
    echo "  实际：$ACTUAL_SHA" >&2
    rm -f "$ZIP_PATH" "$ZIP_PATH.part"
    echo "  已删除损坏/被篡改的缓存文件，请重试。" >&2
    exit 1
  fi
  echo "    内核包 SHA-256 校验通过：$ACTUAL_SHA"

  echo "==> 解压内核（仅取 easytier-core / easytier-cli）"
  CORE_TMP="build/core-tmp-${ARCH}"
  rm -rf "$CORE_TMP"
  mkdir -p "$CORE_TMP"
  unzip -q -o "$ZIP_PATH" -d "$CORE_TMP"
  CORE_BIN="$(find "$CORE_TMP" -type f -name easytier-core | head -n 1)"
  CLI_BIN="$(find "$CORE_TMP" -type f -name easytier-cli | head -n 1)"
  if [ -z "$CORE_BIN" ] || [ -z "$CLI_BIN" ]; then
    echo "错误：压缩包内未找到 easytier-core / easytier-cli" >&2
    exit 1
  fi
  cp -f "$CORE_BIN" "$ARCH_OUT/core/easytier-core"
  cp -f "$CLI_BIN" "$ARCH_OUT/core/easytier-cli"
  # 显式指定 0755：部分文件系统上 cp 后默认权限偏紧，仅 chmod +x 会得到不可读的 0111。
  chmod 0755 "$ARCH_OUT/core/easytier-core" "$ARCH_OUT/core/easytier-cli"
  if command -v file >/dev/null 2>&1; then
    FILE_OUT="$(file "$ARCH_OUT/core/easytier-core" "$ARCH_OUT/core/easytier-cli")"
    EXPECT_MARKER="$(arch_file_marker "$ARCH")"
    echo "$FILE_OUT" | grep -q "$EXPECT_MARKER" || {
      echo "错误：解压出的内核不是 ${EXPECT_MARKER} 可执行文件" >&2
      echo "$FILE_OUT" >&2
      exit 1
    }
    echo "    内核文件架构校验通过：${EXPECT_MARKER}"
  else
    echo "    未找到 file 命令，跳过内核文件架构校验"
  fi
  if arch_can_run "$ARCH"; then
    CORE_VER_LINE="$("$ARCH_OUT/core/easytier-core" --version 2>&1 | head -n 1 || true)"
    echo "    内核版本：${CORE_VER_LINE:-（无法读取，跳过）}"
  else
    echo "    内核版本：跳过（当前构建机架构无法执行 ${ARCH} 二进制）"
  fi

  echo "==> [3/3] 组装安装包目录（${SUFFIX}）并调用 fnpack 打包"
  STAGE="build/fpk-${SUFFIX}"
  rm -rf "$STAGE"
  mkdir -p "$STAGE"
  cp -a fpk/. "$STAGE/"
  # 每个架构的包写入各自的版本号与 platform（arm → arm，amd64 → x86）。
  sed -i -E "s/^version[[:space:]]*=.*/version               = ${VERSION}/" "$STAGE/manifest"
  if grep -qE '^platform[[:space:]]*=' "$STAGE/manifest"; then
    sed -i -E "s/^platform[[:space:]]*=.*/platform              = ${PLATFORM}/" "$STAGE/manifest"
  else
    sed -i -E "1a platform              = ${PLATFORM}" "$STAGE/manifest"
  fi
  grep -q "^platform[[:space:]]*= ${PLATFORM}$" "$STAGE/manifest" || {
    echo "错误：fpk/manifest 平台同步失败" >&2
    exit 1
  }
  rm -rf "$STAGE/app/bin" && mkdir -p "$STAGE/app/bin"
  cp -f "$ARCH_OUT/tierdesk-manager" "$ARCH_OUT/core/easytier-core" "$ARCH_OUT/core/easytier-cli" "$ARCH_OUT/core/tierdesk-route" "$STAGE/app/bin/"
  find "$STAGE" -type d -exec chmod 0755 {} + 2>/dev/null || true
  find "$STAGE" -type f ! -name '*.sh' -exec chmod 0644 {} + 2>/dev/null || true
  chmod 0755 "$STAGE/app/bin/tierdesk-manager" "$STAGE/app/bin/easytier-core" "$STAGE/app/bin/easytier-cli" "$STAGE/app/bin/tierdesk-route"
  chmod 0755 "$STAGE"/cmd/* 2>/dev/null || true
  # 仓库内的 fpk 目录保留为 ARM 模板，同步 ARM 构建产物便于直接本地调试打包。
  if [ "$ARCH" = "arm" ]; then
    rm -rf fpk/app/bin && mkdir -p fpk/app/bin
    cp -f "$ARCH_OUT/tierdesk-manager" "$ARCH_OUT/core/easytier-core" "$ARCH_OUT/core/easytier-cli" "$ARCH_OUT/core/tierdesk-route" fpk/app/bin/
    chmod 0755 fpk/app/bin/tierdesk-manager fpk/app/bin/easytier-core fpk/app/bin/easytier-cli fpk/app/bin/tierdesk-route
  fi

  # 只使用 fnpack 在当前构建目录生成的包，避免把 dist 中的历史版本误当成新包。
  FPK_SRC="$BASE/tierdesk.fpk"
  rm -f "$FPK_SRC"
  # 注意：fnpack 会在临时目录组装包再归档，必须使用权限正常的临时目录（默认 /tmp）。
  # 本项目的 TMPDIR 指向工程内 .tmp 仅用于 go build（宿主 /tmp 存在执行/权限限制）；
  # 若沿用该 TMPDIR，部分文件系统上新建目录权限为 0 会被原样写进包内。
  PACK_LOG="$BASE/build/fnpack-${SUFFIX}.log"
  PACK_RC=0
  if [ "$SIGNED" = "1" ]; then
    echo "    正在以签名模式打包…"
    TMPDIR="$FNOS_TMPDIR" fnpack build -d "$STAGE" >"$PACK_LOG" 2>&1 || PACK_RC=$?
  else
    echo "    正在打包（未签名模式，安装时飞牛会提示未经验证应用）…"
    TMPDIR="$FNOS_TMPDIR" fnpack build --nosign -d "$STAGE" >"$PACK_LOG" 2>&1 || PACK_RC=$?
  fi
  if [ "$PACK_RC" != "0" ]; then
    echo "错误：fnpack 打包失败，输出如下：" >&2
    cat "$PACK_LOG" >&2
    rm -f "$PACK_LOG"
    exit 1
  fi
  echo "    fnpack 打包成功"
  rm -f "$PACK_LOG"
  if [ ! -f "$FPK_SRC" ]; then
    echo "错误：fnpack 未产出 .fpk 文件（请检查上方输出）" >&2
    exit 1
  fi
  FPK_DST="$BASE/dist/tierdesk_${VERSION}_${SUFFIX}.fpk"
  mv -f "$FPK_SRC" "$FPK_DST"
  rm -rf "$CORE_TMP" "$STAGE"
  echo "    产物：$FPK_DST（$(du -h "$FPK_DST" | awk '{print $1}')）"
  echo "    摘要：$(sha256sum "$FPK_DST" | awk '{print $1}')"
done

echo "===== 全部完成 ====="
for f in dist/tierdesk_"${VERSION}"_*.fpk; do
  echo "    产物：$f（$(du -h "$f" | awk '{print $1}')）"
done
echo "安装方式：应用中心 → 手动安装 → 选择与 NAS 架构匹配的 .fpk（ARM 选 _arm，x86 选 _x86）。"
