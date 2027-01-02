//go:build !windows

package tray

// Start 在非 Windows 平台不显示托盘图标。
func Start(opts Options) {}

// Stop 在非 Windows 平台无操作。
func Stop() {}
