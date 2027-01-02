package api

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	// 应用内更新的阶段标识，前端据此展示下载、校验、安装进度。
	installStageIdle        = "idle"
	installStageChecking    = "checking"
	installStageDownloading = "downloading"
	installStageVerifying   = "verifying"
	installStageInstalling  = "installing"
	installStageDone        = "done"
	installStageFailed      = "failed"

	// updateDownloadTimeout 单个安装包下载与校验的总超时时间。
	updateDownloadTimeout = 20 * time.Minute
	// updateMetaTimeout 查询 Release 附件信息（GitHub API / SHA256SUMS.txt）的超时时间。
	updateMetaTimeout = 8 * time.Second
	// updateProgressInterval 进度写回的最小间隔，避免频繁加锁与前端刷新。
	updateProgressInterval = 250 * time.Millisecond
	// maxReleaseMetaBytes 限制 Release 元数据与校验文件读取大小。
	maxReleaseMetaBytes = 2 << 20
)

// updateAsset 是当前平台对应的安装包信息：地址与 SHA-256 摘要来自发布方。
type updateAsset struct {
	Name   string
	URL    string
	Digest string // 小写 SHA-256 十六进制摘要
	Size   int64
}

// updateInstallStatus 是应用内更新任务的对外状态。
type updateInstallStatus struct {
	Stage          string `json:"stage"`
	TargetVersion  string `json:"targetVersion,omitempty"`
	CurrentVersion string `json:"currentVersion,omitempty"`
	Asset          string `json:"asset,omitempty"`
	Downloaded     int64  `json:"downloaded"`
	Total          int64  `json:"total"`
	Percent        int    `json:"percent"`
	Message        string `json:"message,omitempty"`
	Error          string `json:"error,omitempty"`
}

// updateInstallJob 保存一次更新任务的状态；用互斥锁保护，供后台任务与轮询接口共享。
type updateInstallJob struct {
	mu           sync.Mutex
	st           updateInstallStatus
	lastProgress time.Time
}

func (j *updateInstallJob) snapshot() updateInstallStatus {
	j.mu.Lock()
	defer j.mu.Unlock()
	return j.st
}

func (j *updateInstallJob) update(fn func(*updateInstallStatus)) {
	j.mu.Lock()
	defer j.mu.Unlock()
	fn(&j.st)
}

// fail 把任务标记为失败，并清空阶段提示。
func (j *updateInstallJob) fail(msg string) {
	j.update(func(st *updateInstallStatus) {
		st.Stage = installStageFailed
		st.Message = ""
		st.Error = msg
	})
}

// active 表示任务仍在进行中（检测、下载、校验或安装）。
func (j *updateInstallJob) active() bool {
	switch j.snapshot().Stage {
	case installStageChecking, installStageDownloading, installStageVerifying, installStageInstalling:
		return true
	}
	return false
}

// progress 更新下载进度；按时间节流，避免每个数据块都加锁。
func (j *updateInstallJob) progress(downloaded, total int64) {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := time.Now()
	if now.Sub(j.lastProgress) < updateProgressInterval {
		return
	}
	j.lastProgress = now
	j.st.Downloaded = downloaded
	if total > 0 {
		j.st.Total = total
		pct := int(downloaded * 100 / total)
		if pct > 99 && downloaded < total {
			pct = 99
		}
		j.st.Percent = pct
	}
}

// platformInstallResult 是平台安装流程落盘的结果（升级脚本在管理器重启前后都可读取）。
type platformInstallResult struct {
	Done    bool   // 结果文件是否已生成（false 表示仍在安装）
	OK      bool   // 是否安装成功
	Version string // 目标版本
	Detail  string // 成功提示或失败原因
}

// clearInstallResult 清理上次安装留下的结果文件。
func (s *Server) clearInstallResult() {
	dir := s.updateWorkDir()
	for _, name := range []string{"install.result", "install.target", "install.error"} {
		_ = os.Remove(filepath.Join(dir, name))
	}
}

