package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

const (
	// defaultGitHubBase 默认 GitHub 网页地址；国内网络可通过环境变量 TIERDESK_GITHUB_BASE 指向镜像。
	defaultGitHubBase = "https://github.com"
	// updateCacheTTL 单个目标更新检测结果的缓存时间，避免频繁请求 GitHub。
	updateCacheTTL = 10 * time.Minute
	// updateRequestTimeout 单次请求 GitHub 的超时时间。
	updateRequestTimeout = 6 * time.Second
)

// updateStatus 是单个目标的版本检查结果。
type updateStatus struct {
	Current   string `json:"current"`
	Latest    string `json:"latest"`
	HasUpdate bool   `json:"hasUpdate"`
	URL       string `json:"url,omitempty"`
	Error     string `json:"error,omitempty"`
}

// updatesResponse 是 /api/updates 的返回结构：应用本身与 EasyTier 内核。
type updatesResponse struct {
	App  updateStatus `json:"app"`
	Core updateStatus `json:"core"`
}

// releaseInfo 是最新版本查询结果。
type releaseInfo struct {
	TagName string
	HTMLURL string
}

// cachedUpdate 是单个目标的检测结果缓存（应用与内核各自独立）。
type cachedUpdate struct {
	status updateStatus
	at     time.Time
}

