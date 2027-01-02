// Package easytier 封装本应用与 EasyTier 内核/CLI 的交互：
// 配置模型与 TOML 双向映射、字段校验、运行态进程管理、CLI 查询与 WireGuard 门户数据。
package easytier

import (
	"fmt"
	"net"
	"regexp"
	"strings"
)

// 配置名规则：字母数字开头，允许 . _ -，最长 64 个字符。
// 只允许 ASCII，避免文件名可移植性问题；同时拒绝路径穿越。
var configNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)

// FormConfig 是配置的可视化表单模型。它与 TOML 文件互为映射，
// 表单未覆盖的字段（acl、port_forward 等）在保存时原样保留在 TOML 中。
type FormConfig struct {
	Name          string        `json:"name"`
	NetworkName   string        `json:"networkName"`
	NetworkSecret string        `json:"networkSecret"`
	Hostname      string        `json:"hostname"`
	DHCP          bool          `json:"dhcp"`
	DHCPCIDR      string        `json:"dhcpCidr"` // 自定义 DHCP 网段（可选，如 10.126.126.0/24）
	IPv4          string        `json:"ipv4"`
	IPv6          string        `json:"ipv6"`
	DHCPv6        bool          `json:"dhcpv6"`
	DHCPv6CIDR    string        `json:"dhcpv6Cidr"`
	Peers         []string      `json:"peers"`
	Listeners     []string      `json:"listeners"`
	ProxyNetworks []string      `json:"proxyNetworks"`
	PortForwards  []PortForward `json:"portForwards"`
	Flags         FlagsForm     `json:"flags"`
	WG            WGForm        `json:"wg"`
	// CredentialMode 是只读标记：底稿为凭证接入（network_secret 为空且 secure_mode 启用私钥）时为 true。
	// 不参与表单 JSON 与 TOML 读写，仅用于启动/表单校验时识别凭证接入，避免误报“必须填写网络密钥”。
	CredentialMode bool `json:"-"`
	// SecureModeDisabled 是只读标记：底稿显式写了 [secure_mode] 但未启用时为 true。
	// DERP 中继要求安全模式处于启用状态，用于提前给出中文提示。
	SecureModeDisabled bool `json:"-"`
}

// PortForward 是一条端口转发规则：把本机 bind 地址的 TCP/UDP 流量转发到虚拟网内的 dst 地址。
// 对应 TOML 的 [[port_forward]]（proto / bind_addr / dst_addr），内核启动时生效，修改需重启网络。
type PortForward struct {
	Proto    string `json:"proto"`
	BindAddr string `json:"bindAddr"`
	DstAddr  string `json:"dstAddr"`
	Comment  string `json:"comment"` // 备注，仅用于说明规则用途，不影响转发行为
}

// FlagsForm 是 TOML [flags] 的表单模型，只暴露常用开关；未建模的 flags 会原样保留在 TOML 中。
// 默认值原则：正向优化开关默认启用（延迟优先、多线程、私有模式、加密、IPv6、绑定网卡、KCP/QUIC 代理、UDP FEC），
// 限制/禁用类开关默认关闭，方便新手开箱即用。
type FlagsForm struct {
	// 常用开关
	LatencyFirst     bool `json:"latencyFirst"`
	MultiThread      bool `json:"multiThread"`
	PrivateMode      bool `json:"privateMode"`
	EnableEncryption bool `json:"enableEncryption"`
	NoTun            bool `json:"noTun"`
	AcceptDNS        bool `json:"acceptDns"`
	// 网络与 P2P
	EnableIPv6             bool `json:"enableIpv6"`
	BindDevice             bool `json:"bindDevice"`
	DisableP2P             bool `json:"disableP2p"`
	P2POnly                bool `json:"p2pOnly"`
	LazyP2P                bool `json:"lazyP2p"`
	NeedP2P                bool `json:"needP2p"`
	DisableUPNP            bool `json:"disableUpnp"`
	DisableTCPHolePunching bool `json:"disableTcpHolePunching"`
	DisableUDPHolePunching bool `json:"disableUdpHolePunching"`
	DisableSymHolePunching bool `json:"disableSymHolePunching"`
	// 中继与出口
	EnableExitNode bool `json:"enableExitNode"`
	// 代理与加速
	EnableKCPProxy  bool `json:"enableKcpProxy"`
	EnableQUICProxy bool `json:"enableQuicProxy"`
	EnableUDPFEC    bool `json:"enableUdpFec"`
}

