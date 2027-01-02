//go:build windows

package desktop

import (
	"runtime"
	"sync"
	"syscall"

	webview2 "github.com/jchv/go-webview2"
)

var (
	mu sync.Mutex
	wv webview2.WebView
)

// Win32 窗口操作常量。
const (
	swRestore = 9
	swShow    = 5
	wmClose   = 0x0010
)

var (
	user32Desktop     = syscall.NewLazyDLL("user32.dll")
	procShowWindow    = user32Desktop.NewProc("ShowWindow")
	procSetForeground = user32Desktop.NewProc("SetForegroundWindow")
	procPostMessageW  = user32Desktop.NewProc("PostMessageW")
)

// run 在 Windows 上用 WebView2 打开原生窗口并运行消息循环（阻塞）。
// WebView2 Runtime 缺失或加载失败时返回 false，由调用方回退到浏览器。
func run(opts Options) bool {
	// 原生窗口与消息循环必须固定在同一个 OS 线程上。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	width := opts.Width
	if width <= 0 {
		width = 1180
	}
	height := opts.Height
	if height <= 0 {
		height = 800
	}
	title := opts.Title
	if title == "" {
		title = "TierDesk"
	}
	// go-webview2 失败时返回 nil（例如未安装 WebView2 Runtime）。
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:    false,
		DataPath: opts.DataPath,
		WindowOptions: webview2.WindowOptions{
			Title:  title,
			Width:  uint(width),
			Height: uint(height),
			Center: true,
			// 图标资源由 go-winres 以 ID 1 嵌入 TierDesk.exe（见 packaging/windows/winres.json）。
			IconId: 1,
		},
	})
	if w == nil {
		return false
	}
	mu.Lock()
	wv = w
	mu.Unlock()

	w.Navigate(opts.URL)
	w.Run()

	mu.Lock()
	if wv == w {
		wv = nil
	}
	mu.Unlock()
	return true
}

// closeWindow 向窗口发送 WM_CLOSE，使其正常走关闭流程并结束消息循环。
func closeWindow() {
	mu.Lock()
	w := wv
	mu.Unlock()
	if w == nil {
		return
	}
	if hwnd := w.Window(); hwnd != nil {
		_, _, _ = procPostMessageW.Call(uintptr(hwnd), wmClose, 0, 0)
	}
}

// focusWindow 把窗口从最小化恢复并置于前台；没有窗口时返回 false。
func focusWindow() bool {
	mu.Lock()
	w := wv
	mu.Unlock()
	if w == nil {
		return false
	}
	hwnd := w.Window()
	if hwnd == nil {
		return false
	}
	_, _, _ = procShowWindow.Call(uintptr(hwnd), swRestore)
	_, _, _ = procShowWindow.Call(uintptr(hwnd), swShow)
	_, _, _ = procSetForeground.Call(uintptr(hwnd))
	return true
}