// readPlatformInstallResult 读取安装结果文件：
//   - install.result：0 成功 / 1 失败；
//   - install.target：目标版本号；
//   - install.error：失败原因（可选，取不到时回退到安装日志尾部）。
func readPlatformInstallResult(workDir string) platformInstallResult {
	raw, err := os.ReadFile(filepath.Join(workDir, "install.result"))
	if err != nil {
		return platformInstallResult{}
	}
	code := strings.TrimSpace(string(raw))
	if code != "0" && code != "1" {
		return platformInstallResult{}
	}
	res := platformInstallResult{Done: true, OK: code == "0"}
	if b, err := os.ReadFile(filepath.Join(workDir, "install.target")); err == nil {
		res.Version = strings.TrimSpace(string(b))
	}
	if res.OK {
		res.Detail = "升级完成，正在重启服务…"
		return res
	}
	if b, err := os.ReadFile(filepath.Join(workDir, "install.error")); err == nil {
		res.Detail = terseMessage(string(b))
	}
	if res.Detail == "" {
		if b, err := os.ReadFile(filepath.Join(workDir, "install.log")); err == nil {
			res.Detail = terseMessage(string(b))
		}
	}
	if res.Detail == "" {
		res.Detail = "安装失败，请前往下载页面手动安装新版本"
	}
	return res
}

// terseMessage 压缩日志为单行短消息（最多 240 个字符，保留末尾关键信息）。
func terseMessage(raw string) string {
	fields := strings.Fields(strings.ReplaceAll(raw, "\r", "\n"))
	if len(fields) == 0 {
		return ""
	}
	msg := strings.Join(fields, " ")
	const maxLen = 240
	if len(msg) > maxLen {
		msg = "…" + msg[len(msg)-maxLen:]
	}
	return msg
}

// installResultStatus 把落盘结果转换为接口状态，供重启后的新管理器实例返回给前端。
func installResultStatus(res platformInstallResult, currentVersion string) updateInstallStatus {
	st := updateInstallStatus{
		CurrentVersion: currentVersion,
		TargetVersion:  res.Version,
		Percent:        100,
	}
	if res.OK {
		st.Stage = installStageDone
		st.Message = res.Detail
	} else {
		st.Stage = installStageFailed
		st.Error = res.Detail
	}
	return st
}

// githubAPIBase 返回 GitHub API 地址，支持通过 TIERDESK_GITHUB_API_BASE 覆盖（如镜像或测试）。
func githubAPIBase() string {
	if v := strings.TrimSpace(os.Getenv("TIERDESK_GITHUB_API_BASE")); v != "" {
		return strings.TrimRight(v, "/")
	}
	return "https://api.github.com"
}

// updateAssetName 根据当前运行平台与架构，推导 Release 中对应的安装包文件名。
func updateAssetName(version string) string {
	version = strings.TrimPrefix(strings.TrimSpace(version), "v")
	if version == "" {
		return ""
	}
	switch runtime.GOOS {
	case "windows":
		if runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64" {
			return ""
		}
		return fmt.Sprintf("tierdesk_%s_windows_%s_setup.exe", version, runtime.GOARCH)
	case "linux":
		arch := ""
		switch runtime.GOARCH {
		case "arm64":
			arch = "arm"
		case "amd64":
			arch = "x86"
		}
		if arch == "" {
			return ""
		}
		return fmt.Sprintf("tierdesk_%s_%s.fpk", version, arch)
	}
	return ""
}

// releaseDownloadURL 拼出 Release 附件的直接下载地址。
func releaseDownloadURL(version, assetName string) string {
	return fmt.Sprintf("%s/%s/releases/download/v%s/%s",
		githubBase(), updateRepo("app"), url.PathEscape(strings.TrimPrefix(version, "v")), url.PathEscape(assetName))
}