// WGForm 对应 TOML 的 [vpn_portal_config]（EasyTier v2.7 新结构）。
type WGForm struct {
	Enabled    bool       `json:"enabled"`
	Listen     string     `json:"listen"`
	PrivateKey string     `json:"privateKey"`
	Clients    []WGClient `json:"clients"`
	// Legacy 为 true 表示原 TOML 使用了旧版 client_cidr 结构（v2.7 内核拒绝启动）。
	// 该字段只用于提示与校验，不写入 TOML。
	Legacy bool `json:"legacy,omitempty"`
}

// WGClient 是 WireGuard 门户客户端。
type WGClient struct {
	Name      string   `json:"name"`
	VirtualIP string   `json:"virtualIp"`
	Groups    []string `json:"groups,omitempty"`
}

// DefaultFormConfig 返回新建配置时的默认值。
func DefaultFormConfig(hostname string) FormConfig {
	return FormConfig{
		Hostname:  hostname,
		DHCP:      true,
		Listeners: []string{"tcp://0.0.0.0:11010", "udp://0.0.0.0:11010"},
		Flags: FlagsForm{
			LatencyFirst:     true,
			MultiThread:      true,
			PrivateMode:      true,
			EnableEncryption: true,
			EnableIPv6:       true,
			BindDevice:       true,
			EnableKCPProxy:   true,
			EnableQUICProxy:  true,
			EnableUDPFEC:     true,
		},
		WG: WGForm{
			Listen: "0.0.0.0:11013",
		},
	}
}

// ValidateConfigName 校验配置名；空名不允许。
func ValidateConfigName(name string) error {
	if !configNamePattern.MatchString(name) {
		return fmt.Errorf("配置名不合法：需以字母或数字开头，仅允许字母数字及 . _ -，最长 64 个字符")
	}
	// 额外拒绝纯 "." 或含 ".." 的路径穿越形态（正则本身不允许首字符为点，这里做双保险）。
	if strings.Contains(name, "..") {
		return fmt.Errorf("配置名不能包含连续的 ..")
	}
	return nil
}

// Normalize 清理表单中的前后空白，去掉空字符串列表项，保证保存结果干净。
func (f *FormConfig) Normalize() {
	f.Name = strings.TrimSpace(f.Name)
	f.NetworkName = strings.TrimSpace(f.NetworkName)
	f.NetworkSecret = strings.TrimSpace(f.NetworkSecret)
	f.Hostname = strings.TrimSpace(f.Hostname)
	f.IPv4 = strings.TrimSpace(f.IPv4)
	f.WG.Listen = strings.TrimSpace(f.WG.Listen)
	f.WG.PrivateKey = strings.TrimSpace(f.WG.PrivateKey)
	f.Peers = trimList(f.Peers)
	// 对端节点兼容旧写法：无协议前缀的 host:port 补成 tcp://，避免把内核拒绝的裸地址写入 TOML。
	for i, p := range f.Peers {
		if !strings.Contains(p, "://") && strings.Contains(p, ":") {
			f.Peers[i] = "tcp://" + p
		}
	}
	// 监听地址：裸端口（如 11010）按官方端口偏移展开为多协议 URL（TOML 只接受 URL 或 proto:port）。
	listeners := make([]string, 0, len(f.Listeners)*2)
	for _, l := range trimList(f.Listeners) {
		if isDigits(l) {
			if p := atoiSafe(l); p >= 1 && p <= 65535 {
				listeners = append(listeners, ExpandBarePortListener(p)...)
				continue
			}
		}
		listeners = append(listeners, l)
	}
	f.Listeners = listeners
	f.ProxyNetworks = trimList(f.ProxyNetworks)
	forwards := make([]PortForward, 0, len(f.PortForwards))
	for _, pf := range f.PortForwards {
		pf.Proto = strings.TrimSpace(pf.Proto)
		pf.BindAddr = strings.TrimSpace(pf.BindAddr)
		pf.DstAddr = strings.TrimSpace(pf.DstAddr)
		pf.Comment = strings.TrimSpace(pf.Comment)
		// 整行留空的规则视为未填写，直接丢弃。
		if pf.Proto == "" && pf.BindAddr == "" && pf.DstAddr == "" {
			continue
		}
		forwards = append(forwards, pf)
	}
	f.PortForwards = forwards
	clients := make([]WGClient, 0, len(f.WG.Clients))
	for _, c := range f.WG.Clients {
		c.Name = strings.TrimSpace(c.Name)
		c.VirtualIP = strings.TrimSpace(c.VirtualIP)
		// 兼容内核接受的裸 IPv4 写法：补成 /32，保证回程路由推导可用。
		if c.VirtualIP != "" && !strings.Contains(c.VirtualIP, "/") {
			if ip := net.ParseIP(c.VirtualIP); ip != nil && ip.To4() != nil {
				c.VirtualIP += "/32"
			}
		}
		c.Groups = trimList(c.Groups)
		// 整行留空的客户端视为未填写，直接丢弃。
		if c.Name == "" && c.VirtualIP == "" {
			continue
		}
		clients = append(clients, c)
	}
	f.WG.Clients = clients
	f.DHCPCIDR = strings.TrimSpace(f.DHCPCIDR)
	f.IPv6 = strings.TrimSpace(f.IPv6)
	f.DHCPv6CIDR = strings.TrimSpace(f.DHCPv6CIDR)
}

