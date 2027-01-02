// TierDesk 管理器入口：装配存储、进程管理、CLI 与 HTTP 服务。
// - 飞牛 fnOS：监听统一网关 Unix Socket；
// - Windows / 桌面模式（--desktop，Windows 默认开启）：监听本机回环 TCP，自动打开浏览器并可驻留托盘；
// - 开发模式（--dev-addr）：监听指定本机 TCP 并跳过网关鉴权。
package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"tierdesk/internal/api"
	"tierdesk/internal/desktop"
	"tierdesk/internal/easytier"
	"tierdesk/internal/tray"
)

// web 目录随二进制内嵌，部署时不需要单独携带前端文件。
//
//go:embed web
var webEmbed embed.FS

// version 由构建脚本通过 -ldflags "-X main.version=..." 注入。
var version = "0.1.0"

func main() {
	var (
		dataDirFlag = flag.String("data-dir", "", "数据目录（Windows 默认 %APPDATA%\\TierDesk；飞牛取 TRIM_PKGVAR；其他默认 ./data）")
		binDirFlag  = flag.String("bin-dir", "", "内核与 CLI 所在目录（Windows 默认程序目录；飞牛取 TRIM_APPDEST/bin；其他默认 ./build）")
		devAddr     = flag.String("dev-addr", "", "开发模式监听地址（如 127.0.0.1:18080），跳过网关鉴权")
		listenFlag  = flag.String("listen", "", "Unix Socket 路径（默认取 TRIM_APPDEST/<appname>.sock）")
		appNameFlag = flag.String("app-name", "", "应用名（默认取 TRIM_APPNAME 或 tierdesk）")
		desktopFlag = flag.Bool("desktop", isDesktopSupported(), "桌面模式：监听本机回环地址、跳过网关鉴权、自动打开浏览器（Windows 默认开启）")
		browserFlag = flag.Bool("browser", false, "桌面模式下用系统浏览器打开页面（默认 Windows 使用原生窗口，其他平台自动回退浏览器）")
		showVersion = flag.Bool("version", false, "打印版本后退出")
	)
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	appName := firstNonEmpty(*appNameFlag, os.Getenv("TRIM_APPNAME"), "tierdesk")
	appDest := os.Getenv("TRIM_APPDEST")
	dataDir := firstNonEmpty(*dataDirFlag, os.Getenv("TRIM_PKGVAR"), defaultDataDir())
	binDir := firstNonEmpty(*binDirFlag, joinIfNotEmpty(appDest, "bin"), defaultBinDir())
	prefix := firstNonEmpty(os.Getenv("GATEWAY_PREFIX"), "/app/"+appName)

	// 桌面模式与开发模式都使用本机 TCP 监听并跳过网关鉴权；
	// 飞牛生产模式（普通 Linux 且未指定 --desktop/--dev-addr）继续走统一网关 Unix Socket。
	desktopMode := *desktopFlag
	if *devAddr != "" {
		desktopMode = false
	}
	devMode := *devAddr != "" || desktopMode

	hostname, err := os.Hostname()
	if err != nil || hostname == "" {
		hostname = "fnos"
	}

	// 内嵌前端资源（fs.Sub 取出 web 子目录，静态路由只认白名单文件）。
	webFS, err := fs.Sub(webEmbed, "web")
	if err != nil {
		log.Fatalf("[manager] 加载内嵌前端资源失败: %v", err)
	}

	// 依赖装配。
	store := easytier.NewStore(dataDir)
	if err := store.EnsureDirs(); err != nil {
		log.Fatalf("[manager] 初始化数据目录失败: %v", err)
	}
	cli := easytier.NewCLI(filepath.Join(binDir, binaryName("easytier-cli")))
	coreBin := filepath.Join(binDir, binaryName("easytier-core"))
	sup := easytier.NewSupervisor(dataDir, binDir, store, cli)
	coreVersion := easytier.CoreVersion(coreBin)

	// 桌面模式（GUI 程序）没有控制台：把日志同时写入数据目录，便于排查问题。
	if desktopMode {
		logPath := filepath.Join(store.LogsDir(), "manager.log")
		if f, openErr := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600); openErr == nil {
			defer func() { _ = f.Close() }()
			// 文件放前面：Windows GUI 模式下 stderr 无效，先写文件再写 stderr（写 stderr 失败不影响日志落盘）。
			log.SetOutput(io.MultiWriter(f, os.Stderr))
		}
	}

	server := api.NewServer(api.Config{
		AppName:       appName,
		Version:       version,
		CoreVersion:   coreVersion,
		Hostname:      hostname,
		GatewayPrefix: prefix,
		DevMode:       devMode,
		WebFS:         webFS,
		DataDir:       dataDir,
	}, store, sup, cli, coreBin)

	// 监听：桌面模式与开发模式用本机 TCP，飞牛生产模式用统一网关 Unix Socket。
	var (
		ln          net.Listener
		socketPath  string
		listenLabel string
		pageURL     string
	)
	if desktopMode {
		addr := firstNonEmpty(*devAddr, "127.0.0.1:18080")
		var alreadyRunning bool
		ln, listenLabel, alreadyRunning, err = listenDesktop(addr)
		if err != nil {
			log.Fatalf("[manager] 监听 %s 失败: %v", addr, err)
		}
		if alreadyRunning {
			// 已有 TierDesk 实例在监听：优先把已有窗口切到前台，找不到窗口时才用浏览器打开页面。
			url := "http://" + listenLabel + "/"
			if desktop.FocusExisting() {
				log.Printf("[manager] 检测到已有 TierDesk 实例在运行，已切换到已有窗口")
			} else {
				log.Printf("[manager] 检测到已有 TierDesk 实例在运行，打开 %s", url)
				openBrowser(url)
			}
			return
		}
		pageURL = "http://" + listenLabel + "/"
	} else if devMode {
		ln, err = net.Listen("tcp", *devAddr)
		listenLabel = *devAddr
		pageURL = "http://" + listenLabel + "/"
		if err != nil {
			log.Fatalf("[manager] 监听 %s 失败: %v", listenLabel, err)
		}
	} else {
		socketPath = firstNonEmpty(*listenFlag, joinIfNotEmpty(appDest, appName+".sock"))
		if !filepath.IsAbs(socketPath) {
			if abs, absErr := filepath.Abs(socketPath); absErr == nil {
				socketPath = abs
			}
		}
		if err = os.MkdirAll(filepath.Dir(socketPath), 0o755); err == nil {
			// 上一次进程异常退出可能留下 socket 文件，bind 前先清理。
			_ = os.Remove(socketPath)
			ln, err = net.Listen("unix", socketPath)
		}
		if err == nil {
			// 飞牛统一网关以另一用户连接该 socket，权限放宽到 0666（与飞牛网关应用惯例一致）。
			_ = os.Chmod(socketPath, 0o666)
		}
		listenLabel = socketPath
	}
	if err != nil {
		log.Fatalf("[manager] 监听 %s 失败: %v", listenLabel, err)
	}
	defer func() {
		if socketPath != "" {
			_ = os.Remove(socketPath)
		}
	}()

	srv := &http.Server{
		Handler:           server,
		ReadHeaderTimeout: 10 * time.Second,
	}

	// 先启动监听，再异步恢复上次运行的配置（恢复失败不影响管理页面打开）。
	serveErr := make(chan error, 1)
	go func() {
		serveErr <- srv.Serve(ln)
	}()
	log.Printf("[manager] TierDesk %s 已启动，监听 %s（网关前缀 %s，数据目录 %s）", version, listenLabel, prefix, dataDir)

	// 退出触发：系统信号、托盘“退出”菜单、关闭原生窗口或 HTTP 服务异常退出。
	quitCh := make(chan struct{})
	var quitOnce sync.Once
	requestQuit := func() {
		quitOnce.Do(func() { close(quitCh) })
	}

	// 桌面模式下的原生窗口：Windows 使用 WebView2 原生窗口（像普通桌面软件一样，不需要浏览器）；
	// 其他平台、指定 --browser 或 WebView2 不可用时回退到系统浏览器。
	var windowDone chan struct{}
	if desktopMode {
		tray.Start(tray.Options{
			OnOpen: func() {
				// 托盘“打开 TierDesk”：优先把原生窗口恢复到前台，没有窗口时用浏览器打开页面。
				if !desktop.Focus() {
					openBrowser(pageURL)
				}
			},
			OnQuit: requestQuit,
		})
		if *browserFlag || !isDesktopSupported() {
			openBrowser(pageURL)
		} else {
			windowDone = make(chan struct{})
			// 托盘可用时：点击窗口关闭按钮（X）最小化到右下角托盘，托盘菜单“退出”才真正退出。
			go runDesktopWindow(pageURL, dataDir, tray.Ready(), tray.NotifyMinimized, windowDone)
		}
	}

	sup.AutoRestore()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	select {
	case <-ctx.Done():
		log.Printf("[manager] 收到退出信号，正在停止服务…")
	case <-quitCh:
		log.Printf("[manager] 收到退出请求，正在停止服务…")
	case <-windowDone:
		log.Printf("[manager] 窗口已关闭，正在停止服务…")
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[manager] HTTP 服务异常退出: %v", err)
		}
	}

	// 优雅退出：先关闭窗口与托盘，再停 HTTP（最多 8 秒），最后停止内核进程（会等待子进程退出）。
	desktop.Close()
	if windowDone != nil {
		select {
		case <-windowDone:
		case <-time.After(3 * time.Second):
		}
	}
	if desktopMode {
		tray.Stop()
	}
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	sup.Shutdown()
	log.Printf("[manager] 已退出")
}

