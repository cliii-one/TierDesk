//go:build windows

package desktop

import (
	"errors"
	"fmt"
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
	"github.com/jchv/go-webview2/webviewloader"
)

var (
	mu sync.Mutex
	wv webview2.WebView
)

// Win32 窗口操作常量。
const (
	swHide            = 0
	swShow            = 5
	swRestore         = 9
	wmClose           = 0x0010
	wmQueryEndSession = 0x0011
	wmEndSession      = 0x0016
	// GWLP_WNDPROC：窗口过程指针在窗口扩展内存中的索引（64 位下为 -4）。
	gwlpWndProc = ^uintptr(3)
	// MessageBoxW 标志：确定按钮 + 信息图标。
	mbOK          = 0x00000000
	mbIconWarning = 0x00000030
)

var (
	user32Desktop         = syscall.NewLazyDLL("user32.dll")
	procShowWindow        = user32Desktop.NewProc("ShowWindow")
	procSetForeground     = user32Desktop.NewProc("SetForegroundWindow")
	procPostMessageW      = user32Desktop.NewProc("PostMessageW")
	procMessageBoxW       = user32Desktop.NewProc("MessageBoxW")
	procFindWindowW       = user32Desktop.NewProc("FindWindowW")
	procSwitchToThis      = user32Desktop.NewProc("SwitchToThisWindow")
	procSetWindowLongPtrW = user32Desktop.NewProc("SetWindowLongPtrW")
	procGetWindowLongPtrW = user32Desktop.NewProc("GetWindowLongPtrW")
	procCallWindowProcW   = user32Desktop.NewProc("CallWindowProcW")
	procDefWindowProcW    = user32Desktop.NewProc("DefWindowProcW")
)

// 窗口子类化相关状态：
// 点击窗口 X 时默认隐藏到托盘（最小化到右下角），只有托盘菜单“退出”或系统关机才真正关闭。
var (
	origWndProc    uintptr
	allowClose     atomic.Bool
	minimizeToTray atomic.Bool
	onMinimized    atomic.Value // func()
	// 子类化窗口过程回调必须保持引用，避免被 GC 回收。
	subclassCallback = syscall.NewCallback(windowSubclassProc)
)

// installCloseToTray 把窗口过程替换为自己的回调，以拦截关闭按钮（X）实现最小化到托盘。
// 必须在窗口所属线程上调用（run 已 LockOSThread）。
func installCloseToTray(hwnd unsafe.Pointer, opts Options) {
	if hwnd == nil {
		return
	}
	minimizeToTray.Store(opts.MinimizeToTray)
	allowClose.Store(false)
	if opts.OnMinimized != nil {
		onMinimized.Store(opts.OnMinimized)
	} else {
		onMinimized.Store(func() {})
	}
	if !opts.MinimizeToTray {
		return // 未启用“最小化到托盘”（例如托盘不可用）时保持系统默认关闭行为
	}
	hwndVal := uintptr(hwnd)
	orig, _, _ := procGetWindowLongPtrW.Call(hwndVal, gwlpWndProc)
	if orig == 0 {
		return
	}
	origWndProc = orig
	_, _, _ = procSetWindowLongPtrW.Call(hwndVal, gwlpWndProc, subclassCallback)
}

// windowSubclassProc 拦截窗口消息：
//   - WM_CLOSE：启用最小化到托盘时隐藏窗口并提示，不销毁窗口；
//   - 系统关机/注销（WM_QUERYENDSESSION / WM_ENDSESSION）：放行并允许真正关闭；
//   - 其余消息交回 WebView2 原始窗口过程处理。
func windowSubclassProc(hwnd, message, wparam, lparam uintptr) uintptr {
	switch uint32(message) {
	case wmClose:
		if minimizeToTray.Load() && !allowClose.Load() {
			_, _, _ = procShowWindow.Call(hwnd, swHide)
			if fn, ok := onMinimized.Load().(func()); ok && fn != nil {
				fn()
			}
			return 0
		}
	case wmQueryEndSession:
		allowClose.Store(true)
		return 1
	case wmEndSession:
		allowClose.Store(true)
	}
	if origWndProc != 0 {
		r, _, _ := procCallWindowProcW.Call(origWndProc, hwnd, message, wparam, lparam)
		return r
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wparam, lparam)
	return r
}