func trimList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, s := range in {
		if v := strings.TrimSpace(s); v != "" {
			out = append(out, v)
		}
	}
	return out
}

// ValidateForm 校验表单字段。forStart 为 true 时执行启动前的必填校验；
// 保存草稿时允许暂缺网络名等，只拦截明确的格式错误。
func ValidateForm(f FormConfig, forStart bool) error {
	if f.Name != "" {
		if err := ValidateConfigName(f.Name); err != nil {
			return err
		}
	}
	// 先校验 WireGuard 门户：旧版 client_cidr 结构要在其它必填检查之前给出明确提示。
	if err := ValidateWG(f, forStart); err != nil {
		return err
	}
	if forStart {
		if f.NetworkName == "" {
			return fmt.Errorf("网络名称不能为空")
		}
		if !f.DHCP && f.IPv4 == "" {
			return fmt.Errorf("未启用自动分配 IP 时，必须填写虚拟 IPv4 网段（如 10.126.126.1/24）")
		}
	}
	if f.IPv4 != "" {
		if err := validateIPv4Node(f.IPv4); err != nil {
			return fmt.Errorf("虚拟 IPv4 格式不正确：%v", err)
		}
	}
	for _, p := range f.Peers {
		if err := validatePeerURI(p); err != nil {
			return fmt.Errorf("对端节点 %q 格式不正确：%v", p, err)
		}
	}
	for _, l := range f.Listeners {
		if err := validateListenerURI(l); err != nil {
			return fmt.Errorf("监听地址 %q 格式不正确：%v", l, err)
		}
	}
	for _, p := range f.ProxyNetworks {
		if err := validateProxyNetwork(p); err != nil {
			return fmt.Errorf("子网代理 %q 格式不正确：%v", p, err)
		}
	}
	if err := validatePortForwards(f.PortForwards); err != nil {
		return err
	}
	if err := validateExtendedForm(f); err != nil {
		return err
	}
	if err := validateDerpRules(f, forStart); err != nil {
		return err
	}
	return nil
}

// validateIPv4Node 校验本机虚拟 IPv4：内核接受裸地址（按 /24 处理）或带前缀的网段，前缀 1-32。
func validateIPv4Node(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("不能为空")
	}
	if !strings.Contains(s, "/") {
		ip := net.ParseIP(s)
		if ip == nil || ip.To4() == nil {
			return fmt.Errorf("需为 IPv4 地址或带前缀的网段（如 10.126.126.1/24）")
		}
		return nil
	}
	ip, ipnet, err := net.ParseCIDR(s)
	if err != nil {
		return fmt.Errorf("不是合法的 IPv4 网段")
	}
	if ip.To4() == nil {
		return fmt.Errorf("仅支持 IPv4 网段")
	}
	ones, bits := ipnet.Mask.Size()
	if bits != 32 || ones < 1 || ones > 32 {
		return fmt.Errorf("前缀长度不合法")
	}
	return nil
}

