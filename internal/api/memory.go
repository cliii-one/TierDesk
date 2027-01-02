package api

import (
	"net/http"
	"os"
)

// memoryStatus 是 /api/memory 的返回结构：TierDesk 管理器与 EasyTier 内核的常驻内存占用（RSS）。
type memoryStatus struct {
	ManagerBytes uint64 `json:"managerBytes"`
	KernelBytes  uint64 `json:"kernelBytes,omitempty"`
	TotalBytes   uint64 `json:"totalBytes"`
	ManagerPID   int    `json:"managerPid"`
	KernelPID    int    `json:"kernelPid,omitempty"`
	Error        string `json:"error,omitempty"`
}

// handleMemory 实时读取当前 TierDesk 管理器进程与（若在运行的）EasyTier 内核进程的内存占用。
// 不缓存，数值来自操作系统进程统计，不是估算或硬编码。
func (s *Server) handleMemory(w http.ResponseWriter, r *http.Request) {
	status := memoryStatus{ManagerPID: os.Getpid()}
	managerBytes, err := processRSSBytes(os.Getpid())
	if err != nil {
		status.Error = "读取管理器内存占用失败"
	} else {
		status.ManagerBytes = managerBytes
	}
	// 内核进程由管理器启动并托管；运行中时一并统计，便于看出总占用。
	if snap := s.sup.Snapshot(); snap.Running && snap.PID > 0 {
		status.KernelPID = snap.PID
		if kernelBytes, kerr := processRSSBytes(snap.PID); kerr == nil {
			status.KernelBytes = kernelBytes
		}
	}
	status.TotalBytes = status.ManagerBytes + status.KernelBytes
	writeJSON(w, http.StatusOK, status)
}
