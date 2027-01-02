package api

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	// maxUpdatePackageBytes 单个安装包解压后的总大小上限，防止异常压缩包占满磁盘。
	maxUpdatePackageBytes = 300 << 20
	// maxUpdatePackageFiles 安装包内文件数量上限。
	maxUpdatePackageFiles = 2000
)

// stagedUpdatePackage 描述已解包并校验过的更新包。
type stagedUpdatePackage struct {
	Dir      string            // 暂存目录（含 manifest、cmd、config、wizard、图标与 app/）
	AppDir   string            // 暂存目录下的 app/（含 bin、ui、config）
	Manifest map[string]string // manifest 的键值
}

// cleanPackagePath 清洗压缩包条目路径并拒绝目录穿越。
func cleanPackagePath(name string) (string, error) {
	name = strings.TrimPrefix(filepath.ToSlash(name), "./")
	if name == "" || name == "." {
		return "", nil
	}
	if strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
		return "", fmt.Errorf("安装包包含非法路径：%s", name)
	}
	return name, nil
}

// extractTarGz 把 gzip 压缩的 tar 解压到目标目录；allowed 返回 true 的条目才会写出。
func extractTarGz(srcPath, destDir string, allowed func(string) bool) (int64, error) {
	f, err := os.Open(srcPath)
	if err != nil {
		return 0, err
	}
	defer func() { _ = f.Close() }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return 0, fmt.Errorf("安装包不是有效的 gzip 文件：%w", err)
	}
	defer func() { _ = gz.Close() }()

	tr := tar.NewReader(gz)
	var total int64
	fileCount := 0
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return 0, fmt.Errorf("读取安装包失败：%w", err)
		}
		rel, err := cleanPackagePath(hdr.Name)
		if err != nil {
			return 0, err
		}
		if rel == "" {
			continue
		}
		if allowed != nil && !allowed(rel) {
			continue
		}
		target := filepath.Join(destDir, rel)
		switch hdr.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return 0, err
			}
		case tar.TypeReg:
			fileCount++
			if fileCount > maxUpdatePackageFiles {
				return 0, errors.New("安装包文件数量异常")
			}
			if hdr.Size < 0 || total+hdr.Size > maxUpdatePackageBytes {
				return 0, errors.New("安装包体积异常")
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return 0, err
			}
			mode := os.FileMode(0o644)
			if hdr.FileInfo().Mode()&0o111 != 0 {
				mode = 0o755
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
			if err != nil {
				return 0, err
			}
			n, copyErr := io.Copy(out, io.LimitReader(tr, hdr.Size))
			closeErr := out.Close()
			if copyErr != nil {
				return 0, copyErr
			}
			if closeErr != nil {
				return 0, closeErr
			}
			total += n
			_ = os.Chmod(target, mode)
		default:
			// 忽略链接、设备等特殊条目，安装包只需普通文件与目录。
		}
	}
	if fileCount == 0 {
		return 0, errors.New("安装包内容为空")
	}
	return total, nil
}

// parseManifest 解析 fpk manifest（key = value 格式）。
func parseManifest(data []byte) map[string]string {
	out := map[string]string{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		idx := strings.Index(line, "=")
		if idx <= 0 {
			continue
		}
		out[strings.TrimSpace(line[:idx])] = strings.TrimSpace(line[idx+1:])
	}
	return out
}

// expectedFnOSPlatform 返回当前架构对应的 fpk platform 字段值。
func expectedFnOSPlatform() string {
	switch runtime.GOARCH {
	case "arm64":
		return "arm"
	case "amd64":
		return "x86"
	}
	return ""
}

// allowedFpkEntry 只放行 fpk 约定的根文件与目录，避免把任意内容写入安装目录。
func allowedFpkEntry(rel string) bool {
	switch rel {
	case "manifest", "ICON.PNG", "ICON_256.PNG", "app.tgz":
		return true
	}
	for _, prefix := range []string{"cmd/", "config/", "wizard/"} {
		if strings.HasPrefix(rel, prefix) {
			return true
		}
	}
	return false
}

// extractUpdatePackage 解包并校验下载好的 .fpk：
// 校验 appname、版本号、platform 与关键文件，并执行新版本管理器 --version 确认版本号一致。
func extractUpdatePackage(fpkPath, destDir, appName, targetVersion string) (*stagedUpdatePackage, error) {
	if err := os.RemoveAll(destDir); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(destDir, 0o700); err != nil {
		return nil, err
	}
	if _, err := extractTarGz(fpkPath, destDir, allowedFpkEntry); err != nil {
		return nil, fmt.Errorf("解压安装包失败：%w", err)
	}

	manifestData, err := os.ReadFile(filepath.Join(destDir, "manifest"))
	if err != nil {
		return nil, errors.New("安装包缺少 manifest")
	}
	manifest := parseManifest(manifestData)
	if manifest["appname"] != appName {
		return nil, fmt.Errorf("安装包应用名不匹配（期望 %s，实际 %s）", appName, manifest["appname"])
	}
	wantVersion := strings.TrimSpace(strings.TrimPrefix(targetVersion, "v"))
	if manifest["version"] != wantVersion {
		return nil, fmt.Errorf("安装包版本与目标版本不一致（目标 %s，安装包 %s）", wantVersion, manifest["version"])
	}
	if plat := manifest["platform"]; plat != "" && plat != "all" {
		want := expectedFnOSPlatform()
		if want == "" || plat != want {
			return nil, fmt.Errorf("安装包架构不匹配（当前 %s，安装包 %s）", want, plat)
		}
	}

	// 解包内层 app.tgz 到 app/ 目录。
	appDir := filepath.Join(destDir, "app")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		return nil, err
	}
	appTgz := filepath.Join(destDir, "app.tgz")
	if _, err := extractTarGz(appTgz, appDir, nil); err != nil {
		return nil, fmt.Errorf("解压应用文件失败：%w", err)
	}
	_ = os.Remove(appTgz)

	managerBin := filepath.Join(appDir, "bin", "tierdesk-manager")
	if st, err := os.Stat(managerBin); err != nil || st.IsDir() {
		return nil, errors.New("安装包缺少 bin/tierdesk-manager")
	}
	if st, err := os.Stat(filepath.Join(destDir, "cmd", "main")); err != nil || st.IsDir() {
		return nil, errors.New("安装包缺少 cmd/main")
	}
	if err := os.Chmod(managerBin, 0o755); err != nil {
		return nil, err
	}

	// 执行新版本管理器的 --version，确认二进制与目标版本一致（安装包已通过 SHA-256 校验）。
	out, err := exec.Command(managerBin, "--version").Output()
	if err != nil {
		return nil, errors.New("新版本程序无法运行，已取消更新")
	}
	gotVersion := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(string(out)), "v"))
	if gotVersion != wantVersion {
		return nil, fmt.Errorf("新版本程序版本异常（期望 %s，实际 %s）", wantVersion, gotVersion)
	}
	return &stagedUpdatePackage{Dir: destDir, AppDir: appDir, Manifest: manifest}, nil
}
