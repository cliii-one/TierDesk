package api

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// defaultGitHubBase 默认 GitHub 网页地址；国内网络可通过环境变量 TIERDESK_GITHUB_BASE 指向镜像。
	defaultGitHubBase = "https://github.com"
	// updateCacheTTL 更新检测结果缓存时间，避免频繁请求 GitHub。
	updateCacheTTL = 10 * time.Minute
	// updateRequestTimeout 单次请求 GitHub 的超时时间。
	updateRequestTimeout = 6 * time.Second
)

// updateStatus 是单个产品的版本检查结果。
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

// fetchUpdates 并发查询 TierDesk 与 EasyTier 的最新版本并比较。
func fetchUpdates(ctx context.Context, appVersion, coreVersion string) updatesResponse {
	// 禁止自动跟随重定向：需要从 302 Location 中读取最新版本 tag。
	client := &http.Client{
		Timeout: updateRequestTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	var (
		wg                sync.WaitGroup
		appInfo, coreInfo releaseInfo
		appErr, coreErr   error
	)
	wg.Add(2)
	go func() {
		defer wg.Done()
		appInfo, appErr = fetchLatestRelease(ctx, client, "cliii-one/TierDesk")
	}()
	go func() {
		defer wg.Done()
		coreInfo, coreErr = fetchLatestRelease(ctx, client, "EasyTier/EasyTier")
	}()
	wg.Wait()

	out := updatesResponse{
		App:  updateStatus{Current: appVersion},
		Core: updateStatus{Current: coreVersion},
	}
	if appErr != nil {
		out.App.Error = friendlyUpdateError(appErr)
	} else {
		out.App.Latest = strings.TrimPrefix(strings.TrimSpace(appInfo.TagName), "v")
		out.App.HasUpdate = compareVersions(appInfo.TagName, appVersion) > 0
		out.App.URL = appInfo.HTMLURL
	}
	if coreErr != nil {
		out.Core.Error = friendlyUpdateError(coreErr)
	} else {
		out.Core.Latest = strings.TrimPrefix(strings.TrimSpace(coreInfo.TagName), "v")
		out.Core.HasUpdate = compareVersions(coreInfo.TagName, coreVersion) > 0
		out.Core.URL = coreInfo.HTMLURL
	}
	return out
}

// handleUpdates 返回应用与 EasyTier 内核的最新版本检查结果。
// 默认使用 10 分钟缓存；带 ?force=1 时忽略缓存重新检测（页面手动点击“检测更新”）。
func (s *Server) handleUpdates(w http.ResponseWriter, r *http.Request) {
	force := r.URL.Query().Get("force") == "1"
	s.updateMu.Lock()
	if !force && !s.updateCacheAt.IsZero() && time.Since(s.updateCacheAt) < updateCacheTTL {
		cached := s.updateCache
		s.updateMu.Unlock()
		writeJSON(w, http.StatusOK, cached)
		return
	}
	s.updateMu.Unlock()

	resp := fetchUpdates(r.Context(), s.cfg.Version, s.cfg.CoreVersion)
	s.updateMu.Lock()
	s.updateCache = resp
	s.updateCacheAt = time.Now()
	s.updateMu.Unlock()
	writeJSON(w, http.StatusOK, resp)
}