// validateIPv4CIDR 校验网段（子网代理、手动路由）：需为 IPv4 网段地址（主机位为 0），前缀 0-32。
func validateIPv4CIDR(s string) error {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "/") {
		return fmt.Errorf("缺少前缀长度（例如 192.168.1.0/24）")
	}
	ip, ipnet, err := net.ParseCIDR(s)
	if err != nil {
		return fmt.Errorf("不是合法的 IPv4 网段")
	}
	if ip.To4() == nil {
		return fmt.Errorf("仅支持 IPv4 网段")
	}
	_, bits := ipnet.Mask.Size()
	if bits != 32 {
		return fmt.Errorf("前缀长度不合法")
	}
	// 内核要求 CIDR 主机位为 0（如 192.168.1.0/24），否则会报 host part of address was not zero。
	if !ip.Equal(ipnet.IP) {
		return fmt.Errorf("需为网段地址（主机位为 0，如 192.168.1.0/24）")
	}
	return nil
}

// validateDHCPv4CIDR 校验 DHCP 自定义 IPv4 网段，规则对齐内核：需为网段地址且前缀长度 0-30（/31、/32 不支持）。
func validateDHCPv4CIDR(s string) error {
	if err := validateIPv4CIDR(s); err != nil {
		return err
	}
	_, ipnet, err := net.ParseCIDR(strings.TrimSpace(s))
	if err != nil {
		return fmt.Errorf("不是合法的 IPv4 网段")
	}
	ones, bits := ipnet.Mask.Size()
	if bits != 32 || ones > 30 {
		return fmt.Errorf("前缀长度不能超过 /30（需保留可用主机地址，/31 与 /32 不支持）")
	}
	return nil
}

// portRule 描述某种协议 URL 是否允许/必须带端口。
type portRule int

const (
	portRequired  portRule = iota // 必须带端口（tcp/udp/ws/wss/wg/quic/faketcp）
	portOptional                  // 端口可省略（http/https/derp/ring）
	portForbidden                 // 不允许带端口（txt/srv 发现地址）
)

// schemeMeta 汇总 EasyTier v2.7.2 支持的 URL 协议前缀及用途。
// 对齐官方源码 TunnelScheme/IpScheme 与官方 GUI 的 PEER_PROTOCOLS：
//   - 隧道协议：tcp/udp/ws/wss/wg/quic/faketcp，监听与对端均可用；
//   - 发现地址：http/https（从 HTTP 响应/重定向解析）、txt（DNS TXT）、srv（DNS SRV）、
//     derp（DERP 中继），仅用于对端节点；
//   - 本机协议：ring（进程内）、unix（Unix Socket）。
type schemeMeta struct {
	peer     bool     // 可作为对端节点（含发现地址）
	listener bool     // 可作为监听地址
	portRule portRule // 端口写法要求
}

const (
	peerSchemesText     = "tcp/udp/ws/wss/wg/quic/faketcp/derp/http/https/txt/srv/ring/unix"
	listenerSchemesText = "tcp/udp/ws/wss/wg/quic/faketcp/ring/unix"
)

var schemeMetas = map[string]schemeMeta{
	"tcp":     {peer: true, listener: true, portRule: portRequired},
	"udp":     {peer: true, listener: true, portRule: portRequired},
	"ws":      {peer: true, listener: true, portRule: portRequired},
	"wss":     {peer: true, listener: true, portRule: portRequired},
	"wg":      {peer: true, listener: true, portRule: portRequired},
	"quic":    {peer: true, listener: true, portRule: portRequired},
	"faketcp": {peer: true, listener: true, portRule: portRequired},
	"ring":    {peer: true, listener: true, portRule: portOptional},
	"unix":    {peer: true, listener: true, portRule: portForbidden},
	"derp":    {peer: true, portRule: portOptional},
	"http":    {peer: true, portRule: portOptional},
	"https":   {peer: true, portRule: portOptional},
	"txt":     {peer: true, portRule: portForbidden},
	"srv":     {peer: true, portRule: portForbidden},
}

// splitScheme 把 "scheme://rest" 拆成小写协议名与剩余部分；无协议前缀时 ok=false。
func splitScheme(s string) (scheme, rest string, ok bool) {
	i := strings.Index(s, "://")
	if i < 0 {
		return "", s, false
	}
	return strings.ToLower(s[:i]), s[i+3:], true
}

