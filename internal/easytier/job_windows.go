//go:build windows

package easytier

import (
	"sync"
	"syscall"
	"unsafe"
)

// Job Object 相关 Win32 常量（见 Windows SDK winnt.h）。
const (
	// jobObjectInfoClassExtendedLimit 对应 JOBOBJECT_EXTENDED_LIMIT_INFORMATION 信息类。
	jobObjectInfoClassExtendedLimit = 9
	// jobObjectLimitKillOnJobClose 表示关闭 Job 句柄时结束 Job 内所有进程。
	jobObjectLimitKillOnJobClose = 0x00002000
	// Win32 进程访问权限：设置配额与终止进程（AssignProcessToJobObject 需要）。
	processSetQuota  = 0x0100
	processTerminate = 0x0001
)

var (
	kernel32Job                  = syscall.NewLazyDLL("kernel32.dll")
	procCreateJobObjectW         = kernel32Job.NewProc("CreateJobObjectW")
	procSetInformationJobObject  = kernel32Job.NewProc("SetInformationJobObject")
	procAssignProcessToJobObject = kernel32Job.NewProc("AssignProcessToJobObject")

	// 全局 Job 句柄：进程存活期间保持打开，进程退出时由系统关闭并触发 KILL_ON_JOB_CLOSE。
	jobMu          sync.Mutex
	killOnCloseJob syscall.Handle
	killOnCloseErr error
)

// jobObjectBasicLimitInformation 对应 JOBOBJECT_BASIC_LIMIT_INFORMATION。
type jobObjectBasicLimitInformation struct {
	PerProcessUserTimeLimit int64
	PerJobUserTimeLimit     int64
	LimitFlags              uint32
	MinimumWorkingSetSize   uintptr
	MaximumWorkingSetSize   uintptr
	ActiveProcessLimit      uint32
	Affinity                uintptr
	PriorityClass           uint32
	SchedulingClass         uint32
}

// ioCounters 对应 IO_COUNTERS。
type ioCounters struct {
	ReadOperationCount  uint64
	WriteOperationCount uint64
	OtherOperationCount uint64
	ReadTransferCount   uint64
	WriteTransferCount  uint64
	OtherTransferCount  uint64
}

// jobObjectExtendedLimitInformation 对应 JOBOBJECT_EXTENDED_LIMIT_INFORMATION。
type jobObjectExtendedLimitInformation struct {
	BasicLimitInformation jobObjectBasicLimitInformation
	IoInfo                ioCounters
	ProcessMemoryLimit    uintptr
	JobMemoryLimit        uintptr
	PeakProcessMemoryUsed uintptr
	PeakJobMemoryUsed     uintptr
}

// ensureKillOnCloseJob 懒创建带“关闭即终止”限制的 Job Object，全局复用同一个句柄。
func ensureKillOnCloseJob() (syscall.Handle, error) {
	jobMu.Lock()
	defer jobMu.Unlock()
	if killOnCloseJob != 0 || killOnCloseErr != nil {
		return killOnCloseJob, killOnCloseErr
	}
	h, _, err := procCreateJobObjectW.Call(0, 0)
	if h == 0 {
		killOnCloseErr = err
		return 0, err
	}
	var info jobObjectExtendedLimitInformation
	info.BasicLimitInformation.LimitFlags = jobObjectLimitKillOnJobClose
	r, _, setErr := procSetInformationJobObject.Call(
		h, jobObjectInfoClassExtendedLimit,
		uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info))
	if r == 0 {
		_ = syscall.CloseHandle(syscall.Handle(h))
		killOnCloseErr = setErr
		return 0, setErr
	}
	killOnCloseJob = syscall.Handle(h)
	return killOnCloseJob, nil
}

// assignProcessToKillOnCloseJob 把指定 PID 的进程放入全局 Job Object。
func assignProcessToKillOnCloseJob(pid uint32) error {
	job, err := ensureKillOnCloseJob()
	if err != nil {
		return err
	}
	// AssignProcessToJobObject 需要 PROCESS_SET_QUOTA 与 PROCESS_TERMINATE 权限。
	h, err := syscall.OpenProcess(processSetQuota|processTerminate, false, pid)
	if err != nil {
		return err
	}
	defer func() { _ = syscall.CloseHandle(h) }()
	r, _, assignErr := procAssignProcessToJobObject.Call(uintptr(job), uintptr(h))
	if r == 0 {
		return assignErr
	}
	return nil
}
