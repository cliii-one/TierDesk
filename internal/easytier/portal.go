package easytier

import (
	"encoding/json"
	"fmt"
	"net"
	"regexp"
	"strings"
)

// PortalInfo 是归一后的 WireGuard 门户信息，直接返回给前端渲染。
type PortalInfo struct {
	Enabled  bool           `json:"enabled"`
	Listener string         `json:"listener,omitempty"`
	Clients  []PortalClient `json:"clients"`
	Error    string         `json:"error,omitempty"`
}

// PortalClient 是单个 WireGuard 门户客户端的展示信息。
type PortalClient struct {
	Name         string   `json:"name"`
	VirtualIP    string   `json:"virtualIp"`
	Groups       []string `json:"groups,omitempty"`
	State        string   `json:"state"`
	PeerID       string   `json:"peerId,omitempty"`
	Endpoint     string   `json:"endpoint,omitempty"`
	TunnelIP     string   `json:"tunnelIp,omitempty"`
	ClientConfig string   `json:"clientConfig,omitempty"`
	Error        string   `json:"error,omitempty"`
}

// ParsePortalInfo 解析 `easytier-cli --output json vpn-portal` 的输出。
// 内核字段为 snake_case；状态枚举兼容字符串（如 VPN_PORTAL_CLIENT_STATE_ONLINE）
// 与数字（1=offline 2=connecting 3=online 4=error）。
func ParsePortalInfo(raw []byte) (PortalInfo, error) {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" {
		return PortalInfo{}, fmt.Errorf("WireGuard 门户查询返回为空")
	}
	var obj map[string]any
	dec := json.NewDecoder(strings.NewReader(trimmed))
	dec.UseNumber()
	if err := dec.Decode(&obj); err != nil {
		return PortalInfo{}, fmt.Errorf("WireGuard 门户数据解析失败：%v", err)
	}
	info := PortalInfo{Enabled: true, Clients: []PortalClient{}}
	info.Listener = firstString(obj, "listener")

	if arr, ok := obj["clients"].([]any); ok {
		for _, item := range arr {
			cm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			info.Clients = append(info.Clients, parsePortalClient(cm))
		}
	}
	return info, nil
}

func parsePortalClient(cm map[string]any) PortalClient {
	c := PortalClient{
		Name:         firstString(cm, "name"),
		VirtualIP:    firstString(cm, "virtual_ip", "virtualIp"),
		Groups:       stringSliceFrom(cm["groups"]),
		State:        normalizePortalState(cm["state"]),
		PeerID:       scalarString(cm["peer_id"]),
		Endpoint:     firstString(cm, "endpoint"),
		TunnelIP:     firstString(cm, "tunnel_ip", "tunnelIp"),
		ClientConfig: firstString(cm, "client_config", "clientConfig"),
		Error:        firstString(cm, "error"),
	}
	if c.State == "" {
		c.State = "unknown"
	}
	return c
}

// normalizePortalState 把内核状态枚举归一为 online/offline/connecting/error/unknown。
func normalizePortalState(v any) string {
	switch val := v.(type) {
	case string:
		up := strings.ToUpper(val)
		switch {
		case strings.Contains(up, "ONLINE"):
			return "online"
		case strings.Contains(up, "CONNECTING"):
			return "connecting"
		case strings.Contains(up, "OFFLINE"):
			return "offline"
		case strings.Contains(up, "ERROR"):
			return "error"
		}
		return "unknown"
	case json.Number:
		return portalStateFromInt(string(val))
	case float64:
		return portalStateFromInt(fmt.Sprintf("%.0f", val))
	case int:
		return portalStateFromInt(fmt.Sprintf("%d", val))
	case nil:
		return "unknown"
	default:
		return normalizePortalState(fmt.Sprint(v))
	}
}

func portalStateFromInt(s string) string {
	switch s {
	case "3":
		return "online"
	case "2":
		return "connecting"
	case "1":
		return "offline"
	case "4":
		return "error"
	default:
		return "unknown"
	}
}

func firstString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if v, ok := m[k]; ok && v != nil {
			if s, ok := v.(string); ok && s != "" {
				return s
			}
		}
	}
	return ""
}

func scalarString(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case json.Number:
		return val.String()
	case float64:
		return fmt.Sprintf("%.0f", val)
	default:
		return fmt.Sprint(val)
	}
}

func stringSliceFrom(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok && s != "" {
			out = append(out, s)
		}
	}
	return out
}

