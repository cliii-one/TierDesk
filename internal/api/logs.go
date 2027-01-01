package api

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"tierdesk/internal/easytier"
)

// 日志文件白名单：easytier 内核滚动日志（easytier.log、easytier.log.xxxx）与控制台捕获文件。
// 严格正则避免任何路径分隔符或目录穿越。
var allowedLogName = regexp.MustCompile(`^(easytier\.log(\.[A-Za-z0-9._-]+)?|console\.log)$`)

func isAllowedLogFile(name string) bool {
	return allowedLogName.MatchString(name) && !strings.Contains(name, "/") && !strings.Contains(name, "\\")
}

type logFileInfo struct {
	Name       string `json:"name"`
	Size       int64  `json:"size"`
	ModifiedAt int64  `json:"modifiedAt"`
}

func (s *Server) handleListLogs(w http.ResponseWriter, r *http.Request) {
	dir := s.store.LogsDir()
	entries, err := os.ReadDir(dir)
	if err != nil && !os.IsNotExist(err) {
		writeError(w, http.StatusInternalServerError, "internal", "读取日志目录失败")
		return
	}
	files := make([]logFileInfo, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		name := entry.Name()
		if !isAllowedLogFile(name) {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		files = append(files, logFileInfo{Name: name, Size: info.Size(), ModifiedAt: info.ModTime().Unix()})
	}
	sort.Slice(files, func(i, j int) bool {
		if files[i].ModifiedAt != files[j].ModifiedAt {
			return files[i].ModifiedAt > files[j].ModifiedAt
		}
		return files[i].Name < files[j].Name
	})
	writeJSON(w, http.StatusOK, map[string]any{"files": files})
}

func (s *Server) handleReadLog(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("file")
	if !isAllowedLogFile(name) {
		writeError(w, http.StatusBadRequest, "invalid_name", "日志文件名不合法")
		return
	}
	lines := 300
	if raw := r.URL.Query().Get("lines"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_request", "lines 需为数字")
			return
		}
		lines = n
	}
	if lines < 1 {
		lines = 1
	}
	if lines > 2000 {
		lines = 2000
	}
	logPath := filepath.Join(s.store.LogsDir(), name)
	text, err := tailFile(logPath, lines, 512*1024)
	if os.IsNotExist(err) {
		writeError(w, http.StatusNotFound, "not_found", "日志文件不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "读取日志失败")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"file": name, "text": text})
}

// 日志尾部读取参数：初始窗口 512KB，若窗口内过滤后有效行不足则翻倍向前找，
// 最多扫描 8MB，避免超大历史日志把一次请求拖慢。
const logTailMaxScan = int64(8 * 1024 * 1024)

// tailFile 从文件末尾读取末尾内容，返回最后 maxLines 条“有效行”。
// 有效行会跳过 isNoisyLogLine 判定的自触发噪音（内核查询 RPC 连接断开警告）；
// 若末尾几乎全是噪音，会自动扩大向前读取的窗口，确保仍能显示最近的有效日志。
func tailFile(path string, maxLines, maxBytes int) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return "", err
	}
	size := info.Size()
	if size == 0 {
		return "", nil
	}

	window := int64(maxBytes)
	if window <= 0 {
		window = 512 * 1024
	}
	for {
		if window > size {
			window = size
		}
		if window > logTailMaxScan {
			window = logTailMaxScan
		}
		start := size - window
		buf := make([]byte, window)
		if _, err := f.ReadAt(buf, start); err != nil && err != io.EOF {
			return "", err
		}
		text := string(buf)
		// 从文件中间截取时，第一行可能是不完整的，丢弃它。
		if start > 0 {
			if i := strings.IndexByte(text, '\n'); i >= 0 {
				text = text[i+1:]
			} else {
				text = ""
			}
		}
		lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
		if len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		// 过滤掉自触发噪音，只保留真正有意义的日志行
		kept := make([]string, 0, len(lines))
		for _, line := range lines {
			if easytier.IsNoisyKernelLogLine(line) {
				continue
			}
			kept = append(kept, line)
		}
		if len(kept) >= maxLines || start == 0 || window >= logTailMaxScan {
			if len(kept) > maxLines {
				kept = kept[len(kept)-maxLines:]
			}
			return strings.Join(kept, "\n"), nil
		}
		// 当前窗口有效行不够：翻倍窗口继续向前读取
		window *= 2
	}
}
