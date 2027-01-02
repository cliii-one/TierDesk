// Package desktop 提供桌面模式下的原生应用窗口。
// Windows 使用 WebView2 显示界面（无需打开浏览器）；其他平台不支持原生窗口，
// 调用方根据 Run 的返回值回退到系统浏览器。
package desktop

import "errors"

// ErrUnsupported 表示当前平台不支持原生窗口（非 Windows）。
var ErrUnsupported = errors.New("当前平台不支持原生窗口")

// ErrRuntimeMissing 表示系统未安装 Microsoft Edge WebView2 Runtime。
var ErrRuntimeMissing = errors.New("未检测到 Microsoft Edge WebView2 Runtime")

// Options 原生窗口参数。
type Options struct {
	// URL 窗口加载的本地管理页面地址（如 http://127.0.0.1:18080/）。
	URL string
	// Title 窗口标题。
	Title string
	// Width / Height 初始窗口大小（像素）。
	Width  int
	Height int
	// DataPath WebView2 用户数据目录，避免写入程序目录或系统默认位置。
	DataPath string
	// MinimizeToTray 点击窗口关闭按钮时隐藏到系统托盘而不是退出程序（仅 Windows 有效）。
	MinimizeToTray bool
	// OnMinimized 窗口最小化到托盘时回调（用于弹出托盘提示）。
	OnMinimized func()
}

// Run 打开原生应用窗口并阻塞，直到窗口被关闭。
// 返回 nil 表示窗口正常打开并已关闭；返回错误表示当前环境无法显示原生窗口，
// 调用方应记录原因并用系统浏览器打开页面。
func Run(opts Options) error {
	return run(opts)
}

// Close 请求关闭原生窗口（可从任意 goroutine 调用；窗口未打开时无操作）。
func Close() {
	closeWindow()
}

// Focus 把原生窗口恢复到前台；返回 true 表示存在原生窗口并已聚焦，
// 返回 false 表示当前没有原生窗口（由调用方决定是否用浏览器打开页面）。
func Focus() bool {
	return focusWindow()
}

// FocusExisting 尝试把已运行的 TierDesk 原生窗口恢复到前台（用于单实例：再次启动时聚焦已有窗口）。
// 返回 true 表示找到并已聚焦已有窗口；false 表示没有找到（如当前平台无原生窗口）。
func FocusExisting() bool {
	return focusExistingWindow()
}

// NotifyUnavailable 在原生窗口不可用时给出用户可见的提示（Windows 弹窗，其他平台无操作）。
func NotifyUnavailable(err error) {
	notifyUnavailable(err)
}