// fetchAssetFromAPI 通过 GitHub Release API 获取附件地址、大小与 SHA-256 摘要。
func fetchAssetFromAPI(ctx context.Context, version, assetName string) (updateAsset, error) {
	endpoint := fmt.Sprintf("%s/repos/%s/releases/tags/%s", githubAPIBase(), updateRepo("app"), url.PathEscape("v"+version))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return updateAsset{}, err
	}
	req.Header.Set("User-Agent", "TierDesk")
	req.Header.Set("Accept", "application/vnd.github+json")
	client := &http.Client{Timeout: updateMetaTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return updateAsset{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return updateAsset{}, fmt.Errorf("GitHub API HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseMetaBytes))
	if err != nil {
		return updateAsset{}, err
	}
	var release struct {
		Assets []struct {
			Name               string `json:"name"`
			Size               int64  `json:"size"`
			Digest             string `json:"digest"`
			BrowserDownloadURL string `json:"browser_download_url"`
		} `json:"assets"`
	}
	if err := json.Unmarshal(body, &release); err != nil {
		return updateAsset{}, err
	}
	for _, a := range release.Assets {
		if a.Name != assetName {
			continue
		}
		digest := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(a.Digest)), "sha256:")
		return updateAsset{Name: a.Name, URL: a.BrowserDownloadURL, Digest: digest, Size: a.Size}, nil
	}
	return updateAsset{}, fmt.Errorf("Release 中未找到附件 %s", assetName)
}

// fetchChecksumDigest 读取 Release 附件 SHA256SUMS.txt 中指定文件的 SHA-256。
// GitHub API 匿名限流或使用镜像时，可通过该文件获取校验值。
func fetchChecksumDigest(ctx context.Context, version, assetName string) (string, error) {
	checksumURL := fmt.Sprintf("%s/%s/releases/download/v%s/SHA256SUMS.txt",
		githubBase(), updateRepo("app"), url.PathEscape(version))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, checksumURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "TierDesk")
	client := &http.Client{Timeout: updateMetaTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("校验文件 HTTP %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxReleaseMetaBytes))
	if err != nil {
		return "", err
	}
	return parseChecksum(body, assetName)
}

// parseChecksum 从 sha256sum 格式文本中查找指定文件名的摘要。
func parseChecksum(data []byte, assetName string) (string, error) {
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 2 {
			continue
		}
		name := strings.TrimPrefix(fields[len(fields)-1], "*")
		if name != assetName {
			continue
		}
		sum := strings.ToLower(fields[0])
		if len(sum) == sha256.Size*2 && isHexString(sum) {
			return sum, nil
		}
	}
	return "", fmt.Errorf("校验文件中未找到 %s", assetName)
}

// isHexString 判断字符串是否只包含小写十六进制字符。
func isHexString(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f')) {
			return false
		}
	}
	return true
}

// resolveUpdateAsset 解析指定版本、指定附件的下载地址与校验摘要：
// 优先使用 GitHub Release API（带 digest），失败时回退到 Release 中的 SHA256SUMS.txt。
func resolveUpdateAsset(ctx context.Context, version, assetName string) (updateAsset, error) {
	asset, apiErr := fetchAssetFromAPI(ctx, version, assetName)
	if apiErr == nil && asset.URL != "" {
		if asset.Digest == "" {
			if sum, err := fetchChecksumDigest(ctx, version, assetName); err == nil {
				asset.Digest = sum
			}
		}
		if asset.Digest == "" {
			return updateAsset{}, errors.New("未找到安装包校验信息，无法安全更新")
		}
		return asset, nil
	}
	sum, err := fetchChecksumDigest(ctx, version, assetName)
	if err != nil {
		if apiErr != nil {
			return updateAsset{}, fmt.Errorf("%v；%v", apiErr, err)
		}
		return updateAsset{}, err
	}
	return updateAsset{Name: assetName, URL: releaseDownloadURL(version, assetName), Digest: sum}, nil
}

// updateWorkDir 返回更新临时文件目录（数据目录下的 updates/）。
func (s *Server) updateWorkDir() string {
	if dir := strings.TrimSpace(s.cfg.DataDir); dir != "" {
		return filepath.Join(dir, "updates")
	}
	return filepath.Join(os.TempDir(), "tierdesk-updates")
}

// logUpdate 把更新过程写入 updates/update.log，便于排查下载与安装问题。
func (s *Server) logUpdate(format string, args ...any) {
	dir := s.updateWorkDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return
	}
	f, err := os.OpenFile(filepath.Join(dir, "update.log"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	_, _ = fmt.Fprintf(f, "%s %s\n", time.Now().Format("2006-01-02 15:04:05"), fmt.Sprintf(format, args...))
}

// cleanupOldUpdateFiles 清理上次更新遗留的安装包与临时文件（保留本次要下载的文件与日志）。
func cleanupOldUpdateFiles(workDir, keep string) {
	entries, err := os.ReadDir(workDir)
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if name == keep || name == "update.log" || name == "install.log" || name == "install.result" {
			continue
		}
		if strings.HasPrefix(name, "tierdesk_") {
			_ = os.Remove(filepath.Join(workDir, name))
		}
	}
}

