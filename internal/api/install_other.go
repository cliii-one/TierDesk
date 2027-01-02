//go:build !linux && !windows

package api

import (
	"errors"
	"os/exec"
)

// selfUpdateSupported 其他平台暂不支持应用内更新。
func selfUpdateSupported() bool {
	return false
}

// startPlatformInstall 其他平台暂不支持应用内更新。
func (s *Server) startPlatformInstall(filePath, targetVersion string) error {
	return errors.New("当前平台不支持应用内更新")
}

// coreBinaryNames 其他平台暂不支持内核在线更新。
func coreBinaryNames() []string { return nil }

// coreUpdateSupported 其他平台暂不支持内核在线更新。
func (s *Server) coreUpdateSupported() bool { return false }

// hideChildWindow 其他平台无需处理。
func hideChildWindow(cmd *exec.Cmd) {}
