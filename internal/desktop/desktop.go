// Package desktop 提供桌面模式下的原生应用窗口。
// Windows 使用 WebView2 显示界面（无需打开浏览器）；其他平台为空实现，
// 调用方根据 Run 的返回值回退到系统浏览器。
package desktop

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
}

// Run 打开原生应用窗口并阻塞，直到窗口被关闭或调用 Close。
// 返回 true 表示当前平台已成功运行原生窗口；返回 false 表示当前平台不支持原生窗口，
// 调用方应回退到系统浏览器打开页面。
func Run(opts Options) bool {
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