// handleUpdateInstall 启动应用内更新任务：返回 202 与初始状态，由前端轮询进度。
func (s *Server) handleUpdateInstall(w http.ResponseWriter, r *http.Request) {
	if !selfUpdateSupported() {
		writeError(w, http.StatusBadRequest, "update_unsupported", "当前环境不支持应用内更新，请前往 Releases 手动下载安装包")
		return
	}
	s.installMu.Lock()
	if s.installJob != nil && s.installJob.active() {
		// 已有更新任务在进行：直接返回当前进度，前端可继续轮询，不会重复下载。
		st := s.installJob.snapshot()
		s.installMu.Unlock()
		writeJSON(w, http.StatusAccepted, st)
		return
	}
	job := &updateInstallJob{st: updateInstallStatus{
		Stage:          installStageChecking,
		CurrentVersion: s.cfg.Version,
		Message:        "正在获取最新版本…",
	}}
	s.installJob = job
	s.clearInstallResult()
	s.installMu.Unlock()

	go s.runUpdateInstall(job)
	writeJSON(w, http.StatusAccepted, job.snapshot())
}

// handleUpdateInstallStatus 返回当前更新任务状态；安装阶段同时读取平台安装结果。
func (s *Server) handleUpdateInstallStatus(w http.ResponseWriter, r *http.Request) {
	s.installMu.Lock()
	job := s.installJob
	s.installMu.Unlock()
	if job == nil {
		// 安装流程会停止并启动管理器：新实例没有内存任务，读取落盘结果返回给前端。
		res := readPlatformInstallResult(s.updateWorkDir())
		if res.Done {
			writeJSON(w, http.StatusOK, installResultStatus(res, s.cfg.Version))
			return
		}
		writeJSON(w, http.StatusOK, updateInstallStatus{Stage: installStageIdle, CurrentVersion: s.cfg.Version})
		return
	}
	st := job.snapshot()
	if st.Stage == installStageInstalling {
		if res := readPlatformInstallResult(s.updateWorkDir()); res.Done {
			if res.OK {
				job.update(func(x *updateInstallStatus) {
					x.Stage = installStageDone
					x.Percent = 100
					x.Message = res.Detail
				})
			} else {
				job.fail(res.Detail)
			}
			st = job.snapshot()
		}
	}
	writeJSON(w, http.StatusOK, st)
}

// runUpdateInstall 执行完整的更新流程：检测版本 → 解析安装包 → 下载校验 → 调用平台安装。
func (s *Server) runUpdateInstall(job *updateInstallJob) {
	workDir := s.updateWorkDir()
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		job.fail("创建更新目录失败，请检查数据目录权限")
		return
	}
	s.logUpdate("开始应用内更新：当前版本 %s", s.cfg.Version)

	// 1) 重新查询最新版本，确保下载的是最新正式版。
	st := s.checkUpdate(context.Background(), "app", s.cfg.Version, true)
	if st.Error != "" {
		s.logUpdate("检测新版本失败：%s", st.Error)
		job.fail(st.Error)
		return
	}
	if !st.HasUpdate || st.Latest == "" {
		job.fail("当前已是最新版本，无需更新")
		return
	}
	latest := st.Latest
	job.update(func(x *updateInstallStatus) {
		x.TargetVersion = latest
		x.Stage = installStageDownloading
		x.Message = "正在获取安装包信息…"
	})

	// 2) 解析当前平台对应的安装包地址与 SHA-256。
	assetName := updateAssetName(latest)
	if assetName == "" {
		job.fail("当前平台暂不支持应用内更新，请前往 Releases 手动下载安装包")
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), updateDownloadTimeout)
	defer cancel()
	asset, err := resolveUpdateAsset(ctx, latest, assetName)
	if err != nil {
		s.logUpdate("获取安装包信息失败：%v", err)
		job.fail("获取安装包信息失败，请检查网络后重试")
		return
	}
	s.logUpdate("准备下载 %s（%d 字节，SHA-256 %s）", asset.Name, asset.Size, asset.Digest)
	job.update(func(x *updateInstallStatus) {
		x.Asset = asset.Name
		x.Total = asset.Size
		x.Message = "正在下载安装包…"
	})

	// 3) 下载并校验安装包；任何校验失败都会删除临时文件并中止安装。
	filePath := filepath.Join(workDir, asset.Name)
	cleanupOldUpdateFiles(workDir, asset.Name)
	if err := s.downloadUpdateAsset(ctx, job, asset, filePath); err != nil {
		s.logUpdate("下载或校验失败：%v", err)
		_ = os.Remove(filePath + ".part")
		_ = os.Remove(filePath)
		job.fail(err.Error())
		return
	}
	s.logUpdate("安装包已校验：%s", filePath)

	// 4) 调用平台安装流程（飞牛：appcenter-cli；Windows：静默安装程序）。
	job.update(func(x *updateInstallStatus) {
		x.Stage = installStageInstalling
		x.Percent = 100
		x.Message = "正在安装更新，TierDesk 将自动重启…"
	})
	if err := s.startPlatformInstall(filePath, latest); err != nil {
		s.logUpdate("启动安装失败：%v", err)
		job.fail("启动安装失败：" + err.Error())
		return
	}
	s.logUpdate("已启动安装流程")
}