// run 在 Windows 上用 WebView2 打开原生窗口并运行消息循环（阻塞）。
// 返回 nil 表示窗口正常打开并关闭；返回错误表示无法创建窗口（如缺少 WebView2 Runtime），
// 由调用方记录日志并回退到浏览器。
func run(opts Options) error {
	// 原生窗口与消息循环必须固定在同一个 OS 线程上。
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	// WebView2 的用户数据目录需要先创建好，避免某些环境下因目录不存在初始化失败。
	if opts.DataPath != "" {
		if err := os.MkdirAll(opts.DataPath, 0o700); err != nil {
			return fmt.Errorf("创建 WebView2 数据目录失败：%v", err)
		}
	}

	// 先检测 WebView2 Runtime 是否已安装，便于给出明确提示。
	version, err := webviewloader.GetInstalledVersion()
	if err != nil {
		return fmt.Errorf("检测 WebView2 Runtime 失败：%v", err)
	}
	if version == "" {
		return ErrRuntimeMissing
	}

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
	// go-webview2 创建失败时返回 nil；同时它会把具体错误写入标准 log（已落到 manager.log）。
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
		return errors.New("创建 WebView2 窗口失败（详见 %APPDATA%\\TierDesk\\logs\\manager.log）")
	}
	// 拦截关闭按钮：隐藏到托盘而不是退出（仅当托盘可用时启用）。
	installCloseToTray(w.Window(), opts)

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
	return nil
}

// closeWindow 请求真正关闭原生窗口（托盘“退出”、应用退出或更新替换时调用）：
// 先标记允许关闭，再发送 WM_CLOSE，使窗口正常走销毁流程并结束消息循环。
func closeWindow() {
	allowClose.Store(true)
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
	// 从托盘恢复时窗口可能刚被隐藏，补充 SwitchToThisWindow 确保切到前台。
	_, _, _ = procSwitchToThis.Call(uintptr(hwnd), 1)
	return true
}

// focusExistingWindow 查找已运行的 TierDesk 原生窗口并恢复到前台。
// 单实例场景（程序已在运行，用户再次点击桌面图标）用它替代“打开浏览器”。
func focusExistingWindow() bool {
	className, _ := syscall.UTF16PtrFromString("webview")
	title, _ := syscall.UTF16PtrFromString("TierDesk")
	hwnd, _, _ := procFindWindowW.Call(uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(title)))
	if hwnd == 0 {
		// 回退：仅按标题查找（窗口类名在不同 WebView2 版本中可能变化）。
		hwnd, _, _ = procFindWindowW.Call(0, uintptr(unsafe.Pointer(title)))
	}
	if hwnd == 0 {
		return false
	}
	_, _, _ = procShowWindow.Call(hwnd, swRestore)
	_, _, _ = procShowWindow.Call(hwnd, swShow)
	_, _, _ = procSetForeground.Call(hwnd)
	// 后台进程调用 SetForegroundWindow 可能只闪烁任务栏，SwitchToThisWindow 可强制切到前台。
	_, _, _ = procSwitchToThis.Call(hwnd, 1)
	return true
}

// notifyUnavailable 在原生窗口不可用时弹出提示框，说明原因与处理方式。
func notifyUnavailable(err error) {
	msg := "TierDesk 无法显示应用窗口：\n" + err.Error()
	if errors.Is(err, ErrRuntimeMissing) {
		msg = "未检测到 Microsoft Edge WebView2 Runtime，TierDesk 需要它来显示应用窗口。\n\n" +
			"请安装 WebView2 Runtime 后重新打开 TierDesk：\n" +
			"https://go.microsoft.com/fwlink/p/?LinkId=2124703\n\n" +
			"本次将先使用浏览器打开管理页面。"
	} else {
		msg += "\n\n本次将先使用浏览器打开管理页面；详细信息见 %APPDATA%\\TierDesk\\logs\\manager.log。"
	}
	title, _ := syscall.UTF16PtrFromString("TierDesk")
	text, _ := syscall.UTF16PtrFromString(msg)
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), mbOK|mbIconWarning)
}
