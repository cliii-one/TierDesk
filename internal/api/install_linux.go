//go:build linux

package api

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// fnosLayout 记录飞牛 fnOS 应用的安装目录结构：
//   - AppDest：应用文件目录（TRIM_APPDEST，含 bin/ui/config）
//   - AppRoot：应用根目录（/var/apps/<appname>，含 manifest、cmd、config、wizard）
//   - PkgVar：运行数据目录（TRIM_PKGVAR，含 configs、logs、updates）
type fnosLayout struct {
	AppName string
	AppDest string
	AppRoot string
	PkgVar  string
}

// dirWritable 通过创建并删除临时文件判断目录是否可写。
func dirWritable(dir string) bool {
	f, err := os.CreateTemp(dir, ".tierdesk-write-check-*")
	if err != nil {
		return false
	}
	name := f.Name()
	_ = f.Close()
	_ = os.Remove(name)
	return true
}

// fileExists 判断路径是否存在且不是目录。
func fileExists(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

// resolveFnOSLayout 解析当前飞牛安装目录；
// 目录不存在或当前身份不可写时返回错误（例如本地开发环境），此时不提供应用内更新。
func resolveFnOSLayout(appName, dataDir string) (fnosLayout, error) {
	if appName == "" {
		appName = "tierdesk"
	}
	layout := fnosLayout{
		AppName: appName,
		AppDest: strings.TrimSpace(os.Getenv("TRIM_APPDEST")),
		AppRoot: strings.TrimSpace(os.Getenv("TRIM_APP_ROOT")), // 测试可显式指定应用根目录
		PkgVar:  strings.TrimSpace(os.Getenv("TRIM_PKGVAR")),
	}
	if layout.AppDest == "" {
		// 未通过飞牛生命周期启动时，按可执行文件位置推断安装目录（<appdest>/bin/tierdesk-manager）。
		if exe, err := os.Executable(); err == nil {
			layout.AppDest = filepath.Dir(filepath.Dir(exe))
		}
	}
	if layout.AppDest == "" {
		return layout, errors.New("未找到飞牛应用安装目录")
	}
	if layout.PkgVar == "" {
		layout.PkgVar = dataDir
	}
	// 应用根目录：优先显式指定，其次 TRIM_APPDEST 的上级目录，最后 /var/apps/<appname>。
	if layout.AppRoot == "" {
		candidates := []string{filepath.Dir(layout.AppDest), filepath.Join("/var/apps", appName)}
		for _, c := range candidates {
			if fileExists(filepath.Join(c, "manifest")) && fileExists(filepath.Join(c, "cmd", "main")) {
				layout.AppRoot = c
				break
			}
		}
	}
	if layout.AppRoot == "" {
		return layout, errors.New("未找到飞牛应用根目录")
	}
	if !fileExists(filepath.Join(layout.AppDest, "bin", "tierdesk-manager")) {
		return layout, errors.New("未找到已安装的 TierDesk 程序")
	}
	if !fileExists(filepath.Join(layout.AppRoot, "manifest")) || !fileExists(filepath.Join(layout.AppRoot, "cmd", "main")) {
		return layout, errors.New("飞牛应用文件不完整")
	}
	if !dirWritable(layout.AppDest) || !dirWritable(layout.AppRoot) {
		return layout, errors.New("当前身份无法写入应用安装目录")
	}
	return layout, nil
}

// selfUpdateSupported 在飞牛 fnOS 安装环境下支持应用内更新。
func selfUpdateSupported() bool {
	_, err := resolveFnOSLayout(os.Getenv("TRIM_APPNAME"), "")
	return err == nil
}

// shQuote 把字符串转成单引号包裹的 shell 字面量，避免路径中的特殊字符破坏脚本。
func shQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// fnosUpgradeScript 生成飞牛自升级脚本：
// 停服 → 备份 → 替换程序与清单 → 升级钩子 → 校验版本 → 启动新版本；任何一步失败自动回滚并重启旧版本。
func fnosUpgradeScript(layout fnosLayout, workDir, stageDir, pkgPath, target, oldVersion string) string {
	backupDir := filepath.Join(workDir, "backup")
	v := func(s string) string { return shQuote(s) }
	var b strings.Builder
	fmt.Fprintf(&b, `#!/bin/sh
# TierDesk 飞牛自升级脚本（由管理器生成）：停服 → 备份 → 替换 → 校验 → 启动；失败自动回滚。
set -u
export PATH="${PATH:+$PATH:}/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin"

APPDEST=%s
APP_ROOT=%s
PKGVAR=%s
APPNAME=%s
STAGE=%s
PKG_FILE=%s
TARGET=%s
OLD_VER=%s
BACKUP=%s
WORK=%s
LOG="$WORK/install.log"
RESULT="$WORK/install.result"
TARGET_FILE="$WORK/install.target"
ERROR_FILE="$WORK/install.error"

log() { echo "$(date '+%%Y-%%m-%%d %%H:%%M:%%S') $*" >> "$LOG"; }

write_error() {
  printf '%%s\n' "$1" > "$ERROR_FILE"
  log "失败：$1"
}

stop_service() {
  if [ -x "$APP_ROOT/cmd/main" ]; then
    "$APP_ROOT/cmd/main" stop >> "$LOG" 2>&1
  fi
  return 0
}

start_service() {
  if [ -x "$APP_ROOT/cmd/main" ]; then
    "$APP_ROOT/cmd/main" start >> "$LOG" 2>&1
    return $?
  fi
  return 1
}

# run_psql 以 postgres 身份连接飞牛应用中心数据库（仅 root 可用的本地 peer 认证）。
run_psql() {
  if command -v timeout >/dev/null 2>&1; then
    timeout 10 psql -h /var/run/postgresql -U postgres -d appcenter -X -q "$@"
  else
    psql -h /var/run/postgresql -U postgres -d appcenter -X -q "$@"
  fi
}

# sync_appcenter_version 把应用中心数据库里记录的已安装版本更新为新版本，
# 让应用中心界面显示正确的版本号。仅当数据库中的旧值等于升级前版本时才更新；
# 任一步失败只记录日志，不影响应用本身的升级结果。
sync_appcenter_version() {
  if ! command -v psql >/dev/null 2>&1; then
    log "未找到 psql，跳过应用中心版本同步"
    return 0
  fi
  local col exists cur out
  for col in version installed_version app_version; do
    exists="$(run_psql -t -A -c "SELECT count(*) FROM information_schema.columns WHERE table_schema='public' AND table_name='app' AND column_name='$col'" 2>>"$LOG")"
    if [ "$exists" != "1" ]; then
      continue
    fi
    cur="$(run_psql -t -A -c "SELECT \"$col\"::text FROM app WHERE app_name='$APPNAME' LIMIT 1" 2>>"$LOG")"
    if [ "$cur" = "$OLD_VER" ]; then
      if out="$(run_psql -c "UPDATE app SET \"$col\" = '$TARGET' WHERE app_name = '$APPNAME' AND \"$col\"::text = '$OLD_VER'" 2>&1)"; then
        log "应用中心版本字段 $col 已更新：$OLD_VER → $TARGET（$out）"
      else
        log "应用中心版本字段 $col 更新失败（不影响升级）：$out"
      fi
    elif [ -n "$cur" ]; then
      log "应用中心版本字段 $col 当前为 $cur，与升级前版本 $OLD_VER 不一致，跳过更新"
    fi
  done
  local row cols
  row="$(run_psql -t -A -c "SELECT row_to_json(a) FROM app a WHERE app_name='$APPNAME' LIMIT 1" 2>>"$LOG" || true)"
  [ -n "$row" ] && log "应用中心当前记录：$row"
  cols="$(run_psql -t -A -c "SELECT string_agg(column_name, ',') FROM information_schema.columns WHERE table_schema='public' AND table_name='app'" 2>>"$LOG" || true)"
  [ -n "$cols" ] && log "应用中心 app 表字段：$cols"
  return 0
}

restore_tree() {
  # 用备份目录恢复程序文件与根文件
  rm -rf "$APPDEST/bin" "$APPDEST/ui" "$APPDEST/config"
  if [ -d "$BACKUP/app/bin" ]; then
    cp -a "$BACKUP/app/." "$APPDEST/" >> "$LOG" 2>&1
  fi
  for item in manifest cmd config wizard ICON.PNG ICON_256.PNG; do
    if [ -e "$BACKUP/root/$item" ]; then
      rm -rf "$APP_ROOT/$item"
      cp -a "$BACKUP/root/$item" "$APP_ROOT/$item" >> "$LOG" 2>&1
    fi
  done
  chmod +x "$APPDEST/bin/"* 2>/dev/null || true
  chmod +x "$APP_ROOT/cmd/"* 2>/dev/null || true
}

rollback() {
  log "开始回滚到旧版本 $OLD_VER"
  stop_service
  restore_tree
  if start_service; then
    log "已回滚并启动旧版本 $OLD_VER"
  else
    log "回滚后启动旧版本失败，请手动在应用中心重新安装 TierDesk"
  fi
}

fail() {
  write_error "$1"
  rollback
  echo 1 > "$RESULT"
  exit 1
}

echo "$TARGET" > "$TARGET_FILE"
rm -f "$RESULT" "$ERROR_FILE"
log "开始应用内升级：$OLD_VER → $TARGET"

# 1) 记录升级日志并执行升级前钩子（若安装包提供）
export TRIM_APPNAME="$APPNAME" TRIM_APPDEST="$APPDEST" TRIM_PKGVAR="$PKGVAR"
if [ -x "$APP_ROOT/cmd/upgrade_init" ]; then
  TRIM_APP_STATUS=UPGRADE TRIM_OLD_APPVER="$OLD_VER" TRIM_APPVER="$TARGET" \
    "$APP_ROOT/cmd/upgrade_init" >> "$LOG" 2>&1 || log "upgrade_init 返回非 0（忽略）"
fi

# 2) 停止当前服务：会结束管理器与内核；本脚本运行在独立会话中，可继续执行
log "停止当前服务"
stop_service

# 3) 备份旧版本程序与根文件，供失败时回滚
log "备份旧版本文件到 $BACKUP"
rm -rf "$BACKUP"
mkdir -p "$BACKUP/app" "$BACKUP/root"
cp -a "$APPDEST/bin" "$BACKUP/app/" >> "$LOG" 2>&1 || fail "备份旧版程序失败"
[ -d "$APPDEST/ui" ] && cp -a "$APPDEST/ui" "$BACKUP/app/" >> "$LOG" 2>&1
[ -d "$APPDEST/config" ] && cp -a "$APPDEST/config" "$BACKUP/app/" >> "$LOG" 2>&1
for item in manifest cmd config wizard ICON.PNG ICON_256.PNG; do
  [ -e "$APP_ROOT/$item" ] && cp -a "$APP_ROOT/$item" "$BACKUP/root/" >> "$LOG" 2>&1
done

# 4) 替换程序文件（app.tgz 中的 bin、ui、config）
log "替换程序文件"
rm -rf "$APPDEST/bin" "$APPDEST/ui" "$APPDEST/config"
cp -a "$STAGE/app/." "$APPDEST/" >> "$LOG" 2>&1 || fail "复制新版程序文件失败"
chmod +x "$APPDEST/bin/"* 2>/dev/null || true

# 5) 替换应用根文件（manifest、cmd、config、wizard、图标）
log "更新 manifest 与生命周期脚本"
rm -rf "$APP_ROOT/cmd" "$APP_ROOT/config" "$APP_ROOT/wizard"
cp -a "$STAGE/cmd" "$APP_ROOT/cmd" >> "$LOG" 2>&1 || fail "复制生命周期脚本失败"
if [ -d "$STAGE/config" ]; then
  cp -a "$STAGE/config" "$APP_ROOT/config" >> "$LOG" 2>&1 || fail "复制应用配置模板失败"
fi
if [ -d "$STAGE/wizard" ]; then
  cp -a "$STAGE/wizard" "$APP_ROOT/wizard" >> "$LOG" 2>&1 || fail "复制向导文件失败"
fi
cp -f "$STAGE/manifest" "$APP_ROOT/manifest" >> "$LOG" 2>&1 || fail "更新 manifest 失败"
for icon in ICON.PNG ICON_256.PNG; do
  [ -f "$STAGE/$icon" ] && cp -f "$STAGE/$icon" "$APP_ROOT/$icon" >> "$LOG" 2>&1
done
chmod +x "$APP_ROOT/cmd/"* 2>/dev/null || true

# 6) 升级后钩子
if [ -x "$APP_ROOT/cmd/upgrade_callback" ]; then
  TRIM_APP_STATUS=UPGRADE TRIM_OLD_APPVER="$OLD_VER" TRIM_APPVER="$TARGET" \
    "$APP_ROOT/cmd/upgrade_callback" >> "$LOG" 2>&1 || log "upgrade_callback 返回非 0（忽略）"
fi

# 7) 校验落盘的新版本程序与 manifest 版本
GOT_VER="$("$APPDEST/bin/tierdesk-manager" --version 2>/dev/null | head -n 1 | tr -d '[:space:]')"
[ "$GOT_VER" = "$TARGET" ] || fail "新版本程序校验失败（期望 $TARGET，实际 ${GOT_VER:-未知}）"
MANIFEST_VER="$(sed -n 's/^version[[:space:]]*=[[:space:]]*//p' "$APP_ROOT/manifest" | head -n 1 | tr -d '[:space:]')"
[ "$MANIFEST_VER" = "$TARGET" ] || fail "manifest 版本校验失败（期望 $TARGET，实际 ${MANIFEST_VER:-未知}）"

# 8) 启动新版本（cmd/main start 会等待网关 Socket 就绪）
log "启动新版本 $TARGET"
if ! start_service; then
  fail "启动新版本失败"
fi

# 9) 同步应用中心数据库中的已安装版本，避免应用中心显示旧版本号
sync_appcenter_version

# 10) 成功：清理安装包、暂存目录与备份，写入成功结果
log "升级完成：$TARGET"
rm -rf "$STAGE" "$BACKUP" "$PKG_FILE"
echo 0 > "$RESULT"
exit 0
`, v(layout.AppDest), v(layout.AppRoot), v(layout.PkgVar), v(layout.AppName), v(stageDir), v(pkgPath),
		v(target), v(oldVersion), v(backupDir), v(workDir))
	return b.String()
}

// startPlatformInstall 在飞牛 fnOS 上执行应用内升级：
// 解包并校验新版本安装包，生成自升级脚本并在独立会话中运行（避免被自身停服流程终止）。
func (s *Server) startPlatformInstall(pkgPath, targetVersion string) error {
	layout, err := resolveFnOSLayout(s.cfg.AppName, s.cfg.DataDir)
	if err != nil {
		return fmt.Errorf("当前环境不支持应用内更新：%v", err)
	}
	workDir := s.updateWorkDir()
	stageDir := filepath.Join(workDir, "staging")
	if _, err := extractUpdatePackage(pkgPath, stageDir, layout.AppName, targetVersion); err != nil {
		_ = os.RemoveAll(stageDir)
		s.logUpdate("解包校验失败：%v", err)
		return err
	}
	s.logUpdate("安装包已解包校验：版本 %s", targetVersion)

	// 记录旧版本用于回滚与日志。
	oldVersion := s.cfg.Version
	if raw, err := os.ReadFile(filepath.Join(layout.AppRoot, "manifest")); err == nil {
		if mv := parseManifest(raw)["version"]; mv != "" {
			oldVersion = mv
		}
	}

	scriptPath := filepath.Join(workDir, "upgrade-helper.sh")
	script := fnosUpgradeScript(layout, workDir, stageDir, pkgPath, targetVersion, oldVersion)
	if err := os.WriteFile(scriptPath, []byte(script), 0o700); err != nil {
		return errors.New("写入升级脚本失败")
	}
	// 清理旧结果文件，避免状态轮询读到上次记录。
	for _, name := range []string{"install.result", "install.target", "install.error"} {
		_ = os.Remove(filepath.Join(workDir, name))
	}

	// 独立会话运行升级脚本：管理器被 stop 后脚本仍可继续完成替换与启动。
	launchLog, err := os.OpenFile(filepath.Join(workDir, "upgrade-launch.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return errors.New("写入升级日志失败")
	}
	defer func() { _ = launchLog.Close() }()
	cmd := exec.Command("/bin/sh", scriptPath)
	cmd.Env = os.Environ()
	cmd.Dir = workDir
	cmd.Stdout = launchLog
	cmd.Stderr = launchLog
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("启动升级脚本失败：%v", err)
	}
	_ = cmd.Process.Release()
	return nil
}

// coreBinaryNames 返回 Linux 内核包中需要安装的文件（core 在前）。
func coreBinaryNames() []string {
	return []string{"easytier-core", "easytier-cli"}
}

// coreUpdateSupported 判断内核所在目录是否可写（飞牛 root 环境与本地开发均可）。
func (s *Server) coreUpdateSupported() bool {
	if s == nil || s.coreBin == "" {
		return false
	}
	return dirWritable(filepath.Dir(s.coreBin))
}

// hideChildWindow 在 Linux 无需隐藏子进程窗口。
func hideChildWindow(cmd *exec.Cmd) {}
