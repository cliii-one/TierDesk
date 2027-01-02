//go:build windows

package tray

import (
	_ "embed"
	"os"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

//go:embed tierdesk.ico
var iconData []byte

// Win32 消息与常量（见 Windows SDK shellapi.h / winuser.h）。
const (
	wmApp            = 0x8000
	wmTrayCallback   = wmApp + 1
	wmDestroy        = 0x0002
	wmClose          = 0x0010
	wmNull           = 0x0000
	wmCommand        = 0x0111
	wmLButtonUp      = 0x0202
	wmLButtonDblClk  = 0x0203
	wmRButtonUp      = 0x0205
	nimAdd           = 0x0000
	nimModify        = 0x0001
	nimDelete        = 0x0002
	nifMessage       = 0x0001
	nifIcon          = 0x0002
	nifTip           = 0x0004
	nifInfo          = 0x0010
	niifInfo         = 0x00000001
	mfString         = 0x0000
	tpmRightButton   = 0x0002
	tpmBottomAligned = 0x0020
	imageIcon        = 1
	lrLoadFromFile   = 0x0010
	lrDefaultSize    = 0x0040
	idiApplication   = 32512
	idOpen           = 1
	idQuit           = 2
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procPostMessageW        = user32.NewProc("PostMessageW")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procCreatePopupMenu     = user32.NewProc("CreatePopupMenu")
	procAppendMenuW         = user32.NewProc("AppendMenuW")
	procTrackPopupMenu      = user32.NewProc("TrackPopupMenu")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procGetCursorPos        = user32.NewProc("GetCursorPos")
	procLoadImageW          = user32.NewProc("LoadImageW")
	procDestroyIcon         = user32.NewProc("DestroyIcon")
	procLoadIconW           = user32.NewProc("LoadIconW")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procShellNotifyIconW    = shell32.NewProc("Shell_NotifyIconW")
)

// point 对应 Win32 POINT。
type point struct {
	X, Y int32
}

// msg 对应 Win32 MSG（x64 布局：hwnd 8、message 4+padding、wParam/lParam 各 8、time 4、pt 8）。
type msg struct {
	Hwnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      point
}

// wndClassExW 对应 Win32 WNDCLASSEXW。
type wndClassExW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

// guid 对应 Win32 GUID（4+2+2+8 字节，4 字节对齐）。
type guid struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

// notifyIconDataW 对应 Win32 NOTIFYICONDATAW（Vista+ 完整结构）。
type notifyIconDataW struct {
	CbSize           uint32
	HWnd             uintptr
	UID              uint32
	UFlags           uint32
	UCallbackMessage uint32
	HIcon            uintptr
	SzTip            [128]uint16
	DwState          uint32
	DwStateMask      uint32
	SzInfo           [256]uint16
	UVersion         uint32
	SzInfoTitle      [64]uint16
	DwInfoFlags      uint32
	GuidItem         guid
	HBalloonIcon     uintptr
}

var (
	mu       sync.Mutex
	opts     Options
	started  bool
	ready    bool
	readyCh  chan struct{}
	trayHwnd uintptr
	done     chan struct{}
)

// Start 在独立线程启动托盘消息循环（非阻塞）。
func Start(options Options) {
	mu.Lock()
	if started {
		mu.Unlock()
		return
	}
	started = true
	opts = options
	done = make(chan struct{})
	readyCh = make(chan struct{})
	ready = false
	rc := readyCh
	mu.Unlock()
	go run()
	// 等待托盘图标创建完成（通常只需几毫秒），让调用方据此决定是否启用“关闭最小化到托盘”。
	select {
	case <-rc:
	case <-time.After(2 * time.Second):
	}
}

// Ready 返回托盘图标是否已成功创建。
func Ready() bool {
	mu.Lock()
	defer mu.Unlock()
	return started && ready
}

// Stop 请求托盘退出并等待消息循环结束。
func Stop() {
	mu.Lock()
	started := started
	d := done
	mu.Unlock()
	if !started || d == nil {
		return
	}
	// 最多等 2 秒让托盘窗口创建完成（Start 是异步的），避免创建过程中退出导致空转。
	deadline := time.Now().Add(2 * time.Second)
	var hwnd uintptr
	for {
		mu.Lock()
		hwnd = trayHwnd
		mu.Unlock()
		if hwnd != 0 || time.Now().After(deadline) {
			break
		}
		select {
		case <-d:
			return
		case <-time.After(10 * time.Millisecond):
		}
	}
	if hwnd != 0 {
		_, _, _ = procPostMessageW.Call(hwnd, wmClose, 0, 0)
	}
	<-d
}

// run 在锁定 OS 线程上创建隐藏窗口与托盘图标并运行消息循环。
func run() {
	defer close(done)
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hInstance, _, _ := procGetModuleHandleW.Call(0)
	icon := loadTrayIcon()
	defer func() {
		if icon != 0 {
			_, _, _ = procDestroyIcon.Call(icon)
		}
	}()

	className, _ := syscall.UTF16PtrFromString("TierDeskTrayWindow")
	wc := wndClassExW{
		CbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		LpfnWndProc:   syscall.NewCallback(wndProc),
		HInstance:     hInstance,
		LpszClassName: className,
	}
	_, _, _ = procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	hwnd, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(className)),
		0, 0, 0, 0, 0, 0, 0, hInstance, 0,
	)
	mu.Lock()
	trayHwnd = hwnd
	ready = hwnd != 0
	rc := readyCh
	onQuit := opts.OnQuit
	mu.Unlock()
	if rc != nil {
		select {
		case <-rc:
		default:
			close(rc)
		}
	}
	if hwnd == 0 {
		// 创建托盘窗口失败：不触发 OnQuit，主程序继续以无托盘方式运行。
		return
	}
	// 消息循环结束后才通知主程序退出（用户点击了托盘“退出”或系统关闭）。
	defer func() {
		if onQuit != nil {
			onQuit()
		}
	}()

	nid := notifyIconDataW{
		CbSize:           uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:             hwnd,
		UID:              1,
		UFlags:           nifMessage | nifIcon | nifTip,
		UCallbackMessage: wmTrayCallback,
		HIcon:            icon,
	}
	copyUTF16(nid.SzTip[:], "TierDesk")
	_, _, _ = procShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid)))
	defer func() {
		_, _, _ = procShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
	}()

	var m msg
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// wndProc 是托盘隐藏窗口的窗口过程。
// 参数统一用 uintptr 以兼容 syscall.NewCallback。
func wndProc(hwnd, message, wparam, lparam uintptr) uintptr {
	switch uint32(message) {
	case wmTrayCallback:
		switch uint32(lparam) & 0xFFFF {
		case wmLButtonUp, wmLButtonDblClk:
			openTray()
		case wmRButtonUp:
			showTrayMenu(hwnd)
		}
		return 0
	case wmCommand:
		switch uint16(wparam & 0xFFFF) {
		case idOpen:
			openTray()
		case idQuit:
			_, _, _ = procDestroyWindow.Call(hwnd)
		}
		return 0
	case wmDestroy:
		_, _, _ = procPostQuitMessage.Call(0)
		return 0
	case wmClose:
		_, _, _ = procDestroyWindow.Call(hwnd)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, message, wparam, lparam)
	return r
}

