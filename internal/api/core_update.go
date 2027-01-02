package api

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"tierdesk/internal/easytier"
)

const (
	// maxCoreFileBytes 单个内核文件解压后的体积上限。
	maxCoreFileBytes = 160 << 20
	// coreChecksumFile EasyTier 官方 Release 中的校验文件名（sha256sum 格式）。
	coreChecksumFile = "SHA256SUMS"
	// coreInstallTimeout 探测新内核版本时的超时时间。
	coreInstallTimeout = 10 * time.Second
)

// updateCoreAssetName 根据当前平台与架构推导 EasyTier 官方内核压缩包文件名。
func updateCoreAssetName(version string) string {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v == "" {
		return ""
	}
	switch runtime.GOOS {
	case "linux":
		switch runtime.GOARCH {
		case "arm64":
			return fmt.Sprintf("easytier-linux-aarch64-v%s.zip", v)
		case "amd64":
			return fmt.Sprintf("easytier-linux-x86_64-v%s.zip", v)
		}
	case "windows":
		switch runtime.GOARCH {
		case "amd64":
			return fmt.Sprintf("easytier-windows-x86_64-v%s.zip", v)
		case "arm64":
			return fmt.Sprintf("easytier-windows-arm64-v%s.zip", v)
		}
	}
	return ""
}

// resolveCoreAsset 解析 EasyTier 内核压缩包的下载地址与 SHA-256：
// 优先使用 GitHub Release API 的附件摘要，取不到时回退读取官方 SHA256SUMS。
func resolveCoreAsset(ctx context.Context, version string) (updateAsset, error) {
	assetName := updateCoreAssetName(version)
	if assetName == "" {
		return updateAsset{}, errors.New("当前平台暂不支持内核在线更新")
	}
	repo := updateRepo("core")
	asset, apiErr := fetchReleaseAssetFromAPI(ctx, repo, version, assetName)
	if apiErr == nil && asset.URL != "" {
		if asset.Digest == "" {
			if sum, err := fetchChecksumDigestFrom(ctx, repo, version, coreChecksumFile, assetName); err == nil {
				asset.Digest = sum
			}
		}
		if asset.Digest == "" {
			return updateAsset{}, errors.New("未找到内核包校验信息，无法安全更新")
		}
		return asset, nil
	}
	sum, err := fetchChecksumDigestFrom(ctx, repo, version, coreChecksumFile, assetName)
	if err != nil {
		if apiErr != nil {
			return updateAsset{}, fmt.Errorf("%v；%v", apiErr, err)
		}
		return updateAsset{}, err
	}
	return updateAsset{Name: assetName, URL: releaseDownloadURLForRepo(repo, version, assetName), Digest: sum}, nil
}

// extractCorePackage 从官方内核 zip 中提取当前平台需要的文件到 staging 目录。
// 只按文件名白名单提取，不保留压缩包内的目录结构，避免目录穿越。
func extractCorePackage(zipPath, destDir string, names []string) (map[string]string, error) {
	if len(names) == 0 {
		return nil, errors.New("当前平台无可用内核文件清单")
	}
	if err := os.RemoveAll(destDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return nil, err
	}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return nil, errors.New("内核包不是有效的 zip 文件")
	}
	defer func() { _ = zr.Close() }()

	// 白名单：小写文件名 → 规范文件名；按声明顺序 core 在前。
	want := make(map[string]string, len(names))
	for _, n := range names {
		want[strings.ToLower(n)] = n
	}
	out := make(map[string]string, len(names))
	for _, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		base := filepath.Base(f.Name)
		canonical, ok := want[strings.ToLower(base)]
		if !ok {
			continue
		}
		if _, dup := out[canonical]; dup {
			continue
		}
		if f.UncompressedSize64 > maxCoreFileBytes {
			return nil, fmt.Errorf("内核包文件 %s 体积异常", base)
		}
		rc, err := f.Open()
		if err != nil {
			return nil, fmt.Errorf("读取内核包文件 %s 失败", base)
		}
		dst := filepath.Join(destDir, canonical)
		mode := os.FileMode(0o644)
		if runtime.GOOS != "windows" || strings.HasSuffix(strings.ToLower(canonical), ".exe") {
			mode = 0o755
		}
		outFile, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
		if err != nil {
			_ = rc.Close()
			return nil, fmt.Errorf("写入内核文件 %s 失败", base)
		}
		n, copyErr := io.Copy(outFile, io.LimitReader(rc, maxCoreFileBytes+1))
		_ = outFile.Close()
		_ = rc.Close()
		if copyErr != nil || n > maxCoreFileBytes {
			return nil, fmt.Errorf("解压内核文件 %s 失败", base)
		}
		_ = os.Chmod(dst, mode)
		out[canonical] = dst
	}
	for _, n := range names {
		if out[n] == "" {
			return nil, fmt.Errorf("内核包缺少文件 %s", n)
		}
	}
	return out, nil
}

