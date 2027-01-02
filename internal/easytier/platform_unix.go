//go:build !windows

package easytier

import (
	"os/exec"
	"syscall"
)

// executableName 返回当前平台的可执行文件名。Unix 下不带后缀，Windows 下补 .exe。
func executableName(name string) string {
	return name
}

// configureChildProcess 让内核子进程进入独立进程组，停止时可以连同其派生的子进程一起结束。
func configureChildProcess(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// signalProcessTree 向内核子进程所在的整个进程组发送信号；force 为 true 时强制结束。
// Unix 下先发 SIGTERM 让内核清理 TUN 与路由，超时后再 SIGKILL。
func signalProcessTree(pid int, force bool) {
	if pid <= 0 {
		return
	}
	sig := syscall.SIGTERM
	if force {
		sig = syscall.SIGKILL
	}
	_ = syscall.Kill(-pid, sig)
}

// attachChildToJob 仅在 Windows 下使用（Job Object 防止父进程退出后内核残留），Unix 无操作。
func attachChildToJob(pid int) {}
