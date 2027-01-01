package easytier

import (
	"bufio"
	"bytes"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// selfInducedRPCWarning 是 EasyTier 内核在关闭 CLI 的 RPC 连接时打印的警告特征：
//
//	WARN easytier_core::rpc::bidirect: peer rpc transport read aborted, exiting
//
// 本应用会调用 easytier-cli 查询状态（node / peer / stats / vpn-portal），
// 每次 CLI 进程退出都会触发一条这样的警告。它并不代表网络异常，
// 但会在几小时内刷满日志、挤掉真正有用的信息，因此统一视为“自触发噪音”过滤掉。
const selfInducedRPCWarning = "easytier_core::rpc::bidirect: peer rpc transport read aborted, exiting"

// IsNoisyKernelLogLine 判断一行内核日志是否属于本应用查询状态时产生的 RPC 断开噪音。
// 供控制台输出过滤器与日志读取接口共用，保证采集与展示规则一致。
func IsNoisyKernelLogLine(line string) bool {
	// 只过滤该模块的完整 WARN，不能因错误详情引用同一段文字就丢掉整条错误。
	prefix, matched := strings.CutSuffix(strings.TrimSpace(line), selfInducedRPCWarning)
	if !matched {
		return false
	}
	fields := strings.Fields(prefix)
	return len(fields) > 0 && fields[len(fields)-1] == "WARN"
}

// logFilterWriter 按行过滤内核控制台输出：完整行先判断是否为噪音再写入目标；
// 不完整的行先缓存，等后续写入补齐换行后处理，避免把一条警告拆成两半漏过过滤。
type logFilterWriter struct {
	mu  sync.Mutex
	dst io.Writer
	buf []byte
}

// newLogFilterWriter 包装目标写入器（通常是日志文件 + 内存尾部缓冲的 MultiWriter）。
func newLogFilterWriter(dst io.Writer) *logFilterWriter {
	return &logFilterWriter{dst: dst}
}

// Write 实现 io.Writer；对调用方始终返回全部字节已处理，避免底层写入器影响内核输出管道。
func (w *logFilterWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.buf = append(w.buf, p...)
	// 逐行处理已经完整的行，最后一段不完整的保留在缓冲区等待下次写入
	for {
		idx := bytes.IndexByte(w.buf, '\n')
		if idx < 0 {
			break
		}
		line := w.buf[:idx+1]
		if !IsNoisyKernelLogLine(string(line)) {
			if _, err := w.dst.Write(line); err != nil {
				return len(p), err
			}
		}
		w.buf = w.buf[idx+1:]
	}
	return len(p), nil
}

// Flush 在进程退出前吐出剩余未换行的尾巴（噪音行直接丢弃）。
func (w *logFilterWriter) Flush() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) == 0 {
		return nil
	}
	data := w.buf
	w.buf = nil
	if IsNoisyKernelLogLine(string(data)) {
		return nil
	}
	_, err := w.dst.Write(data)
	return err
}

// compactConsoleLog 在启动内核前清理历史 console.log 中的自触发 RPC 警告（升级后首次启动生效）。
// 采用同目录临时文件 + 原子替换，避免写到一半损坏原日志；文件不存在或为空时直接跳过。
func compactConsoleLog(path string) error {
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if info.Size() == 0 {
		return nil
	}

	src, err := os.Open(path)
	if err != nil {
		return err
	}
	defer src.Close()

	// 通常控制台输出已经在写入时过滤。先找到首条旧警告，没有就不创建临时文件，
	// 避免每次重启都把已经干净的日志完整写回磁盘。
	reader := bufio.NewReaderSize(src, 64*1024)
	var prefix int64
	for {
		line, readErr := reader.ReadString('\n')
		if readErr != nil && readErr != io.EOF {
			return readErr
		}
		if IsNoisyKernelLogLine(line) {
			break
		}
		if readErr == io.EOF {
			return nil
		}
		prefix += int64(len(line))
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".console-compact-*")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	ok := false
	defer func() {
		if !ok {
			_ = tmp.Close()
			_ = os.Remove(tmpPath)
		}
	}()

	// SectionReader 使用独立偏移量，不会打乱上面缓冲读取器已经预读的内容。
	if _, err := io.Copy(tmp, io.NewSectionReader(src, 0, prefix)); err != nil {
		return err
	}
	writer := bufio.NewWriterSize(tmp, 64*1024)
	for {
		line, rerr := reader.ReadString('\n')
		if len(line) > 0 && !IsNoisyKernelLogLine(line) {
			if _, werr := writer.WriteString(line); werr != nil {
				return werr
			}
		}
		if rerr != nil {
			if rerr == io.EOF {
				break
			}
			return rerr
		}
	}
	if err := writer.Flush(); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return err
	}
	ok = true
	return nil
}

// compactConsoleLogBestEffort 清理历史噪音；失败只记录管理器日志，不阻止内核启动。
func compactConsoleLogBestEffort(path string) {
	if err := compactConsoleLog(path); err != nil {
		log.Printf("[supervisor] 清理历史控制台日志失败: %v", err)
	}
}