// verifyCoreBinaryVersion 执行内核二进制的 --version，确认版本号与目标版本一致。
func verifyCoreBinaryVersion(binPath, targetVersion string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), coreInstallTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, binPath, "--version")
	hideChildWindow(cmd)
	out, err := cmd.Output()
	if err != nil {
		return "", errors.New("内核程序无法运行")
	}
	line := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	fields := strings.Fields(line)
	got := line
	if len(fields) >= 2 {
		got = fields[1]
	}
	target := strings.TrimPrefix(strings.TrimSpace(targetVersion), "v")
	if got != target && !strings.HasPrefix(got, target+"-") {
		return got, fmt.Errorf("版本不匹配（期望 %s，实际 %s）", target, got)
	}
	return got, nil
}

// copyFileWithMode 把 src 复制到 dst（用于备份与替换内核文件）。
func copyFileWithMode(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	tmp := dst + ".tierdesk-new"
	out, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		_ = os.Remove(tmp)
		return copyErr
	}
	if closeErr != nil {
		_ = os.Remove(tmp)
		return closeErr
	}
	_ = os.Chmod(tmp, mode)
	// 替换目标文件；Windows 上文件句柄释放可能略有延迟，稍作重试。
	var renameErr error
	for i := 0; i < 6; i++ {
		if renameErr = os.Rename(tmp, dst); renameErr == nil {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	_ = os.Remove(tmp)
	return renameErr
}

// installCoreBinaries 停内核 → 备份旧文件 → 替换为新内核 → 校验版本 → 按需重启网络；
// 任一步失败恢复旧内核并重新拉起原网络。
func (s *Server) installCoreBinaries(staged map[string]string, targetVersion string) error {
	binDir := filepath.Dir(s.coreBin)
	names := coreBinaryNames()
	workDir := s.updateWorkDir()
	backupDir := filepath.Join(workDir, "core-backup")

	// 记录当前运行状态：更新期间需要先停内核，完成后按原配置恢复。
	var wasRunning bool
	var runningConfig string
	if s.sup != nil {
		if snap := s.sup.Snapshot(); snap.Running && snap.Config != "" {
			wasRunning = true
			runningConfig = snap.Config
			if err := s.sup.Stop(); err != nil {
				return fmt.Errorf("停止当前内核失败：%v", err)
			}
		}
	}

	_ = os.RemoveAll(backupDir)
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return errors.New("创建内核备份目录失败，请检查磁盘权限")
	}
	// 备份现有文件（不存在则跳过，回滚时会删除新增文件）。
	for _, name := range names {
		dst := filepath.Join(binDir, name)
		if st, err := os.Stat(dst); err == nil && !st.IsDir() {
			if err := copyFileWithMode(dst, filepath.Join(backupDir, name), st.Mode().Perm()); err != nil {
				if wasRunning && s.sup != nil {
					_ = s.sup.Start(runningConfig)
				}
				return fmt.Errorf("备份旧内核文件失败：%v", err)
			}
		}
	}
	restore := func() {
		for _, name := range names {
			oldPath := filepath.Join(backupDir, name)
			dst := filepath.Join(binDir, name)
			if _, err := os.Stat(oldPath); err == nil {
				st, _ := os.Stat(oldPath)
				mode := os.FileMode(0o644)
				if st != nil {
					mode = st.Mode().Perm()
				}
				_ = copyFileWithMode(oldPath, dst, mode)
			} else {
				_ = os.Remove(dst)
			}
		}
		if wasRunning && s.sup != nil {
			if err := s.sup.Start(runningConfig); err != nil {
				s.logUpdate("回滚后重启旧内核失败：%v", err)
			}
		}
	}

	// 替换文件
	for _, name := range names {
		src := staged[name]
		if src == "" {
			continue
		}
		st, err := os.Stat(src)
		if err != nil {
			restore()
			return fmt.Errorf("缺少内核文件 %s，已恢复旧内核", name)
		}
		if err := copyFileWithMode(src, filepath.Join(binDir, name), st.Mode().Perm()); err != nil {
			restore()
			return fmt.Errorf("替换内核文件 %s 失败，已恢复旧内核：%v", name, err)
		}
	}

	// 校验落盘的新内核版本
	got := easytier.CoreVersion(s.coreBin)
	if got == "" {
		restore()
		return errors.New("新内核无法读取版本号，已恢复旧内核")
	}
	target := strings.TrimPrefix(strings.TrimSpace(targetVersion), "v")
	if got != target && !strings.HasPrefix(got, target+"-") {
		restore()
		return fmt.Errorf("新内核版本校验失败（期望 %s，实际 %s），已恢复旧内核", target, got)
	}

	// 原网络在运行则用新内核重新启动
	if wasRunning && s.sup != nil {
		if err := s.sup.Start(runningConfig); err != nil {
			restore()
			return fmt.Errorf("使用新内核启动网络失败，已恢复旧内核：%v", err)
		}
	}
	_ = os.RemoveAll(backupDir)
	return nil
}

