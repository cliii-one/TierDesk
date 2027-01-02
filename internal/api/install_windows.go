//go:build windows

package api

import "os/exec"

// selfUpdateSupported Windows 版支持应用内更新（静默运行下载的安装程序）。
func selfUpdateSupported() bool {
	return true
}

// startPlatformInstall 静默运行下载好的安装程序：
// /S 静默安装，/AUTOUPDATE 让安装程序在替换文件完成后自动启动新版 TierDesk。
func (s *Server) startPlatformInstall(filePath string) error {
	cmd := exec.Command(filePath, "/S", "/AUTOUPDATE")
	if err := cmd.Start(); err != nil {
		return err
	}
	_ = cmd.Process.Release()
	return nil
}

// readPlatformInstallResult Windows 由安装程序结束旧进程并启动新版，无需结果文件。
func readPlatformInstallResult(workDir string) (done, ok bool, detail string) {
	return false, false, ""
}
