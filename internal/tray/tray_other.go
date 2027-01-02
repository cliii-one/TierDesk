//go:build !windows

package tray

// Start 在非 Windows 平台不显示托盘图标。
func Start(opts Options) {}

// Stop 在非 Windows 平台无操作。
func Stop() {}

// Ready 非 Windows 平台没有托盘图标。
func Ready() bool { return false }

// NotifyMinimized 非 Windows 平台无需托盘提示。
func NotifyMinimized() {}
