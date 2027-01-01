// TierDesk 管理器入口：装配存储、进程管理、CLI 与 HTTP 服务。
// 生产模式监听飞牛统一网关的 Unix Socket；开发模式可监听本机 TCP 并跳过网关鉴权。
package main

import (
	"context"
	"embed"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"tierdesk/internal/api"
	"tierdesk/internal/easytier"
)

// web 目录随二进制内嵌，部署时不需要单独携带前端文件。
//
//go:embed web
var webEmbed embed.FS

// version 由构建脚本通过 -ldflags "-X main.version=..." 注入。
var version = "0.1.0"

func main() {
	var (
		dataDirFlag = flag.String("data-dir", "", "数据目录（默认取 TRIM_PKGVAR 或 ./data）")
		binDirFlag  = flag.String("bin-dir", "", "内核与 CLI 所在目录（默认取 TRIM_APPDEST/bin 或 ./build）")
		devAddr     = flag.String("dev-addr", "", "开发模式监听地址（如 127.0.0.1:18080），跳过网关鉴权")
		listenFlag  = flag.String("listen", "", "Unix Socket 路径（默认取 TRIM_APPDEST/<appname>.sock）")
		appNameFlag = flag.String("app-name", "", "应用名（默认取 TRIM_APPNAME 或 tierdesk）")
		showVersion = flag.Bool("version", false, "打印版本后退出")
	)
	flag.Parse()
	if *showVersion {
		fmt.Println(version)
		return
	}

	appName := firstNonEmpty(*appNameFlag, os.Getenv("TRIM_APPNAME"), "tierdesk")
	appDest := os.Getenv("TRIM_APPDEST")
	dataDir := firstNonEmpty(*dataDirFlag, os.Getenv("TRIM_PKGVAR"), "./data")
	binDir := firstNonEmpty(*binDirFlag, joinIfNotEmpty(appDest, "bin"), "./build")
	prefix := firstNonEmpty(os.Getenv("GATEWAY_PREFIX"), "/app/"+appName)
	devMode := *devAddr != ""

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
	cli := easytier.NewCLI(filepath.Join(binDir, "easytier-cli"))
	coreBin := filepath.Join(binDir, "easytier-core")
	sup := easytier.NewSupervisor(dataDir, binDir, store, cli)
	coreVersion := easytier.CoreVersion(coreBin)

	server := api.NewServer(api.Config{
		AppName:       appName,
		Version:       version,
		CoreVersion:   coreVersion,
		Hostname:      hostname,
		GatewayPrefix: prefix,
		DevMode:       devMode,
		WebFS:         webFS,
	}, store, sup, cli, coreBin)

	// 监听：开发模式用 TCP，生产模式用统一网关 Unix Socket。
	var (
		ln          net.Listener
		socketPath  string
		listenLabel string
	)
	if devMode {
		ln, err = net.Listen("tcp", *devAddr)
		listenLabel = *devAddr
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
	sup.AutoRestore()

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	select {
	case <-ctx.Done():
		log.Printf("[manager] 收到退出信号，正在停止服务…")
	case err := <-serveErr:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Printf("[manager] HTTP 服务异常退出: %v", err)
		}
	}

	// 优雅退出：先停 HTTP（最多 8 秒），再停止内核进程（会等待子进程退出）。
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	sup.Shutdown()
	log.Printf("[manager] 已退出")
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
