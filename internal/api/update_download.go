package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	// updateConnectTimeout 建立更新服务器连接的超时时间。
	updateConnectTimeout = 15 * time.Second
	// updateTLSHandshakeTimeout TLS 握手超时时间。
	updateTLSHandshakeTimeout = 15 * time.Second
	// updateResponseHeaderTimeout 等待响应头的超时时间。
	updateResponseHeaderTimeout = 25 * time.Second
	// updateDownloadAttemptsPerURL 单个下载地址的尝试次数（中途断开可断点续传）。
	updateDownloadAttemptsPerURL = 2
)

// 下载重试与看门狗超时；测试可调小以缩短用例耗时。
var (
	// updateRetryDelay 同一地址重试间隔。
	updateRetryDelay = 1200 * time.Millisecond
	// updateIdleTimeout 下载过程中连续多久没有收到数据就中断本次尝试（触发重试/换线路）。
	updateIdleTimeout = 45 * time.Second
)

// updateMirrorPrefixes 是直连 GitHub 下载失败后的备用镜像前缀（格式：镜像地址 + 原始 GitHub 地址）。
// 文件下载完成后仍会用发布方提供的 SHA-256 校验，镜像无法伪造安装包；
// 可通过环境变量 TIERDESK_GITHUB_MIRROR 指定自定义镜像（优先于内置列表尝试）。
var updateMirrorPrefixes = []string{
	"https://gh-proxy.com/",
	"https://ghproxy.net/",
	"https://ghproxy.vip/",
}

// downloadFatalError 表示不应换线路重试的错误（校验失败、写盘失败等）。
type downloadFatalError struct{ err error }

func (e *downloadFatalError) Error() string { return e.err.Error() }

// newUpdateTransport 创建更新请求使用的 HTTP 传输层：
// 支持环境变量代理与 Windows 系统代理，并设置连接、TLS 握手与响应头超时。
func newUpdateTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = updateProxyFunc()
	t.DialContext = (&net.Dialer{Timeout: updateConnectTimeout, KeepAlive: 30 * time.Second}).DialContext
	t.TLSHandshakeTimeout = updateTLSHandshakeTimeout
	t.ResponseHeaderTimeout = updateResponseHeaderTimeout
	t.IdleConnTimeout = 90 * time.Second
	return t
}

// newUpdateHTTPClient 创建带统一传输层的 HTTP 客户端；noRedirect 为 true 时不跟随重定向。
func newUpdateHTTPClient(timeout time.Duration, noRedirect bool) *http.Client {
	client := &http.Client{Transport: newUpdateTransport(), Timeout: timeout}
	if noRedirect {
		client.CheckRedirect = func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		}
	}
	return client
}

// isGitHubReleaseURL 判断是否为 GitHub Release 附件地址（可用镜像前缀重新拼接）。
func isGitHubReleaseURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Host, "github.com") && strings.Contains(u.Path, "/releases/download/")
}

// githubMirrorPrefix 返回环境变量指定的自定义下载镜像前缀（如 https://ghproxy.vip/）。
func githubMirrorPrefix() string {
	v := strings.TrimSpace(os.Getenv("TIERDESK_GITHUB_MIRROR"))
	if v == "" {
		return ""
	}
	if !strings.HasSuffix(v, "/") {
		v += "/"
	}
	return v
}

// updateDownloadCandidates 返回安装包的下载地址列表：
// 直连 GitHub 优先；若配置了自定义镜像则先试自定义镜像；失败后再依次尝试内置镜像。
func updateDownloadCandidates(asset updateAsset) []string {
	var out []string
	seen := map[string]bool{}
	add := func(u string) {
		if u == "" || seen[u] {
			return
		}
		seen[u] = true
		out = append(out, u)
	}
	canonical := asset.URL
	if !isGitHubReleaseURL(canonical) {
		add(canonical)
		return out
	}
	custom := githubMirrorPrefix()
	if custom != "" {
		add(custom + canonical)
	}
	add(canonical)
	for _, prefix := range updateMirrorPrefixes {
		if prefix == "" {
			continue
		}
		if !strings.HasSuffix(prefix, "/") {
			prefix += "/"
		}
		if custom != "" && prefix == custom {
			continue
		}
		add(prefix + canonical)
	}
	return out
}

