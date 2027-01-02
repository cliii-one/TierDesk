//go:build windows

package api

import (
	"fmt"
	"syscall"
	"unsafe"
)

// Win32 进程访问权限：查询受限信息与读取进程内存统计。
const (
	processQueryLimitedInfo = 0x1000
	processVMRead           = 0x0010
)

var (
	psapiWindows             = syscall.NewLazyDLL("psapi.dll")
	procGetProcessMemoryInfo = psapiWindows.NewProc("GetProcessMemoryInfo")
)

// processMemoryCounters 对应 Win32 PROCESS_MEMORY_COUNTERS 结构（64 位布局）。
type processMemoryCounters struct {
	Cb                      uint32
	PageFaultCount          uint32
	PeakWorkingSetSize      uintptr
	WorkingSetSize          uintptr
	QuotaPeakPagedPoolUsage uintptr
	QuotaPagedPoolUsage     uintptr
	QuotaPeakNonPagedPool   uintptr
	QuotaNonPagedPool       uintptr
	PagefileUsage           uintptr
	PeakPagefileUsage       uintptr
}

// processRSSBytes 通过 GetProcessMemoryInfo 读取指定进程的 WorkingSetSize（物理内存占用）。
func processRSSBytes(pid int) (uint64, error) {
	if pid <= 0 {
		return 0, fmt.Errorf("无效的进程号")
	}
	h, err := syscall.OpenProcess(processQueryLimitedInfo|processVMRead, false, uint32(pid))
	if err != nil {
		return 0, err
	}
	defer func() { _ = syscall.CloseHandle(h) }()

	var counters processMemoryCounters
	counters.Cb = uint32(unsafe.Sizeof(counters))
	r, _, callErr := procGetProcessMemoryInfo.Call(
		uintptr(h),
		uintptr(unsafe.Pointer(&counters)),
		uintptr(counters.Cb),
	)
	if r == 0 {
		return 0, callErr
	}
	return uint64(counters.WorkingSetSize), nil
}
