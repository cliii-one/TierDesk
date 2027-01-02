// Package api 提供后端 HTTP 接口：统一网关鉴权、配置管理、运行态查询、
// WireGuard 客户端配置导出与静态前端资源托管。
package api

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"path"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	"tierdesk/internal/easytier"
)

// maxBodyBytes 单个 JSON 请求体上限（配置 TOML 上限 256KiB）。
const maxBodyBytes = 256 * 1024

// Config 是 API 服务启动配置。
type Config struct {
	AppName       string
	Version       string
	CoreVersion   string
	Hostname      string
	GatewayPrefix string // 统一网关公开前缀，如 /app/tierdesk
	DevMode       bool   // 开发模式（--dev-addr）：跳过网关身份头校验
	WebFS         fs.FS  // 内嵌前端静态资源
	DataDir       string // 运行数据目录（关于页展示）
}

// Server 聚合 API 依赖与路由。
type Server struct {
	cfg     Config
	store   *easytier.Store
	sup     *easytier.Supervisor
	cli     *easytier.CLI
	coreBin string
	mux     *http.ServeMux
	cache   statusCache
	traffic trafficCache
	routes  routeCache

	// 更新检测缓存（见 updates.go）
	updateMu        sync.Mutex
	updateAppCache  cachedUpdate
	updateCoreCache cachedUpdate

	// 应用内更新任务（见 update_install.go），同一时间只允许一个安装任务。
	installMu  sync.Mutex
	installJob *updateInstallJob

	// 内核版本缓存：内核在线更新成功后无需重启管理器即可更新展示版本（见 core_update.go）。
	coreVerMu   sync.RWMutex
	coreVersion string
}

// NewServer 创建 API 服务并注册路由。
func NewServer(cfg Config, store *easytier.Store, sup *easytier.Supervisor, cli *easytier.CLI, coreBin string) *Server {
	s := &Server{
		cfg:         cfg,
		store:       store,
		sup:         sup,
		cli:         cli,
		coreBin:     coreBin,
		coreVersion: cfg.CoreVersion,
		mux:         http.NewServeMux(),
	}
	s.registerRoutes()
	return s
}

// currentCoreVersion 返回当前运行的 EasyTier 内核版本（内核在线更新后会即时更新）。
func (s *Server) currentCoreVersion() string {
	s.coreVerMu.RLock()
	defer s.coreVerMu.RUnlock()
	if s.coreVersion != "" {
		return s.coreVersion
	}
	return s.cfg.CoreVersion
}

// setCoreVersion 更新内存中的内核版本，并让内核更新检测缓存失效。
func (s *Server) setCoreVersion(v string) {
	s.coreVerMu.Lock()
	s.coreVersion = v
	s.coreVerMu.Unlock()
	s.updateMu.Lock()
	s.updateCoreCache = cachedUpdate{}
	s.updateMu.Unlock()
}

