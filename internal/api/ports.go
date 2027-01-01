package api

import (
	"net/http"
	"strconv"

	"tierdesk/internal/easytier"
)

// handleFreePort 返回一个 TCP 与 UDP 均空闲的监听端口建议，供配置表单“使用空闲端口”按钮调用。
// 查询参数 from（默认 11010）表示从该端口开始向后查找。
func (s *Server) handleFreePort(w http.ResponseWriter, r *http.Request) {
	from := 11010
	if raw := r.URL.Query().Get("from"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			from = n
		}
	}
	if from < 1 || from > 65535 {
		from = 11010
	}
	port, ok := easytier.NextFreePort(from)
	if !ok {
		writeError(w, http.StatusServiceUnavailable, "no_free_port", "未找到可用的空闲端口，请手动填写监听地址")
		return
	}
	portStr := strconv.Itoa(port)
	writeJSON(w, http.StatusOK, map[string]any{
		"port": port,
		"listeners": []string{
			"tcp://0.0.0.0:" + portStr,
			"udp://0.0.0.0:" + portStr,
		},
	})
}