// githubBase 返回 GitHub 网页地址，支持通过 TIERDESK_GITHUB_BASE 覆盖（如镜像或测试）。
func githubBase() string {
	if v := strings.TrimSpace(os.Getenv("TIERDESK_GITHUB_BASE")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return defaultGitHubBase
}

// tagFromReleaseLocation 从重定向地址中提取 tag（形如 .../releases/tag/v0.2.5）。
func tagFromReleaseLocation(loc string) string {
	if i := strings.Index(loc, "/releases/tag/"); i >= 0 {
		tag := loc[i+len("/releases/tag/"):]
		if j := strings.IndexAny(tag, "?#"); j >= 0 {
			tag = tag[:j]
		}
		return strings.TrimSpace(strings.TrimSuffix(tag, "/"))
	}
	return ""
}

// newUpdateClient 创建更新检测用的 HTTP 客户端：禁止自动跟随重定向，以便从 302 Location 读取最新 tag。
func newUpdateClient() *http.Client {
	return &http.Client{
		Timeout: updateRequestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// fetchLatestRelease 查询指定仓库的最新正式版版本号。
// 使用 GitHub 的 /releases/latest 重定向获取 tag（无需 API Token，也不受 GitHub API 匿名限流影响）。
func fetchLatestRelease(ctx context.Context, client *http.Client, repo string) (releaseInfo, error) {
	base := githubBase()
	url := base + "/" + repo + "/releases/latest"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return releaseInfo{}, err
	}
	req.Header.Set("User-Agent", "TierDesk")
	resp, err := client.Do(req)
	if err != nil {
		return releaseInfo{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	// client 禁止自动跟随重定向，302 的 Location 即最新版本页面地址。
	if resp.StatusCode >= 300 && resp.StatusCode < 400 {
		loc := resp.Header.Get("Location")
		tag := tagFromReleaseLocation(loc)
		if tag == "" {
			return releaseInfo{}, fmt.Errorf("无法解析版本信息")
		}
		if strings.HasPrefix(loc, "/") {
			loc = base + loc
		}
		return releaseInfo{TagName: tag, HTMLURL: loc}, nil
	}
	if resp.StatusCode == http.StatusOK {
		// 某些镜像会直接返回页面或跟随重定向到版本页，尝试从最终地址解析。
		if tag := tagFromReleaseLocation(resp.Request.URL.String()); tag != "" {
			return releaseInfo{TagName: tag, HTMLURL: resp.Request.URL.String()}, nil
		}
		return releaseInfo{}, fmt.Errorf("无法解析版本信息")
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusTooManyRequests {
		return releaseInfo{}, fmt.Errorf("请求过于频繁（HTTP %d）", resp.StatusCode)
	}
	return releaseInfo{}, fmt.Errorf("HTTP %d", resp.StatusCode)
}

// parseVersionParts 提取版本号前 3 段数字（忽略前缀 v/V 与 - + 之后的预发布/构建后缀）。
func parseVersionParts(v string) [3]int {
	v = strings.TrimSpace(v)
	v = strings.TrimPrefix(v, "v")
	v = strings.TrimPrefix(v, "V")
	if i := strings.IndexAny(v, "-+ "); i >= 0 {
		v = v[:i]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < len(parts) && i < 3; i++ {
		n, err := strconv.Atoi(parts[i])
		if err != nil {
			break
		}
		out[i] = n
	}
	return out
}

// compareVersions 比较两个版本号：a 比 b 新返回 1，相同返回 0，更旧返回 -1。
func compareVersions(a, b string) int {
	pa, pb := parseVersionParts(a), parseVersionParts(b)
	for i := 0; i < 3; i++ {
		if pa[i] < pb[i] {
			return -1
		}
		if pa[i] > pb[i] {
			return 1
		}
	}
	return 0
}

// friendlyUpdateError 把网络/HTTP 错误转成用户可读的中文提示。
func friendlyUpdateError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	switch {
	case strings.Contains(msg, "频繁") || strings.Contains(msg, "HTTP 403") || strings.Contains(msg, "HTTP 429"):
		return "更新服务请求过于频繁，请稍后重试"
	case strings.Contains(msg, "HTTP 404"):
		return "未找到版本发布信息"
	case strings.Contains(msg, "deadline exceeded") || strings.Contains(msg, "timeout"):
		return "连接更新服务器超时，请检查网络后重试"
	default:
		return "无法连接更新服务器，请检查网络后重试"
	}
}

// updateRepo 返回目标对应的 GitHub 仓库。
func updateRepo(kind string) string {
	if kind == "core" {
		return "EasyTier/EasyTier"
	}
	return "cliii-one/TierDesk"
}

// checkUpdate 检测单个目标（app 或 core）的最新版本，带各自独立的缓存。
// force 为 true 时忽略缓存重新请求。
func (s *Server) checkUpdate(ctx context.Context, kind, current string, force bool) updateStatus {
	s.updateMu.Lock()
	cached := s.updateAppCache
	if kind == "core" {
		cached = s.updateCoreCache
	}
	if !force && !cached.at.IsZero() && time.Since(cached.at) < updateCacheTTL {
		st := cached.status
		s.updateMu.Unlock()
		return st
	}
	s.updateMu.Unlock()

	st := updateStatus{Current: current}
	info, err := fetchLatestRelease(ctx, newUpdateClient(), updateRepo(kind))
	if err != nil {
		st.Error = friendlyUpdateError(err)
	} else {
		st.Latest = strings.TrimPrefix(strings.TrimSpace(info.TagName), "v")
		st.HasUpdate = compareVersions(info.TagName, current) > 0
		st.URL = info.HTMLURL
	}

	s.updateMu.Lock()
	if kind == "core" {
		s.updateCoreCache = cachedUpdate{status: st, at: time.Now()}
	} else {
		s.updateAppCache = cachedUpdate{status: st, at: time.Now()}
	}
	s.updateMu.Unlock()
	return st
}

// handleUpdates 返回应用与 EasyTier 内核的最新版本检查结果。
// 支持 target=app|core 只检测单个目标（默认 all 检测两者）；force=1 忽略缓存强制刷新。
func (s *Server) handleUpdates(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	target := strings.ToLower(strings.TrimSpace(q.Get("target")))
	if target == "" {
		target = "all"
	}
	if target != "all" && target != "app" && target != "core" {
		writeError(w, http.StatusBadRequest, "invalid_target", "target 参数只能是 app 或 core")
		return
	}
	force := q.Get("force") == "1"

	resp := updatesResponse{
		App:  updateStatus{Current: s.cfg.Version},
		Core: updateStatus{Current: s.cfg.CoreVersion},
	}
	if target == "all" || target == "app" {
		resp.App = s.checkUpdate(r.Context(), "app", s.cfg.Version, force)
	}
	if target == "all" || target == "core" {
		resp.Core = s.checkUpdate(r.Context(), "core", s.cfg.CoreVersion, force)
	}
	writeJSON(w, http.StatusOK, resp)
}
