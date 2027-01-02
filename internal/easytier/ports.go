package easytier

import (
	"fmt"
	"net"
	"strconv"
	"strings"
)

// ListenerEndpoint 是从配置 listeners 中解析出的可校验监听端点。
type ListenerEndpoint struct {
	Raw     string // 原始写法，用于报错展示
	Scheme  string // 协议（tcp/udp/ws/wss/wg/quic 等）
	Network string // 实际占用的传输层："tcp" 或 "udp"
	Host    string // 监听主机（空字符串表示所有接口）
	Port    int    // 端口
}

// PortConflict 描述一个实际无法绑定的监听端口。
type PortConflict struct {
	Endpoint ListenerEndpoint
	Err      error
}

// listenerPortOffsets 是裸端口监听时各协议的端口偏移，与官方
// protocol_port_offset 保持一致：例如 11010 会展开为
// tcp/udp 11010、wg/ws 11011、wss/quic 11012、faketcp 11013。
var listenerPortOffsets = []struct {
	scheme  string
	network string
	offset  int
}{
	{scheme: "tcp", network: "tcp", offset: 0},
	{scheme: "udp", network: "udp", offset: 0},
	{scheme: "wg", network: "udp", offset: 1},
	{scheme: "ws", network: "tcp", offset: 1},
	{scheme: "quic", network: "udp", offset: 2},
	{scheme: "wss", network: "tcp", offset: 2},
	{scheme: "faketcp", network: "tcp", offset: 3},
}

// ExpandBarePortListener 把裸端口监听（如 11010）按官方端口偏移展开为显式 URL 列表。
// EasyTier 的 TOML listeners 只接受 URL（或 proto:port 简写），纯端口号仅在命令行 -l 有效，
// 因此表单/API 收到裸端口时需展开后再写入 TOML，否则内核会报 relative URL without a base。
func ExpandBarePortListener(port int) []string {
	if port < 1 || port > 65535 {
		return nil
	}
	out := make([]string, 0, len(listenerPortOffsets))
	for _, item := range listenerPortOffsets {
		p := port + item.offset
		if p > 65535 {
			continue
		}
		out = append(out, fmt.Sprintf("%s://0.0.0.0:%d", item.scheme, p))
	}
	return out
}

// ParseListenerEndpoints 把 EasyTier 监听地址解析为传输层端点列表。
//
// 支持写法：
//   - tcp/udp/ws/wss/wg/quic/faketcp 的 scheme://host:port 形式
//   - proto:port（如 wg:11011）
//   - 裸端口（如 11010）：与内核一致，按协议端口偏移展开为多种监听
//
// ring/unix 等本机协议、http/https/txt/srv/derp 等仅对端发现协议不占用网络端口，直接跳过；
// 无法识别的写法交给内核校验，不在这里报错，避免预检误拦用户的高级配置。
//
// 协议与传输层映射（与官方 protocol_transport 一致）：
// tcp/ws/wss/faketcp → TCP；udp/wg/quic → UDP。
func ParseListenerEndpoints(listeners []string) []ListenerEndpoint {
	out := make([]ListenerEndpoint, 0, len(listeners)*2)
	for _, raw := range listeners {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		// 裸端口：按协议端口偏移展开（与内核一致）。
		if isDigits(s) {
			if p, err := strconv.Atoi(s); err == nil && p >= 1 && p <= 65535 {
				for _, item := range listenerPortOffsets {
					port := p + item.offset
					if port > 65535 {
						continue
					}
					out = append(out, ListenerEndpoint{Raw: raw, Scheme: item.scheme, Network: item.network, Host: "", Port: port})
				}
			}
			continue
		}
		scheme := ""
		rest := s
		if i := strings.Index(s, "://"); i >= 0 {
			scheme = strings.ToLower(s[:i])
			rest = s[i+3:]
		} else if i := strings.Index(s, ":"); i > 0 && !strings.Contains(s[:i], ":") && isDigits(s[i+1:]) {
			// proto:port 简写，例如 wg:11011
			scheme = strings.ToLower(s[:i])
			rest = "0.0.0.0:" + s[i+1:]
		} else {
			continue
		}
		// 去掉路径/查询参数（如 ws://0.0.0.0:11011/path）
		if j := strings.IndexAny(rest, "/?#"); j >= 0 {
			rest = rest[:j]
		}
		host, portStr, err := net.SplitHostPort(rest)
		if err != nil {
			continue
		}
		port, err := strconv.Atoi(portStr)
		if err != nil || port < 1 || port > 65535 {
			continue
		}
		for _, network := range networksForScheme(scheme) {
			out = append(out, ListenerEndpoint{Raw: raw, Scheme: scheme, Network: network, Host: host, Port: port})
		}
	}
	return out
}

