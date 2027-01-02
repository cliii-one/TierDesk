//go:build windows

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// defaultDataDir Windows 默认数据目录：%APPDATA%\TierDesk。
func defaultDataDir() string {
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "TierDesk")
	}
	return "./data"
}

// defaultBinDir Windows 默认内核目录：TierDesk.exe 所在目录（与 exe 同目录分发）。
func defaultBinDir() string {
	if exe, err := os.Executable(); err == nil && exe != "" {
		return filepath.Dir(exe)
	}
	return "."
}

// openBrowser 用系统默认浏览器打开地址。
func openBrowser(url string) {
	_ = exec.Command("rundll32", "url.dll,FileProtocolHandler", url).Start()
}

// isDesktopSupported Windows 默认以桌面模式运行（本机回环监听 + 托盘 + 自动打开浏览器）。
func isDesktopSupported() bool { return true }

// binaryName 返回 Windows 下的可执行文件名（自动补 .exe）。
func binaryName(name string) string {
	if strings.HasSuffix(strings.ToLower(name), ".exe") {
		return name
	}
	return name + ".exe"
}