// showTrayMenu 在鼠标位置弹出托盘菜单。
func showTrayMenu(hwnd uintptr) {
	hmenu, _, _ := procCreatePopupMenu.Call()
	if hmenu == 0 {
		return
	}
	openLabel, _ := syscall.UTF16PtrFromString("打开 TierDesk")
	quitLabel, _ := syscall.UTF16PtrFromString("退出")
	_, _, _ = procAppendMenuW.Call(hmenu, mfString, idOpen, uintptr(unsafe.Pointer(openLabel)))
	_, _, _ = procAppendMenuW.Call(hmenu, mfString, idQuit, uintptr(unsafe.Pointer(quitLabel)))
	var pt point
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	_, _, _ = procSetForegroundWindow.Call(hwnd)
	_, _, _ = procTrackPopupMenu.Call(hmenu, tpmRightButton|tpmBottomAligned, uintptr(pt.X), uintptr(pt.Y), 0, hwnd, 0)
	// 让菜单在点击外部时正确关闭。
	_, _, _ = procPostMessageW.Call(hwnd, wmNull, 0, 0)
}

// NotifyMinimized 弹出托盘气泡提示：窗口已最小化到托盘，右键托盘图标可退出。
func NotifyMinimized() {
	mu.Lock()
	hwnd := trayHwnd
	ok := started && ready && hwnd != 0
	mu.Unlock()
	if !ok {
		return
	}
	nid := notifyIconDataW{
		CbSize:      uint32(unsafe.Sizeof(notifyIconDataW{})),
		HWnd:        hwnd,
		UID:         1,
		UFlags:      nifInfo,
		DwInfoFlags: niifInfo,
	}
	copyUTF16(nid.SzInfoTitle[:], "TierDesk")
	copyUTF16(nid.SzInfo[:], "TierDesk 已最小化到托盘，右键托盘图标可退出")
	_, _, _ = procShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

// openTray 点击托盘图标/菜单「打开 TierDesk」时回调主程序（聚焦窗口或打开页面）。
func openTray() {
	mu.Lock()
	fn := opts.OnOpen
	mu.Unlock()
	if fn != nil {
		fn()
	}
}

// loadTrayIcon 把内嵌的 ICO 写入临时文件后加载为 HICON；失败时回退系统默认图标。
func loadTrayIcon() uintptr {
	f, err := os.CreateTemp("", "tierdesk-*.ico")
	if err == nil {
		path := f.Name()
		_, werr := f.Write(iconData)
		_ = f.Close()
		if werr == nil {
			p, _ := syscall.UTF16PtrFromString(path)
			h, _, _ := procLoadImageW.Call(0, uintptr(unsafe.Pointer(p)), imageIcon, 0, 0, lrLoadFromFile|lrDefaultSize)
			_ = os.Remove(path)
			if h != 0 {
				return h
			}
		} else {
			_ = os.Remove(path)
		}
	}
	h, _, _ := procLoadIconW.Call(0, idiApplication)
	return h
}

// copyUTF16 把字符串复制到定长 UTF-16 缓冲区并保证以 0 结尾。
func copyUTF16(dst []uint16, s string) {
	u, err := syscall.UTF16FromString(s)
	if err != nil {
		return
	}
	n := len(u)
	if n > len(dst) {
		n = len(dst)
		u = u[:n]
		u[n-1] = 0
	}
	copy(dst[:n], u)
}
