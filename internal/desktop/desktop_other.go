//go:build !windows

package desktop

// run 在非 Windows 平台不支持原生窗口。
func run(Options) error { return ErrUnsupported }

func closeWindow() {}

func focusWindow() bool { return false }

func focusExistingWindow() bool { return false }

func notifyUnavailable(error) {}