// downloadUpdateAsset 下载安装包到目标路径并校验 SHA-256。
// 先写入 .part 临时文件，校验通过后再重命名，避免半成品被安装。
func (s *Server) downloadUpdateAsset(ctx context.Context, job *updateInstallJob, asset updateAsset, destPath string) error {
	partPath := destPath + ".part"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, asset.URL, nil)
	if err != nil {
		return errors.New("下载安装包失败，请检查网络后重试")
	}
	req.Header.Set("User-Agent", "TierDesk")
	client := &http.Client{Timeout: updateDownloadTimeout}
	resp, err := client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return errors.New("下载安装包超时，请检查网络后重试")
		}
		return errors.New("下载安装包失败，请检查网络后重试")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("下载安装包失败（HTTP %d）", resp.StatusCode)
	}
	total := asset.Size
	if resp.ContentLength > 0 {
		total = resp.ContentLength
	}
	job.update(func(x *updateInstallStatus) {
		x.Stage = installStageDownloading
		x.Total = total
		x.Message = "正在下载安装包…"
	})

	f, err := os.OpenFile(partPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return errors.New("无法写入更新目录，请检查磁盘权限")
	}
	hasher := sha256.New()
	buf := make([]byte, 64*1024)
	var written int64
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, werr := f.Write(buf[:n]); werr != nil {
				_ = f.Close()
				return errors.New("写入安装包失败，请检查磁盘空间")
			}
			_, _ = hasher.Write(buf[:n])
			written += int64(n)
			job.progress(written, total)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			_ = f.Close()
			if ctx.Err() != nil {
				return errors.New("下载安装包超时，请检查网络后重试")
			}
			return errors.New("下载安装包中断，请检查网络后重试")
		}
	}
	if err := f.Close(); err != nil {
		return errors.New("保存安装包失败，请检查磁盘空间")
	}
	if total > 0 && written != total {
		return errors.New("安装包下载不完整，请重试")
	}

	// 校验阶段：对比下载内容的 SHA-256 与发布方提供的摘要。
	job.update(func(x *updateInstallStatus) {
		x.Stage = installStageVerifying
		x.Percent = 100
		x.Downloaded = written
		x.Total = written
		x.Message = "正在校验安装包完整性…"
	})
	if asset.Digest == "" {
		return errors.New("未找到安装包校验信息，无法安全更新")
	}
	got := hex.EncodeToString(hasher.Sum(nil))
	if !strings.EqualFold(got, asset.Digest) {
		s.logUpdate("SHA-256 不匹配：期望 %s，实际 %s", asset.Digest, got)
		return errors.New("安装包校验失败（SHA-256 不匹配），已取消更新")
	}
	if err := os.Rename(partPath, destPath); err != nil {
		return errors.New("保存安装包失败，请检查磁盘权限")
	}
	return nil
}