func (s *Server) registerRoutes() {
	// 通用
	s.mux.HandleFunc("GET /api/health", s.handleHealth)
	s.mux.HandleFunc("GET /api/meta", s.handleMeta)
	s.mux.HandleFunc("GET /api/updates", s.handleUpdates)
	s.mux.HandleFunc("POST /api/updates/install", s.handleUpdateInstall)
	s.mux.HandleFunc("GET /api/updates/install/status", s.handleUpdateInstallStatus)
	s.mux.HandleFunc("GET /api/memory", s.handleMemory)

	// 运行态
	s.mux.HandleFunc("GET /api/status", s.handleStatus)
	s.mux.HandleFunc("GET /api/traffic", s.handleTraffic)
	s.mux.HandleFunc("GET /api/ports/free", s.handleFreePort)
	s.mux.HandleFunc("POST /api/configs/{name}/start", s.handleStart)
	s.mux.HandleFunc("POST /api/stop", s.handleStop)

	// 配置管理
	s.mux.HandleFunc("GET /api/configs", s.handleListConfigs)
	s.mux.HandleFunc("POST /api/configs", s.handleCreateConfig)
	s.mux.HandleFunc("POST /api/configs/preview", s.handlePreviewConfig)
	s.mux.HandleFunc("POST /api/configs/parse", s.handleParseConfig)
	s.mux.HandleFunc("GET /api/configs/{name}", s.handleGetConfig)
	s.mux.HandleFunc("PUT /api/configs/{name}", s.handleUpdateConfig)
	s.mux.HandleFunc("DELETE /api/configs/{name}", s.handleDeleteConfig)

	// WireGuard
	s.mux.HandleFunc("POST /api/wg/keygen", s.handleWGKeygen)
	s.mux.HandleFunc("GET /api/wg/config", s.handleWGConfig)
	s.mux.HandleFunc("GET /api/wg/qr", s.handleWGQR)

	// 临时凭证（访客接入）
	s.mux.HandleFunc("GET /api/credentials", s.handleListCredentials)
	s.mux.HandleFunc("POST /api/credentials", s.handleGenerateCredential)
	s.mux.HandleFunc("DELETE /api/credentials/{id}", s.handleRevokeCredential)

	// 日志
	s.mux.HandleFunc("GET /api/logs", s.handleListLogs)
	s.mux.HandleFunc("GET /api/logs/{file}", s.handleReadLog)

	// 前端静态资源（GET / 会兜底未匹配的 GET 路径，未知 /api/* 由 apiErrorWriter 转成 JSON 404）
	s.mux.HandleFunc("GET /", s.handleStatic)
}

// ServeHTTP 处理前缀剥离、统一网关鉴权、panic 兜底，再交给路由。
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	defer func() {
		if rec := recover(); rec != nil {
			log.Printf("[api] panic: %v", rec)
			writeError(w, http.StatusInternalServerError, "internal", "服务内部错误")
		}
	}()

	// 1. 统一网关前缀处理：请求可能带前缀（网关原样转发）也可能已被剥离。
	prefix := strings.TrimRight(s.cfg.GatewayPrefix, "/")
	if prefix != "" {
		if r.URL.Path == prefix {
			// 无尾斜杠的入口跳转到带斜杠，保证前端相对路径解析正确。
			target := prefix + "/"
			if r.URL.RawQuery != "" {
				target += "?" + r.URL.RawQuery
			}
			http.Redirect(w, r, target, http.StatusPermanentRedirect)
			return
		}
		if strings.HasPrefix(r.URL.Path, prefix+"/") {
			clone := r.Clone(r.Context())
			clone.URL.Path = strings.TrimPrefix(r.URL.Path, prefix)
			r = clone
		}
	}

	// 2. 统一网关鉴权（仅 /api/*，健康检查除外）。
	if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/health" {
		if !s.authorize(w, r) {
			return
		}
	}

	// 未匹配的 /api/*（404/405）由包装器转成统一 JSON 错误，不暴露默认文本页。
	rw := &apiErrorWriter{ResponseWriter: w, isAPI: strings.HasPrefix(r.URL.Path, "/api/")}
	s.mux.ServeHTTP(rw, r)
}

// apiErrorWriter 拦截 /api/* 路径上 ServeMux 产生的 404/405 默认文本响应，
// 统一改写成 {"error":{"code","message"}} JSON（其余响应原样透传）。
type apiErrorWriter struct {
	http.ResponseWriter
	isAPI     bool
	wroteHead bool
	swallow   bool
}

