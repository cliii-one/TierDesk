package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	qrcode "github.com/skip2/go-qrcode"

	"tierdesk/internal/easytier"
)

// resolvePortalConfig 取指定 WireGuard 客户端的最终配置文本：
// 内核导出的 client_config + 替换 Endpoint 为用户可达地址。
// 返回的 status 为 0 表示成功；否则 code/message 说明失败原因。
func (s *Server) resolvePortalConfig(ctx context.Context, clientName, endpoint string) (config string, finalEndpoint string, status int, code, message string) {
	clientName = strings.TrimSpace(clientName)
	if clientName == "" {
		return "", "", http.StatusBadRequest, "invalid_request", "缺少客户端名称（client）"
	}
	snap := s.sup.Snapshot()
	if !snap.Running || snap.RPCPortal == "" {
		return "", "", http.StatusConflict, "not_running", "内核未运行，请先启动配置"
	}
	qctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()

	info, err := s.cli.QueryPortal(qctx, snap.RPCPortal)
	if err != nil {
		return "", "", http.StatusConflict, "portal_unavailable", fmt.Sprintf("当前配置未启用 WireGuard 接入，或内核尚未就绪（%v）", err)
	}
	var target *easytier.PortalClient
	for i := range info.Clients {
		if info.Clients[i].Name == clientName {
			target = &info.Clients[i]
			break
		}
	}
	if target == nil {
		return "", "", http.StatusNotFound, "client_not_found", fmt.Sprintf("未找到 WireGuard 客户端 %q", clientName)
	}
	if strings.TrimSpace(target.ClientConfig) == "" {
		return "", "", http.StatusConflict, "client_config_unavailable", "客户端配置尚未生成，请确认门户已启用且配置已通过校验"
	}

	// 读取当前配置表单（用于兜底拿门户监听地址与虚拟网段）
	var form easytier.FormConfig
	hasForm := false
	if content, err := s.store.Read(snap.Config); err == nil {
		if f, err := easytier.FormFromToml(snap.Config, content); err == nil {
			form = f
			hasForm = true
		}
	}

	// 查询节点信息：既用于推导默认 Endpoint（公网 IP），也用于补齐虚拟网段到 AllowedIPs
	var node map[string]any
	if rawNode, err := s.cli.QueryNode(qctx, snap.RPCPortal); err == nil {
		_ = json.Unmarshal(rawNode, &node)
	}

	ep := strings.TrimSpace(endpoint)
	if ep == "" {
		// 默认端点 = 节点公网 IP + 门户监听端口。
		listen := ""
		if hasForm {
			listen = form.WG.Listen
		}
		if listen == "" {
			listen = info.Listener
		}
		// 优先公网 IPv6（IPv4 非公网但有公网 IPv6 时可直接入站），否则回退 IPv4
		ep = easytier.WireGuardAutoEndpoint(node, listen)
	}
	if ep == "" {
		return "", "", http.StatusBadRequest, "endpoint_required", "请填写手机可访问的公网地址或 DDNS（例如 mynas.example.com:11013）"
	}
	if err := easytier.ValidateEndpoint(ep); err != nil {
		return "", "", http.StatusBadRequest, "invalid_endpoint", err.Error()
	}

	final := easytier.RewriteEndpoint(target.ClientConfig, ep)
	// 内核生成的 AllowedIPs 只包含门户网段与代理网段；补上 EasyTier 虚拟网段，
	// 否则手机连上隧道后也无法访问 10.x 虚拟网络里的其他设备。
	overlayCIDR := ""
	if node != nil {
		if rawAddr, ok := node["ipv4_addr"].(string); ok {
			overlayCIDR = easytier.NetworkCIDRFromAddr(rawAddr)
		}
	}
	if overlayCIDR == "" && hasForm {
		overlayCIDR = easytier.NetworkCIDRFromAddr(form.IPv4)
	}
	if overlayCIDR != "" {
		final = easytier.EnsureAllowedIPs(final, []string{overlayCIDR})
	}
	return final, ep, 0, "", ""
}

func (s *Server) handleWGConfig(w http.ResponseWriter, r *http.Request) {
	clientName := r.URL.Query().Get("client")
	cfg, ep, status, code, msg := s.resolvePortalConfig(r.Context(), clientName, r.URL.Query().Get("endpoint"))
	if status != 0 {
		writeError(w, status, code, msg)
		return
	}
	if r.URL.Query().Get("download") == "1" {
		safe := sanitizeFilename(clientName)
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="tierdesk-%s.conf"`, safe))
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(cfg))
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{
		"client":   clientName,
		"endpoint": ep,
		"config":   cfg,
	})
}

func (s *Server) handleWGQR(w http.ResponseWriter, r *http.Request) {
	cfg, _, status, code, msg := s.resolvePortalConfig(r.Context(), r.URL.Query().Get("client"), r.URL.Query().Get("endpoint"))
	if status != 0 {
		writeError(w, status, code, msg)
		return
	}
	png, err := qrcode.Encode(cfg, qrcode.Medium, 240)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "生成二维码失败")
		return
	}
	w.Header().Set("Content-Type", "image/png")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(png)
}

// sanitizeFilename 仅保留字母数字与 - _ .，其余替换为下划线；空名回退 client。
func sanitizeFilename(name string) string {
	var b strings.Builder
	for _, r := range strings.TrimSpace(name) {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteRune('_')
		}
	}
	if b.Len() == 0 {
		return "client"
	}
	return b.String()
}