var endpointLinePattern = regexp.MustCompile(`(?m)^\s*Endpoint\s*=.*$`)
var allowedIPsLinePattern = regexp.MustCompile(`(?m)^\s*AllowedIPs\s*=.*$`)

// RewriteEndpoint 把内核导出的客户端配置里的 Endpoint 行替换为用户可达的地址。
// 保留其余内容（内核生成的 PrivateKey/Address/PublicKey/AllowedIPs）原样不动。
func RewriteEndpoint(clientConfig, endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return clientConfig
	}
	line := "Endpoint = " + endpoint
	if endpointLinePattern.MatchString(clientConfig) {
		rewritten := endpointLinePattern.ReplaceAllString(clientConfig, line)
		if !strings.HasSuffix(rewritten, "\n") {
			rewritten += "\n"
		}
		return rewritten
	}
	// 理论上内核总会输出 Endpoint；若缺失则追加到末尾。
	if !strings.HasSuffix(clientConfig, "\n") {
		clientConfig += "\n"
	}
	return clientConfig + line + "\n"
}

// NetworkCIDRFromAddr 把节点地址（如 "10.10.100.1/24"）规范化成虚拟网段（"10.10.100.0/24"）。
// 仅处理 IPv4 CIDR；缺少掩码、非法值或 IPv6 返回空字符串。
func NetworkCIDRFromAddr(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	ip, ipnet, err := net.ParseCIDR(addr)
	if err != nil || ip == nil || ipnet == nil || ip.To4() == nil {
		return ""
	}
	return ipnet.String()
}

// EnsureAllowedIPs 在客户端配置的 AllowedIPs 中追加缺失网段（如 EasyTier 虚拟网段）。
// 内核默认只写入门户网段与代理网段，若不加虚拟网段，手机不会把发往虚拟网络的流量送进隧道。
// 已有网段保持顺序并去重；缺少 AllowedIPs 行时追加到文件末尾；其余内容原样保留。
func EnsureAllowedIPs(clientConfig string, cidrs []string) string {
	wanted := make([]string, 0, len(cidrs))
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if _, _, err := net.ParseCIDR(c); err != nil {
			continue
		}
		wanted = append(wanted, c)
	}
	if len(wanted) == 0 {
		return clientConfig
	}
	if line := allowedIPsLinePattern.FindString(clientConfig); line != "" {
		trimmed := strings.TrimSpace(line)
		eq := strings.Index(trimmed, "=")
		if eq >= 0 {
			seen := map[string]struct{}{}
			existing := make([]string, 0)
			for _, part := range strings.Split(trimmed[eq+1:], ",") {
				p := strings.TrimSpace(part)
				if p == "" {
					continue
				}
				if _, ok := seen[p]; ok {
					continue
				}
				seen[p] = struct{}{}
				existing = append(existing, p)
			}
			changed := false
			for _, c := range wanted {
				if _, ok := seen[c]; ok {
					continue
				}
				seen[c] = struct{}{}
				existing = append(existing, c)
				changed = true
			}
			if !changed {
				return clientConfig
			}
			out := allowedIPsLinePattern.ReplaceAllString(clientConfig, "AllowedIPs = "+strings.Join(existing, ", "))
			if !strings.HasSuffix(out, "\n") {
				out += "\n"
			}
			return out
		}
	}
	// 没有 AllowedIPs 行时追加到末尾（客户端配置末尾位于 [Peer] 段内）
	out := clientConfig
	if !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out + "AllowedIPs = " + strings.Join(wanted, ", ") + "\n"
}

// DefaultEndpoint 计算默认的客户端连接地址：节点公网 IP + 门户监听端口。
// 任一部分不可用时返回空字符串，由前端提示用户手动填写。
func DefaultEndpoint(publicIP, wgListen string) string {
	port := portOfHostPort(wgListen)
	if port == "" {
		return ""
	}
	host := strings.TrimSpace(publicIP)
	if host == "" || host == "-" {
		return ""
	}
	// 如果公网 IP 字段本身带端口（如 "1.2.3.4:51820"），先取出主机部分。
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if host == "" {
		return ""
	}
	return net.JoinHostPort(host, port)
}

// portOfHostPort 从 host:port 中取出端口字符串；解析失败返回空。
func portOfHostPort(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	// 兼容 "wg://0.0.0.0:11013" 形式。
	if i := strings.Index(s, "://"); i >= 0 {
		s = s[i+3:]
	}
	if j := strings.IndexAny(s, "/?#"); j >= 0 {
		s = s[:j]
	}
	_, port, err := net.SplitHostPort(s)
	if err != nil {
		return ""
	}
	return port
}