// runDesktopWindow 打开原生应用窗口。
// Windows 下托盘可用时，点击窗口关闭按钮会最小化到托盘，只有托盘“退出”才真正关闭窗口；
// 窗口真正关闭后关闭 windowDone，通知主程序进入退出流程；
// 原生窗口不可用（如未安装 WebView2 Runtime）时回退到系统浏览器，并保持服务继续运行。
func runDesktopWindow(pageURL, dataDir string, minimizeToTray bool, onMinimized func(), windowDone chan struct{}) {
	err := desktop.Run(desktop.Options{
		URL:            pageURL,
		Title:          "TierDesk",
		DataPath:       filepath.Join(dataDir, "webview2"),
		MinimizeToTray: minimizeToTray,
		OnMinimized:    onMinimized,
	})
	if err == nil {
		close(windowDone)
		return
	}
	log.Printf("[manager] 原生窗口不可用：%v；改用系统浏览器打开 %s", err, pageURL)
	desktop.NotifyUnavailable(err)
	openBrowser(pageURL)
}

// listenDesktop 为桌面模式选择监听地址：
//   - 首选地址可监听则直接使用；
//   - 若端口被占用且已有 TierDesk 在监听，返回 alreadyRunning=true 供调用方打开页面后退出；
//   - 否则从下一个端口开始寻找空闲端口（最多尝试 50 个）。
func listenDesktop(addr string) (ln net.Listener, label string, alreadyRunning bool, err error) {
	first, firstErr := net.Listen("tcp", addr)
	if firstErr == nil {
		return first, first.Addr().String(), false, nil
	}
	if isTierDeskRunning(addr) {
		return nil, addr, true, nil
	}
	host, portStr, splitErr := net.SplitHostPort(addr)
	if splitErr != nil {
		return nil, addr, false, firstErr
	}
	port, convErr := strconv.Atoi(portStr)
	if convErr != nil || port < 1 || port > 65535 {
		return nil, addr, false, firstErr
	}
	for i := 1; i <= 50 && port+i <= 65535; i++ {
		candidate := net.JoinHostPort(host, strconv.Itoa(port+i))
		next, nextErr := net.Listen("tcp", candidate)
		if nextErr == nil {
			return next, next.Addr().String(), false, nil
		}
	}
	return nil, addr, false, firstErr
}

// isTierDeskRunning 探测指定地址上是否已有 TierDesk 在运行（通过 /api/health）。
func isTierDeskRunning(addr string) bool {
	client := &http.Client{Timeout: 1500 * time.Millisecond}
	resp, err := client.Get("http://" + addr + "/api/health")
	if err != nil {
		return false
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	var body struct {
		OK bool `json:"ok"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&body); err != nil {
		return false
	}
	return body.OK
}

// firstNonEmpty 返回第一个非空字符串。
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// joinIfNotEmpty 在 base 非空时拼接 path。
func joinIfNotEmpty(base, elem string) string {
	if base == "" {
		return ""
	}
	return filepath.Join(base, elem)
}