// friendlyDownloadError 把底层网络错误归类为用户可读的中文提示。
func friendlyDownloadError(err error) string {
	if err == nil {
		return "下载安装包失败，请检查网络或代理设置后重试"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "下载安装包超时，请检查网络或代理设置后重试"
	}
	msg := strings.ToLower(err.Error())
	switch {
	case strings.Contains(msg, "timeout") || strings.Contains(msg, "deadline exceeded"):
		return "下载安装包超时，请检查网络或代理设置后重试"
	case strings.Contains(msg, "no such host"):
		return "无法解析下载服务器域名，请检查网络或 DNS 设置后重试"
	case strings.Contains(msg, "x509") || strings.Contains(msg, "certificate") || strings.Contains(msg, "tls:"):
		return "下载安装包时安全连接失败，请检查系统时间、代理或证书设置后重试"
	case strings.Contains(msg, "connection reset") || strings.Contains(msg, "broken pipe") ||
		strings.Contains(msg, "eof") || strings.Contains(msg, "refused") ||
		strings.Contains(msg, "forcibly closed") || strings.Contains(msg, "connection aborted"):
		return "连接下载服务器失败（连接被重置或中断），请检查网络或代理设置后重试"
	default:
		return "下载安装包失败，请检查网络或代理设置后重试"
	}
}