func networksForScheme(scheme string) []string {
	switch scheme {
	// faketcp 走原始 TCP 套接字（官方 ProtocolTransport::FakeTcp / upgrade_*_tcp），按 TCP 处理。
	case "tcp", "ws", "wss", "faketcp":
		return []string{"tcp"}
	case "udp", "wg", "quic":
		return []string{"udp"}
	default:
		// ring/unix 等本机协议、http/https/txt/srv/derp 等发现或连接协议及未知协议：
		// 不参与端口冲突检测。
		return nil
	}
}

// CheckListenerConflicts 在启动内核之前预检监听端口是否已被占用。
// 对每个端点真实尝试一次绑定（随后立即关闭），返回所有无法绑定的端点。
func CheckListenerConflicts(listeners []string) []PortConflict {
	endpoints := ParseListenerEndpoints(listeners)
	conflicts := make([]PortConflict, 0)
	for _, ep := range endpoints {
		addr := net.JoinHostPort(ep.Host, strconv.Itoa(ep.Port))
		if ep.Host == "" {
			addr = ":" + strconv.Itoa(ep.Port)
		}
		var err error
		if ep.Network == "tcp" {
			var ln net.Listener
			if ln, err = net.Listen("tcp", addr); err == nil {
				_ = ln.Close()
			}
		} else {
			var pc net.PacketConn
			if pc, err = net.ListenPacket("udp", addr); err == nil {
				_ = pc.Close()
			}
		}
		if err != nil {
			conflicts = append(conflicts, PortConflict{Endpoint: ep, Err: err})
		}
	}
	return conflicts
}

// NextFreePort 从 from 开始向后查找一个 TCP 与 UDP 同时空闲的端口（跳过 RPC 端口段）。
// 返回的端口可直接写入监听地址（tcp://0.0.0.0:port 与 udp://0.0.0.0:port）。
func NextFreePort(from int) (int, bool) {
	if from < 1 {
		from = 1
	}
	if from > 65535 {
		return 0, false
	}
	limit := from + 500
	if limit > 65535 {
		limit = 65535
	}
	for p := from; p <= limit; p++ {
		// 避开内核 RPC 管理端口段，避免与自动挑选的 rpc-portal 打架
		if p >= rpcPortStart && p <= rpcPortEnd {
			continue
		}
		if portBindable(p, "tcp") && portBindable(p, "udp") {
			return p, true
		}
	}
	return 0, false
}

// portBindable 尝试在全部接口上绑定指定端口（随后立即释放）。
func portBindable(port int, network string) bool {
	addr := ":" + strconv.Itoa(port)
	if network == "tcp" {
		ln, err := net.Listen("tcp", addr)
		if err != nil {
			return false
		}
		_ = ln.Close()
		return true
	}
	pc, err := net.ListenPacket("udp", addr)
	if err != nil {
		return false
	}
	_ = pc.Close()
	return true
}

// BuildPortConflictMessage 生成用户可读的端口冲突提示，并附带空闲端口建议。
func BuildPortConflictMessage(conflicts []PortConflict) string {
	if len(conflicts) == 0 {
		return ""
	}
	parts := make([]string, 0, len(conflicts))
	firstPort := 0
	for _, c := range conflicts {
		proto := strings.ToUpper(c.Endpoint.Network)
		parts = append(parts, fmt.Sprintf("%s（%s）", c.Endpoint.Raw, proto))
		if firstPort == 0 {
			firstPort = c.Endpoint.Port
		}
	}
	suggestion := ""
	if firstPort > 0 {
		if free, ok := NextFreePort(firstPort); ok {
			suggestion = fmt.Sprintf("（可改用空闲端口 %d）", free)
		}
	}
	return fmt.Sprintf(
		"监听端口被占用：%s。请修改配置中的“监听地址”%s，或停止占用该端口的程序后重试。",
		strings.Join(parts, "、"), suggestion)
}

// isPortInUseDetail 判断内核错误输出是否属于端口被占用（用于把英文报错转成可操作提示）。
func isPortInUseDetail(detail string) bool {
	d := strings.ToLower(detail)
	return strings.Contains(d, "address in use") ||
		strings.Contains(d, "address already in use") ||
		strings.Contains(d, "failed to listen")
}

// formatStartFailure 统一组装启动失败信息；端口冲突时给出中文可操作提示。
func formatStartFailure(prefix, detail string) string {
	if isPortInUseDetail(detail) {
		if detail != "" {
			return "监听地址被占用，请修改配置中的“监听地址”后重试，或停止占用该端口的程序。内核输出：" + detail
		}
		return "监听地址被占用，请修改配置中的“监听地址”后重试"
	}
	if detail != "" {
		return prefix + "：" + detail
	}
	return prefix
}
