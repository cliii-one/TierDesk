//go:build !windows

package desktop

// run 在非 Windows 平台不支持原生窗口，返回 false 让调用方回退到浏览器。
func run(Options) bool { return false }

func closeWindow()      {}
func focusWindow() bool { return false }
