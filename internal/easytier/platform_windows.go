//go:build windows

package easytier

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

// Windows 进程创建标志：
//   - createNewProcessGroup：创建独立进程组，便于整组结束；
//   - createNoWindow：不创建控制台窗口（GUI 程序启动 console 子进程时避免黑框一闪一闪）。
const (
	createNewProcessGroup = 0x00000200
	createNoWindow        = 0x08000000
)

// executableName 返回 Windows 下的可执行文件名（自动补 .exe）。
func executableName(name string) string {
	if strings.HasSuffix(strings.ToLower(name), ".exe") {
		return name
	}
	return name + ".exe"
}

// configureChildProcess 让子进程不创建控制台窗口（避免屏幕闪烁），并放入独立进程组。
func configureChildProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CreationFlags: createNoWindow | createNewProcessGroup,
		HideWindow:    true,
	}
}

// signalProcessTree 结束内核子进程树。
// Windows 没有信号语义，直接使用 taskkill /T /F 结束进程及其子进程；
// 内核为无窗口进程，强制结束不会影响已写入的配置，TUN 网卡由系统驱动在进程退出后清理。
func signalProcessTree(pid int, force bool) {
	if pid <= 0 {
		return
	}
	killBin := taskkillPath()
	if killBin == "" {
		// 退路：仅结束主进程。
		if p, err := os.FindProcess(pid); err == nil {
			_ = p.Kill()
		}
		return
	}
	args := []string{"/PID", strconv.Itoa(pid), "/T"}
	// 不带 /F 对无窗口进程无效，这里统一强制结束进程树。
	args = append(args, "/F")
	cmd := exec.Command(killBin, args...)
	configureChildProcess(cmd)
	_ = cmd.Run()
}

// taskkillPath 返回系统 taskkill.exe 路径（优先 System32，避免 PATH 被篡改）。
func taskkillPath() string {
	if root := os.Getenv("SystemRoot"); root != "" {
		p := filepath.Join(root, "System32", "taskkill.exe")
		if _, err := os.Stat(p); err == nil {
			return p
		}
	}
	if p, err := exec.LookPath("taskkill"); err == nil {
		return p
	}
	return ""
}

// attachChildToJob 把内核子进程绑定到带“关闭即终止”限制的 Job Object：
// 管理器异常退出（被任务管理器结束、崩溃）时，系统会自动结束内核进程，避免留下孤儿进程。
// 失败只记录日志，不影响正常启动。
func attachChildToJob(pid int) {
	if pid <= 0 {
		return
	}
	if err := assignProcessToKillOnCloseJob(uint32(pid)); err != nil {
		fmt.Fprintf(os.Stderr, "[supervisor] 绑定内核进程到 Job Object 失败: %v\n", err)
	}
}