// PublicIPFromNode 从 `easytier-cli node` 返回的对象里尽量提取公网 IP。
// 真实输出里 stun_info.public_ip 是字符串数组（可能同时含 IPv4 与 IPv6），
// 优先选择 IPv4（更适合端口映射/DDNS 场景），否则取第一个可用地址。
func PublicIPFromNode(node map[string]any) string {
	if node == nil {
		return ""
	}
	candidates := []any{node["public_ip"], node["publicIp"]}
	if stun := asMap(node["stun_info"]); stun != nil {
		candidates = append(candidates, stun["public_ip"], stun["publicIp"], stun["public_ipv4"])
	}
	if stun := asMap(node["stunInfo"]); stun != nil {
		candidates = append(candidates, stun["public_ip"], stun["publicIp"], stun["public_ipv4"])
	}
	for _, c := range candidates {
		if v := pickIPCandidate(c); v != "" {
			return v
		}
	}
	return ""
}

// PublicIPsFromNode 从节点信息中分别提取第一个可用的公网 IPv4 与 IPv6 地址。
// 真实内核的 stun_info.public_ip 是数组，可能同时含 IPv4 与 IPv6（顺序不固定）；
// 这里兼容字符串、数组、带方括号写法，并过滤私有/回环/链路本地/ULA 地址。
func PublicIPsFromNode(node map[string]any) (ipv4, ipv6 string) {
	if node == nil {
		return "", ""
	}
	candidates := []any{node["public_ip"], node["publicIp"]}
	if stun := asMap(node["stun_info"]); stun != nil {
		candidates = append(candidates, stun["public_ip"], stun["publicIp"], stun["public_ipv4"], stun["public_ipv6"])
	}
	if stun := asMap(node["stunInfo"]); stun != nil {
		candidates = append(candidates, stun["public_ip"], stun["publicIp"], stun["public_ipv4"], stun["public_ipv6"])
	}
	for _, c := range candidates {
		for _, raw := range stringCandidates(c) {
			host := strings.Trim(strings.TrimSpace(raw), "[]")
			ip := net.ParseIP(host)
			if ip == nil || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
				continue
			}
			if ip4 := ip.To4(); ip4 != nil {
				if ipv4 == "" {
					ipv4 = ip4.String()
				}
				continue
			}
			if ipv6 == "" {
				ipv6 = ip.String()
			}
		}
	}
	return ipv4, ipv6
}

// stringCandidates 把字符串或数组展开为非空字符串列表（递归处理任意嵌套数组）。
func stringCandidates(v any) []string {
	switch val := v.(type) {
	case string:
		t := strings.TrimSpace(val)
		if t == "" || t == "-" || t == "unknown" {
			return nil
		}
		return []string{t}
	case []string:
		return val
	case []any:
		out := make([]string, 0, len(val))
		for _, item := range val {
			out = append(out, stringCandidates(item)...)
		}
		return out
	default:
		return nil
	}
}

// WireGuardAutoEndpoint 推导 WireGuard 客户端默认 Endpoint：
// 优先公网 IPv6（IPv4 非公网、只有 IPv6 可入站的宽带可直接用），没有 IPv6 时回退公网 IPv4。
// 地址不可用或监听端口非法时返回空字符串，由前端提示用户手动填写。
func WireGuardAutoEndpoint(node map[string]any, listen string) string {
	ipv4, ipv6 := PublicIPsFromNode(node)
	host := ipv6
	if host == "" {
		host = ipv4
	}
	if host == "" {
		return ""
	}
	return DefaultEndpoint(host, listen)
}

// pickIPCandidate 从字符串/数组里挑出一个公网 IP（优先 IPv4）。
func pickIPCandidate(v any) string {
	switch val := v.(type) {
	case string:
		t := strings.TrimSpace(val)
		if t == "" || t == "-" || t == "unknown" {
			return ""
		}
		return t
	case []string:
		items := make([]any, len(val))
		for i, s := range val {
			items[i] = s
		}
		return pickIPCandidate(items)
	case []any:
		var fallback string
		for _, item := range val {
			s := pickIPCandidate(item)
			if s == "" {
				continue
			}
			host := strings.Trim(s, "[]")
			if ip := net.ParseIP(host); ip != nil {
				if ip.To4() != nil {
					return s
				}
				if fallback == "" {
					fallback = s
				}
			} else if fallback == "" {
				fallback = s
			}
		}
		return fallback
	default:
		return ""
	}
}
