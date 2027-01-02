//go:build windows

package api

import (
	"os/exec"
	"syscall"
)

// selfUpdateSupported Windows 版支持应用内更新（静默运行下载的安装程序）。
func selfUpdateSupported() bool {
	return true
}

// startPlatformInstall 静默运行下载好的安装程序：
// /S 静默安装，/AUTOUPDATE 让安装程序在替换文件完成后自动启动新版 TierDesk。
func (s *Server) startPlatformInstall(filePath, targetVersion string) error {
	cmd := exec.Command(filePath, "/S", "/AUTOUPDATE")
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

// coreBinaryNames 返回 Windows 内核包中需要安装的文件（core 在前）。
func coreBinaryNames() []string {
	return []string{"easytier-core.exe", "easytier-cli.exe", "wintun.dll", "WinDivert64.sys", "Packet.dll"}
}

// coreUpdateSupported Windows 版支持内核在线更新。
func (s *Server) coreUpdateSupported() bool { return true }

// hideChildWindow 让版本探测等子进程不弹出控制台窗口。
func hideChildWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
}