// validatePeerURI 校验对端节点地址：支持全部连接/发现协议，以及兼容旧版的 host:port 写法。
func validatePeerURI(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("不能为空")
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return fmt.Errorf("不能包含空白字符")
	}
	scheme, rest, ok := splitScheme(s)
	if !ok {
		// 兼容历史写法：未写协议前缀时按 host:port 校验。
		return validateHostPort(s)
	}
	meta, known := schemeMetas[scheme]
	if !known || !meta.peer {
		return fmt.Errorf("不支持的协议 %q（支持 %s）", scheme, peerSchemesText)
	}
	return validatePeerByScheme(scheme, rest, meta)
}

// validatePeerByScheme 按协议类型校验对端地址的剩余部分。
func validatePeerByScheme(scheme, rest string, meta schemeMeta) error {
	switch scheme {
	case "unix":
		return validateUnixAddr(rest)
	case "ring":
		if strings.TrimSpace(rest) == "" {
			return fmt.Errorf("缺少 ring 实例名（如 ring://local）")
		}
		return nil
	case "txt", "srv":
		return validateDiscoveryAddr(scheme, rest)
	default:
		// 隧道协议、derp、http/https：主机 + 按规则的端口，允许带路径/查询参数。
		return validateHostPortRule(rest, meta.portRule)
	}
}

// validateDiscoveryAddr 校验 txt/srv 发现地址：只填域名，不需要端口和路径。
func validateDiscoveryAddr(scheme, rest string) error {
	rest = strings.TrimSuffix(strings.TrimSpace(rest), "/")
	if rest == "" {
		return fmt.Errorf("缺少域名（例如 %s://example.com）", scheme)
	}
	if strings.ContainsAny(rest, "/?#") {
		return fmt.Errorf("发现地址只填写域名，不要包含路径或参数（例如 %s://example.com）", scheme)
	}
	if strings.Contains(rest, ":") {
		return fmt.Errorf("发现地址不需要填写端口（例如 %s://example.com）", scheme)
	}
	return validateHost(rest)
}

// validateUnixAddr 校验 Unix Socket 地址：unix:///绝对路径。
func validateUnixAddr(rest string) error {
	rest = strings.TrimSpace(rest)
	if !strings.HasPrefix(rest, "/") || len(rest) < 2 {
		return fmt.Errorf("unix:// 后应为绝对路径，如 unix:///tmp/easytier.sock")
	}
	return nil
}

// validateListenerURI 校验监听地址：支持纯端口、proto:port、host:port 与监听协议 URL。
func validateListenerURI(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("不能为空")
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return fmt.Errorf("不能包含空白字符")
	}
	// 允许纯端口数字（EasyTier 支持 "11010" 写法，会展开为多协议监听）。
	if isDigits(s) {
		p := atoiSafe(s)
		if p < 1 || p > 65535 {
			return fmt.Errorf("端口需在 1-65535 之间")
		}
		return nil
	}
	scheme, rest, ok := splitScheme(s)
	if !ok {
		// proto:port 简写（如 wg:11011）：协议必须支持监听，端口需合法。
		// 注意 0.0.0.0:11010 这类 host:port 不是合法写法（内核按 URL 解析会报错），前缀含点/方括号时不做简写处理。
		if i := strings.Index(s, ":"); i > 0 && isDigits(s[i+1:]) && !strings.ContainsAny(s[:i], ".[]") {
			p := strings.ToLower(s[:i])
			meta, known := schemeMetas[p]
			if !known || !meta.listener {
				return fmt.Errorf("监听地址不支持 %q 协议（支持 %s）", p, listenerSchemesText)
			}
			return validatePort(s[i+1:])
		}
		return fmt.Errorf("应为 协议://主机:端口（如 tcp://0.0.0.0:11010）、协议:端口（如 wg:11011）或端口号")
	}
	meta, known := schemeMetas[scheme]
	if !known {
		return fmt.Errorf("不支持的协议 %q（监听支持 %s）", scheme, listenerSchemesText)
	}
	if !meta.listener {
		return fmt.Errorf("监听地址不支持 %q 协议（该协议仅用于对端连接或发现地址）", scheme)
	}
	if scheme == "unix" {
		return validateUnixAddr(rest)
	}
	if scheme == "ring" {
		if strings.TrimSpace(rest) == "" {
			return fmt.Errorf("缺少 ring 实例名（如 ring://local）")
		}
		return nil
	}
	return validateHostPortRule(rest, meta.portRule)
}

