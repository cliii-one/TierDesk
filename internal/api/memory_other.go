//go:build !linux && !windows

package api

import "fmt"

// processRSSBytes 在其他平台暂不支持读取进程常驻内存。
func processRSSBytes(pid int) (uint64, error) {
	return 0, fmt.Errorf("当前平台不支持读取内存占用")
}