// runCoreUpdate 执行内核在线更新：检查稳定版 → 下载校验 → 解压 → 替换并重启内核。
func (s *Server) runCoreUpdate(job *updateInstallJob) {
	workDir := s.updateWorkDir()
	if err := os.MkdirAll(workDir, 0o700); err != nil {
		job.fail("创建更新目录失败，请检查数据目录权限")
		return
	}
	oldVersion := s.currentCoreVersion()
	s.logUpdate("开始内核在线更新：当前版本 %s", oldVersion)

	// 1) 重新检测最新稳定版内核
	st := s.checkUpdate(context.Background(), "core", oldVersion, true)
	if st.Error != "" {
		s.logUpdate("检测最新内核失败：%s", st.Error)
		job.fail(st.Error)
		return
	}
	if !st.HasUpdate || st.Latest == "" {
		job.fail("当前已是最新稳定版内核，无需更新")
		return
	}
	latest := st.Latest
	job.update(func(x *updateInstallStatus) {
		x.Target = "core"
		x.TargetVersion = latest
		x.CurrentVersion = oldVersion
		x.Stage = installStageDownloading
		x.Message = "正在获取内核安装包信息…"
	})

	// 2) 解析内核压缩包地址与校验摘要
	ctx, cancel := context.WithTimeout(context.Background(), updateDownloadTimeout)
	defer cancel()
	asset, err := resolveCoreAsset(ctx, latest)
	if err != nil {
		s.logUpdate("获取内核安装包信息失败：%v", err)
		job.fail("获取内核安装包信息失败，请检查网络后重试")
		return
	}
	s.logUpdate("准备下载内核包 %s（%d 字节，SHA-256 %s）", asset.Name, asset.Size, asset.Digest)
	job.update(func(x *updateInstallStatus) {
		x.Asset = asset.Name
		x.Total = asset.Size
		x.Message = "正在下载内核安装包…"
	})

	// 3) 下载并校验 SHA-256（复用应用更新的重试、续传与镜像逻辑）
	zipPath := filepath.Join(workDir, asset.Name)
	cleanupOldUpdateFiles(workDir, asset.Name)
	if err := s.downloadUpdateAsset(ctx, job, asset, zipPath); err != nil {
		s.logUpdate("内核包下载或校验失败：%v", err)
		_ = os.Remove(zipPath)
		job.fail(err.Error())
		return
	}
	s.logUpdate("内核包已校验：%s", zipPath)

	// 4) 解压并校验新内核版本
	job.update(func(x *updateInstallStatus) {
		x.Stage = installStageInstalling
		x.Percent = 100
		x.Message = "正在解压并校验新内核…"
	})
	stageDir := filepath.Join(workDir, "core-staging")
	staged, err := extractCorePackage(zipPath, stageDir, coreBinaryNames())
	if err != nil {
		_ = os.RemoveAll(stageDir)
		_ = os.Remove(zipPath)
		s.logUpdate("解压内核包失败：%v", err)
		job.fail("解压内核包失败：" + err.Error())
		return
	}
	coreName := coreBinaryNames()[0]
	if _, err := verifyCoreBinaryVersion(staged[coreName], latest); err != nil {
		_ = os.RemoveAll(stageDir)
		_ = os.Remove(zipPath)
		s.logUpdate("新内核版本校验失败：%v", err)
		job.fail("新内核校验失败，已取消更新")
		return
	}

	// 5) 停内核 → 备份 → 替换 → 校验 → 重启网络
	job.update(func(x *updateInstallStatus) {
		x.Message = "正在安装新内核并重启网络…"
	})
	if err := s.installCoreBinaries(staged, latest); err != nil {
		_ = os.RemoveAll(stageDir)
		s.logUpdate("安装新内核失败：%v", err)
		job.fail(err.Error())
		return
	}

	// 6) 成功：更新内存中的内核版本，清理临时文件
	newVersion := easytier.CoreVersion(s.coreBin)
	if newVersion == "" {
		newVersion = latest
	}
	s.setCoreVersion(newVersion)
	_ = os.RemoveAll(stageDir)
	_ = os.Remove(zipPath)
	s.logUpdate("内核在线更新完成：%s → %s", oldVersion, newVersion)
	job.update(func(x *updateInstallStatus) {
		x.Stage = installStageDone
		x.Percent = 100
		x.CurrentVersion = newVersion
		x.Message = "内核已更新到 v" + latest + "，正在刷新页面…"
	})
}