// validateProxyNetwork 支持 "cidr" 或 "cidr->mapped_cidr"。
func validateProxyNetwork(s string) error {
	parts := strings.Split(s, "->")
	if len(parts) > 2 {
		return fmt.Errorf("映射写法应为 源网段->目标网段")
	}
	if err := validateIPv4CIDR(strings.TrimSpace(parts[0])); err != nil {
		return err
	}
	if len(parts) == 2 {
		if err := validateIPv4CIDR(strings.TrimSpace(parts[1])); err != nil {
			return fmt.Errorf("映射目标网段不合法：%v", err)
		}
	}
	return nil
}

// validateHostPortRule 校验主机与端口，端口必填/可选由 rule 决定；允许附带路径与查询参数。
func validateHostPortRule(raw string, rule portRule) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return fmt.Errorf("缺少地址")
	}
	authority := raw
	if j := strings.IndexAny(authority, "/?#"); j >= 0 {
		authority = authority[:j]
	}
	if authority == "" {
		return fmt.Errorf("缺少主机地址")
	}
	// 无端口的 IPv6 字面量，如 [::1]。
	if strings.HasPrefix(authority, "[") && strings.HasSuffix(authority, "]") {
		if rule == portRequired {
			return fmt.Errorf("应为 主机:端口 形式（如 0.0.0.0:11013）")
		}
		return validateHost(authority)
	}
	if !strings.Contains(authority, ":") {
		if rule == portRequired {
			return fmt.Errorf("应为 主机:端口 形式（如 0.0.0.0:11013）")
		}
		return validateHost(authority)
	}
	host, portStr, err := net.SplitHostPort(authority)
	if err != nil {
		return fmt.Errorf("应为 主机:端口 形式（如 0.0.0.0:11013）")
	}
	if rule == portForbidden {
		return fmt.Errorf("不需要填写端口")
	}
	if err := validateHost(host); err != nil {
		return err
	}
	return validatePort(portStr)
}

// validateHostPort 校验 host:port（支持 [IPv6]:port、域名、IPv4）。
func validateHostPort(s string) error {
	return validateHostPortRule(s, portRequired)
}

// validateIPHostPort 校验 IP:端口（如 0.0.0.0:11013、[::]:11013）。
// 内核的 SocketAddr 字段（端口转发 bind/dst、WireGuard 监听）不接受域名。
func validateIPHostPort(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("不能为空")
	}
	if strings.ContainsAny(s, " \t\r\n/") {
		return fmt.Errorf("不能包含空白或路径")
	}
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		return fmt.Errorf("应为 IP:端口（如 0.0.0.0:11013）")
	}
	if net.ParseIP(host) == nil {
		return fmt.Errorf("主机需为 IP 地址（不支持域名，如 0.0.0.0 或 ::）")
	}
	return validatePort(portStr)
}

// validateHost 校验主机部分非空且不含空白、路径、@ 等非法字符。
func validateHost(host string) error {
	host = strings.Trim(host, "[]")
	if host == "" {
		return fmt.Errorf("主机不能为空")
	}
	if strings.ContainsAny(host, " /\\@'\"<>") {
		return fmt.Errorf("主机包含非法字符")
	}
	return nil
}

func validatePort(portStr string) error {
	if !isDigits(portStr) {
		return fmt.Errorf("端口需为数字")
	}
	p := atoiSafe(portStr)
	if p < 1 || p > 65535 {
		return fmt.Errorf("端口需在 1-65535 之间")
	}
	return nil
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func atoiSafe(s string) int {
	n := 0
	for _, r := range s {
		n = n*10 + int(r-'0')
		if n > 1<<30 {
			return 0
		}
	}
	return n
}

// ValidateEndpoint 校验客户端连接地址（公网 IP/域名:端口）。
func ValidateEndpoint(s string) error {
	if s == "" {
		return fmt.Errorf("连接地址不能为空")
	}
	if strings.ContainsAny(s, " \t\r\n/\\") {
		return fmt.Errorf("连接地址格式不正确")
	}
	host, portStr, err := net.SplitHostPort(s)
	if err != nil {
		return fmt.Errorf("连接地址应为 主机:端口（如 mynas.example.com:11013 或 203.0.113.10:11013）")
	}
	if host == "" {
		return fmt.Errorf("主机不能为空")
	}
	if strings.ContainsAny(host, "#?@'\"<>") {
		return fmt.Errorf("主机包含非法字符")
	}
	return validatePort(portStr)
}