func (w *apiErrorWriter) WriteHeader(status int) {
	if w.wroteHead {
		return
	}
	w.wroteHead = true
	// 仅拦截 ServeMux 默认的文本 404/405；应用自己写出的 JSON 404/405 原样透传。
	ct := w.Header().Get("Content-Type")
	if w.isAPI && (status == http.StatusNotFound || status == http.StatusMethodNotAllowed) && !strings.HasPrefix(ct, "application/json") {
		w.swallow = true
		code, msg := "not_found", "接口不存在"
		if status == http.StatusMethodNotAllowed {
			code, msg = "method_not_allowed", "请求方法不支持"
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.ResponseWriter.WriteHeader(status)
		_ = json.NewEncoder(w.ResponseWriter).Encode(errorBody{Error: errorDetail{Code: code, Message: msg}})
		return
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *apiErrorWriter) Write(p []byte) (int, error) {
	if w.swallow {
		return len(p), nil
	}
	if !w.wroteHead {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

// authorize 校验飞牛统一网关注入的身份头与跨站防护。
func (s *Server) authorize(w http.ResponseWriter, r *http.Request) bool {
	if s.cfg.DevMode {
		return true
	}
	writeMethod := r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions
	// 浏览器跨站标记（同源 fetch 不会带 cross-site）。
	if writeMethod && strings.EqualFold(strings.TrimSpace(r.Header.Get("Sec-Fetch-Site")), "cross-site") {
		writeError(w, http.StatusForbidden, "forbidden", "跨站请求被拒绝")
		return false
	}
	if strings.TrimSpace(r.Header.Get("X-Trim-Userid")) == "" {
		writeError(w, http.StatusUnauthorized, "unauthorized", "请从飞牛桌面的应用入口打开")
		return false
	}
	if writeMethod && !strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Trim-Isadmin")), "true") {
		writeError(w, http.StatusForbidden, "forbidden", "需要管理员权限")
		return false
	}
	return true
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"appName":       s.cfg.AppName,
		"version":       s.cfg.Version,
		"coreVersion":   s.currentCoreVersion(),
		"hostname":      s.cfg.Hostname,
		"gatewayPrefix": s.cfg.GatewayPrefix,
		"os":            runtime.GOOS,
		"arch":          runtime.GOARCH,
		"dataDir":       s.cfg.DataDir,
		"canSelfUpdate": strconv.FormatBool(selfUpdateSupported()),
		"canUpdateCore": strconv.FormatBool(s.coreUpdateSupported()),
	})
}

// 静态资源白名单（前端只有这几个文件，避免目录穿越与多余暴露）。
var staticFiles = map[string]string{
	"index.html":     "text/html; charset=utf-8",
	"core.js":        "text/javascript; charset=utf-8",
	"config.js":      "text/javascript; charset=utf-8",
	"wg.js":          "text/javascript; charset=utf-8",
	"credentials.js": "text/javascript; charset=utf-8",
	"logs.js":        "text/javascript; charset=utf-8",
	"about.js":       "text/javascript; charset=utf-8",
	"app.js":         "text/javascript; charset=utf-8",
	"style.css":      "text/css; charset=utf-8",
	"favicon.svg":    "image/svg+xml",
}

func (s *Server) handleStatic(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		writeError(w, http.StatusMethodNotAllowed, "method_not_allowed", "仅支持 GET")
		return
	}
	name := "index.html"
	if r.URL.Path != "/" {
		name = strings.TrimPrefix(r.URL.Path, "/")
	}
	// 清理路径并只接受单层白名单文件名，拒绝任何目录或穿越。
	name = path.Clean(name)
	if _, ok := staticFiles[name]; !ok || strings.Contains(name, "/") || name == ".." {
		http.NotFound(w, r)
		return
	}
	data, err := fs.ReadFile(s.cfg.WebFS, name)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", staticFiles[name])
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method == http.MethodHead {
		w.WriteHeader(http.StatusOK)
		return
	}
	_, _ = w.Write(data)
}

// writeJSON 输出 JSON 响应。
func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if payload == nil {
		return
	}
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("[api] encode response failed: %v", err)
	}
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// writeError 输出统一的错误 JSON。
func writeError(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, errorBody{Error: errorDetail{Code: code, Message: message}})
}

// decodeJSON 读取并解析请求体 JSON（限制大小）；解析失败写出 400 并返回 false。
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "请求内容过大")
			return false
		}
		if errors.Is(err, io.EOF) {
			writeError(w, http.StatusBadRequest, "invalid_body", "请求内容为空")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid_body", "请求 JSON 格式不正确")
		return false
	}
	return true
}

// nowUnix 便于测试替换的时间戳（当前直接取系统时间）。
func nowUnix() int64 { return time.Now().Unix() }
