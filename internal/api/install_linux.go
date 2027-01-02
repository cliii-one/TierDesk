//go:build linux

package api

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// defaultAppcenterCLI 是飞牛 fnOS 应用中心命令的默认路径。
const defaultAppcenterCLI = "/usr/trim/bin/appcenter-cli"

// findAppcenterCLI 返回可用的飞牛应用中心命令；
// 测试或特殊环境可通过 TIERDESK_APPCENTER_CLI 指定替身脚本。
func findAppcenterCLI() string {
	if v := strings.TrimSpace(os.Getenv("TIERDESK_APPCENTER_CLI")); v != "" {
		return v
	}
	if p, err := exec.LookPath("appcenter-cli"); err == nil {
		return p
	}
	if st, err := os.Stat(defaultAppcenterCLI); err == nil && !st.IsDir() {
		return defaultAppcenterCLI
	}
	return ""
}

// selfUpdateSupported 在飞牛环境（存在应用中心命令）下支持应用内更新。
func selfUpdateSupported() bool {
	return findAppcenterCLI() != ""
}

// startPlatformInstall 在独立会话中运行应用中心安装命令：
// 升级流程可能停止当前管理器，独立会话可保证 appcenter-cli 继续执行完成；
// 安装日志与退出码写入数据目录的 updates/ 下，便于失败排查与状态轮询。
func (s *Server) startPlatformInstall(filePath string) error {
	cli := findAppcenterCLI()
	if cli == "" {
		return fmt.Errorf("未找到飞牛应用中心命令 appcenter-cli")
	}
	workDir := s.updateWorkDir()
	logPath := filepath.Join(workDir, "install.log")
	resultPath := filepath.Join(workDir, "install.result")
	_ = os.Remove(resultPath)
	// 用 sh 包一层：执行安装、记录输出，并把退出码写入结果文件。
	script := `"$1" install-fpk "$2" > "$3" 2>&1; echo $? > "$4"`
	cmd := exec.Command("/bin/sh", "-c", script, "tierdesk-update", cli, filePath, logPath, resultPath)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

// readPlatformInstallResult 读取应用中心安装结果：
// 结果文件不存在表示安装仍在进行；退出码 0 表示安装成功，否则附上安装日志尾部。
func readPlatformInstallResult(workDir string) (done, ok bool, detail string) {
	raw, err := os.ReadFile(filepath.Join(workDir, "install.result"))
	if err != nil {
		return false, false, ""
	}
	code, convErr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if convErr != nil {
		return false, false, ""
	}
	if code == 0 {
		return true, true, "应用中心已完成安装，正在重启服务…"
	}
	logTail := ""
	if b, err := os.ReadFile(filepath.Join(workDir, "install.log")); err == nil {
		tail := strings.TrimSpace(string(b))
		if len(tail) > 400 {
			tail = tail[len(tail)-400:]
		}
		if tail != "" {
			logTail = "：" + strings.Join(strings.Fields(tail), " ")
		}
	}
	return true, false, fmt.Sprintf("应用中心安装失败（退出码 %d）%s", code, logTail)
}