// sha256File 计算文件的 SHA-256 摘要（小写十六进制）。
func sha256File(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// fileSize 返回文件大小；文件不存在时返回 0。
func fileSize(path string) int64 {
	st, err := os.Stat(path)
	if err != nil || st.IsDir() {
		return 0
	}
	return st.Size()
}

// downloadUpdateAsset 下载安装包并校验 SHA-256：
//   - 直连失败时按候选线路（自定义镜像 / 内置镜像）重试；
//   - 同一地址中途断开时通过 Range 断点续传；
//   - 先写入 .part 文件，校验通过后再重命名为正式文件，避免半成品被安装。
func (s *Server) downloadUpdateAsset(ctx context.Context, job *updateInstallJob, asset updateAsset, destPath string) error {
	partPath := destPath + ".part"
	candidates := updateDownloadCandidates(asset)
	var lastErr error
	var lastURL string

	for ci, candidate := range candidates {
		for attempt := 1; attempt <= updateDownloadAttemptsPerURL; attempt++ {
			if ctx.Err() != nil {
				return errors.New("下载安装包超时，请检查网络或代理设置后重试")
			}
			if ci > 0 || attempt > 1 {
				s.logUpdate("尝试下载线路（%d/%d，第 %d 次）：%s", ci+1, len(candidates), attempt, candidate)
			}
			err := s.downloadOnce(ctx, job, asset, candidate, partPath, destPath)
			if err == nil {
				return nil
			}
			var fatal *downloadFatalError
			if errors.As(err, &fatal) {
				_ = os.Remove(partPath)
				_ = os.Remove(destPath)
				s.logUpdate("下载校验失败：%v", fatal.err)
				return fatal.err
			}
			lastErr, lastURL = err, candidate
			if ctx.Err() != nil {
				_ = os.Remove(partPath)
				return errors.New("下载安装包超时，请检查网络或代理设置后重试")
			}
			s.logUpdate("下载失败（%s，第 %d 次）：%v", candidate, attempt, err)
			if attempt < updateDownloadAttemptsPerURL {
				select {
				case <-ctx.Done():
					_ = os.Remove(partPath)
					return errors.New("下载安装包超时，请检查网络或代理设置后重试")
				case <-time.After(updateRetryDelay):
				}
			}
		}
	}
	_ = os.Remove(partPath)
	_ = os.Remove(destPath)
	if lastURL != "" {
		s.logUpdate("安装包下载最终失败（最后地址 %s）：%v", lastURL, lastErr)
	}
	return errors.New(friendlyDownloadError(lastErr))
}

// downloadOnce 从单个地址下载一次（支持断点续传）并校验 SHA-256。
func (s *Server) downloadOnce(ctx context.Context, job *updateInstallJob, asset updateAsset, rawURL, partPath, destPath string) error {
	resume := fileSize(partPath)
	if asset.Size > 0 && resume > asset.Size {
		_ = os.Remove(partPath)
		resume = 0
	}
	expected := asset.Size
	isMirror := !strings.EqualFold(rawURL, asset.URL)

	// 每次尝试使用独立 context：连续 updateIdleTimeout 没收到数据就取消本次请求，
	// 避免连接假死时一直卡住（之后由外层重试或切换镜像线路）。
	attemptCtx, cancelAttempt := context.WithCancel(ctx)
	defer cancelAttempt()
	idleTimer := time.AfterFunc(updateIdleTimeout, cancelAttempt)
	defer idleTimer.Stop()

	req, err := http.NewRequestWithContext(attemptCtx, http.MethodGet, rawURL, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "TierDesk")
	if resume > 0 {
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-", resume))
	}
	client := newUpdateHTTPClient(updateDownloadTimeout, false)
	resp, err := client.Do(req)
	if err != nil {
		if attemptCtx.Err() != nil && ctx.Err() == nil {
			return errors.New("下载长时间无响应，已中断本次尝试")
		}
		return err
	}
	defer func() { _ = resp.Body.Close() }()

	// 处理响应状态与断点续传协商。
	switch resp.StatusCode {
	case http.StatusOK:
		// 服务端返回完整文件：从头下载。
		resume = 0
	case http.StatusPartialContent:
		if resume == 0 {
			// 未请求续传却返回 206，按完整文件处理。
		} else if cr := resp.Header.Get("Content-Range"); !strings.HasPrefix(cr, fmt.Sprintf("bytes %d-", resume)) {
			return fmt.Errorf("断点续传响应异常（%s）", cr)
		}
	case http.StatusRequestedRangeNotSatisfiable:
		_ = os.Remove(partPath)
		return errors.New("断点续传失效，将重新下载")
	default:
		return fmt.Errorf("下载安装包失败（HTTP %d）", resp.StatusCode)
	}
	total := expected
	if resp.ContentLength > 0 {
		if resp.StatusCode == http.StatusPartialContent {
			total = resume + resp.ContentLength
		} else {
			total = resp.ContentLength
		}
		if expected == 0 {
			expected = total
		}
	}
	job.update(func(x *updateInstallStatus) {
		x.Stage = installStageDownloading
		x.Total = total
		x.Message = "正在下载安装包…"
	})
	job.progress(resume, total)

	// 写入 .part 文件：续传时追加，完整下载时截断。
	flags := os.O_CREATE | os.O_WRONLY
	if resume > 0 {
		flags |= os.O_APPEND
	} else {
		flags |= os.O_TRUNC
	}
	f, err := os.OpenFile(partPath, flags, 0o600)
	if err != nil {
		return &downloadFatalError{err: errors.New("无法写入更新目录，请检查磁盘权限")}
	}
	buf := make([]byte, 64*1024)
	written := resume
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			idleTimer.Reset(updateIdleTimeout)
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return &downloadFatalError{err: errors.New("写入安装包失败，请检查磁盘空间")}
			}
			written += int64(n)
			job.progress(written, total)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			// 连续无数据被看门狗中断时给出明确提示，保留已下载内容供续传。
			if attemptCtx.Err() != nil && ctx.Err() == nil {
				return errors.New("下载长时间无响应，已中断本次尝试")
			}
			return readErr // 保留已下载内容，下一次尝试可断点续传
		}
	}
	if err := f.Close(); err != nil {
		return &downloadFatalError{err: errors.New("保存安装包失败，请检查磁盘空间")}
	}
	if expected > 0 && written < expected {
		return fmt.Errorf("下载不完整（%d/%d 字节）", written, expected)
	}
	if expected > 0 && written > expected {
		_ = os.Remove(partPath)
		return fmt.Errorf("下载内容超出预期大小（%d/%d 字节）", written, expected)
	}

	// 校验阶段：对比下载内容的 SHA-256 与发布方摘要。
	job.update(func(x *updateInstallStatus) {
		x.Stage = installStageVerifying
		x.Percent = 100
		x.Downloaded = written
		x.Total = written
		x.Message = "正在校验安装包完整性…"
	})
	if asset.Digest == "" {
		return &downloadFatalError{err: errors.New("未找到安装包校验信息，无法安全更新")}
	}
	got, err := sha256File(partPath)
	if err != nil {
		return &downloadFatalError{err: errors.New("读取安装包失败，请检查磁盘权限")}
	}
	if !strings.EqualFold(got, asset.Digest) {
		_ = os.Remove(partPath)
		if isMirror {
			return errors.New("镜像提供的安装包校验失败，将尝试其他下载线路")
		}
		s.logUpdate("SHA-256 不匹配：期望 %s，实际 %s", asset.Digest, got)
		return &downloadFatalError{err: errors.New("安装包校验失败（SHA-256 不匹配），已取消更新")}
	}
	if err := os.Rename(partPath, destPath); err != nil {
		return &downloadFatalError{err: errors.New("保存安装包失败，请检查磁盘权限")}
	}
	return nil
}
