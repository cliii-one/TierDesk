//go:build !windows

package main

import "os/exec"

// defaultDataDir 返回非 Windows 平台的默认数据目录。
// 飞牛环境由 TRIM_PKGVAR 覆盖，本地开发使用 ./data。
func defaultDataDir() string { return "./data" }

// defaultBinDir 返回非 Windows 平台的默认内核目录。
// 飞牛环境由 TRIM_APPDEST/bin 覆盖，本地开发使用 ./build。
func defaultBinDir() string { return "./build" }

// openBrowser 尝试用系统默认浏览器打开地址（仅桌面模式调用，失败忽略）。
func openBrowser(url string) {
	if p, err := exec.LookPath("xdg-open"); err == nil {
		_ = exec.Command(p, url).Start()
	}
}

// isDesktopSupported 表示该平台是否默认以桌面模式运行。
func isDesktopSupported() bool { return false }

// binaryName 返回当前平台的可执行文件名（Unix 不改名）。
func binaryName(name string) string { return name }
