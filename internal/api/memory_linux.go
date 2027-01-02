//go:build linux

package api

import (
	"fmt"
	"os"
	"strconv"
	"strings"
)

// processRSSBytes 读取 /proc/<pid>/statm 的常驻内存页数并换算为字节（RSS）。
// statm 第二列为常驻页数，乘以系统页大小即为进程实际占用的物理内存。
func processRSSBytes(pid int) (uint64, error) {
	data, err := os.ReadFile(fmt.Sprintf("/proc/%d/statm", pid))
	if err != nil {
		return 0, err
	}
	fields := strings.Fields(string(data))
	if len(fields) < 2 {
		return 0, fmt.Errorf("statm 格式不正确")
	}
	pages, err := strconv.ParseUint(fields[1], 10, 64)
	if err != nil {
		return 0, err
	}
	return pages * uint64(os.Getpagesize()), nil
}
