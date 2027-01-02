//go:build !linux && !windows

package api

import "errors"

// selfUpdateSupported 其他平台暂不支持应用内更新。
func selfUpdateSupported() bool {
	return false
}

// startPlatformInstall 其他平台暂不支持应用内更新。
func (s *Server) startPlatformInstall(filePath string) error {
	return errors.New("当前平台不支持应用内更新")
}

// readPlatformInstallResult 其他平台无安装结果文件。
func readPlatformInstallResult(workDir string) (done, ok bool, detail string) {
	return false, false, ""
}
