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
	Name                   string        `json:"name"`
	NetworkName            string        `json:"networkName"`
	NetworkSecret          string        `json:"networkSecret"`
	CredentialSecret       string        `json:"credentialSecret"` // 临时凭证接入（写入 secure_mode.local_private_key）
	Hostname               string        `json:"hostname"`
	InstanceName           string        `json:"instanceName"`
	Netns                  string        `json:"netns"` // Linux 网络命名空间（可选）
	DHCP                   bool          `json:"dhcp"`
	DHCPCIDR               string        `json:"dhcpCidr"` // 自定义 DHCP 网段（可选，如 10.126.126.0/24）
	IPv4                   string        `json:"ipv4"`
	IPv6                   string        `json:"ipv6"`
	DHCPv6                 bool          `json:"dhcpv6"`
	DHCPv6CIDR             string        `json:"dhcpv6Cidr"`
	IPv6PublicAddrProvider bool          `json:"ipv6PublicAddrProvider"`
	IPv6PublicAddrAuto     bool          `json:"ipv6PublicAddrAuto"`
	IPv6PublicAddrPrefix   string        `json:"ipv6PublicAddrPrefix"`
	Peers                  []string      `json:"peers"`
	Listeners              []string      `json:"listeners"`
	MappedListeners        []string      `json:"mappedListeners"`
	ProxyNetworks          []string      `json:"proxyNetworks"`
	ExitNodes              []string      `json:"exitNodes"`
	Routes                 []string      `json:"routes"`
	Socks5Proxy            string        `json:"socks5Proxy"`
	PortForwards           []PortForward `json:"portForwards"`
	Flags                  FlagsForm     `json:"flags"`
	WG                     WGForm        `json:"wg"`
	Secure                 SecureForm    `json:"secure"`
	TCPWhitelist           []string      `json:"tcpWhitelist"`
	UDPWhitelist           []string      `json:"udpWhitelist"`
	StunServers            []string      `json:"stunServers"`
	TCPStunServers         []string      `json:"tcpStunServers"`
	StunServersV6          []string      `json:"stunServersV6"`
}

// PortForward 是一条端口转发规则：把本机 bind 地址的 TCP/UDP 流量转发到虚拟网内的 dst 地址。
// 对应 TOML 的 [[port_forward]]（proto / bind_addr / dst_addr），内核启动时生效，修改需重启网络。
type PortForward struct {
	Proto    string `json:"proto"`
	BindAddr string `json:"bindAddr"`
	DstAddr  string `json:"dstAddr"`
	Comment  string `json:"comment"` // 备注，仅用于说明规则用途，不影响转发行为
}

// SecureForm 对应 TOML 的 [secure_mode]（Noise 安全模式 / 凭证接入）。
type SecureForm struct {
	Enabled         bool   `json:"enabled"`
	LocalPrivateKey string `json:"localPrivateKey"`
	LocalPublicKey  string `json:"localPublicKey"`
}

// FlagsForm 是 TOML [flags] 的表单模型，字段与 EasyTier v2.7.2 的 Flags 对齐。
// 布尔字段按官方默认值初始化（enable_ipv6、bind_device 默认开启）；数值/枚举字段为空表示不写入该键。
type FlagsForm struct {
	// 常用开关
	LatencyFirst     bool `json:"latencyFirst"`
	MultiThread      bool `json:"multiThread"`
	PrivateMode      bool `json:"privateMode"`
	EnableEncryption bool `json:"enableEncryption"`
	NoTun            bool `json:"noTun"`
	AcceptDNS        bool `json:"acceptDns"`
	// 网络与 P2P
	EnableIPv6              bool `json:"enableIpv6"`
	BindDevice              bool `json:"bindDevice"`
	UseSmoltcp              bool `json:"useSmoltcp"`
	DisableP2P              bool `json:"disableP2p"`
	P2POnly                 bool `json:"p2pOnly"`
	LazyP2P                 bool `json:"lazyP2p"`
	NeedP2P                 bool `json:"needP2p"`
	DisableUPNP             bool `json:"disableUpnp"`
	DisableTCPHolePunching  bool `json:"disableTcpHolePunching"`
	DisableUDPHolePunching  bool `json:"disableUdpHolePunching"`
	DisableSymHolePunching  bool `json:"disableSymHolePunching"`
	EnableUDPBroadcastRelay bool `json:"enableUdpBroadcastRelay"`
	// 中继与出口
	EnableExitNode                bool `json:"enableExitNode"`
	DisableRelayData              bool `json:"disableRelayData"`
	RelayAllPeerRPC               bool `json:"relayAllPeerRpc"`
	PreferPeerRelay               bool `json:"preferPeerRelay"`
	EnableRelayForeignNetworkKCP  bool `json:"enableRelayForeignNetworkKcp"`
	EnableRelayForeignNetworkQUIC bool `json:"enableRelayForeignNetworkQuic"`
	ProxyForwardBySystem          bool `json:"proxyForwardBySystem"`
	// KCP / QUIC 代理与 UDP FEC
	EnableKCPProxy   bool `json:"enableKcpProxy"`
	DisableKCPInput  bool `json:"disableKcpInput"`
	DisableRelayKCP  bool `json:"disableRelayKcp"`
	EnableQUICProxy  bool `json:"enableQuicProxy"`
	DisableQUICInput bool `json:"disableQuicInput"`
	DisableRelayQUIC bool `json:"disableRelayQuic"`
	EnableUDPFEC     bool `json:"enableUdpFec"`
	EnableUDPFECKCP  bool `json:"enableUdpFecKcp"`
	EnableUDPFECQUIC bool `json:"enableUdpFecQuic"`
	// 文本 / 数值 / 枚举
	DefaultProtocol       string `json:"defaultProtocol"`
	DevName               string `json:"devName"`
	MTU                   string `json:"mtu"`
	RelayNetworkWhitelist string `json:"relayNetworkWhitelist"`
	DataCompressAlgo      string `json:"dataCompressAlgo"`
	EncryptionAlgorithm   string `json:"encryptionAlgorithm"`
	ForeignRelayBpsLimit  string `json:"foreignRelayBpsLimit"`
	MultiThreadCount      string `json:"multiThreadCount"`
	InstanceRecvBpsLimit  string `json:"instanceRecvBpsLimit"`
	SocketMark            string `json:"socketMark"`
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
			LatencyFirst:          true,
			EnableEncryption:      true,
			EnableIPv6:            true,
			BindDevice:            true,
			DefaultProtocol:       "tcp",
			RelayNetworkWhitelist: "*",
			DataCompressAlgo:      "None",
			EncryptionAlgorithm:   "aes-gcm",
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
	f.Listeners = trimList(f.Listeners)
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
		c.Groups = trimList(c.Groups)
		// 整行留空的客户端视为未填写，直接丢弃。
		if c.Name == "" && c.VirtualIP == "" {
			continue
		}
		clients = append(clients, c)
	}
	f.WG.Clients = clients
	f.CredentialSecret = strings.TrimSpace(f.CredentialSecret)
	f.InstanceName = strings.TrimSpace(f.InstanceName)
	f.Netns = strings.TrimSpace(f.Netns)
	f.DHCPCIDR = strings.TrimSpace(f.DHCPCIDR)
	f.IPv6 = strings.TrimSpace(f.IPv6)
	f.DHCPv6CIDR = strings.TrimSpace(f.DHCPv6CIDR)
	f.IPv6PublicAddrPrefix = strings.TrimSpace(f.IPv6PublicAddrPrefix)
	f.MappedListeners = trimList(f.MappedListeners)
	f.ExitNodes = trimList(f.ExitNodes)
	f.Routes = trimList(f.Routes)
	f.Socks5Proxy = normalizeSocks5Proxy(f.Socks5Proxy)
	f.TCPWhitelist = trimList(f.TCPWhitelist)
	f.UDPWhitelist = trimList(f.UDPWhitelist)
	f.StunServers = trimList(f.StunServers)
	f.TCPStunServers = trimList(f.TCPStunServers)
	f.StunServersV6 = trimList(f.StunServersV6)
	f.Secure.LocalPrivateKey = strings.TrimSpace(f.Secure.LocalPrivateKey)
	f.Secure.LocalPublicKey = strings.TrimSpace(f.Secure.LocalPublicKey)
	f.Flags.DefaultProtocol = strings.ToLower(strings.TrimSpace(f.Flags.DefaultProtocol))
	f.Flags.DevName = strings.TrimSpace(f.Flags.DevName)
	f.Flags.MTU = strings.TrimSpace(f.Flags.MTU)
	f.Flags.RelayNetworkWhitelist = strings.TrimSpace(f.Flags.RelayNetworkWhitelist)
	f.Flags.DataCompressAlgo = strings.TrimSpace(f.Flags.DataCompressAlgo)
	f.Flags.EncryptionAlgorithm = strings.TrimSpace(f.Flags.EncryptionAlgorithm)
	f.Flags.ForeignRelayBpsLimit = strings.TrimSpace(f.Flags.ForeignRelayBpsLimit)
	f.Flags.MultiThreadCount = strings.TrimSpace(f.Flags.MultiThreadCount)
	f.Flags.InstanceRecvBpsLimit = strings.TrimSpace(f.Flags.InstanceRecvBpsLimit)
	f.Flags.SocketMark = strings.TrimSpace(f.Flags.SocketMark)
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

// normalizeSocks5Proxy 把纯端口写法（如 1080）规范为 socks5://0.0.0.0:1080，
// 其余写法保持原样，交给校验逻辑检查。
func normalizeSocks5Proxy(raw string) string {
	s := strings.TrimSpace(raw)
	if s != "" && isDigits(s) {
		return "socks5://0.0.0.0:" + s
	}
	return s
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
		if err := validateIPv4CIDR(f.IPv4); err != nil {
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
	return nil
}

// validateIPv4CIDR 校验形如 10.126.126.1/24 的 IPv4 CIDR。
func validateIPv4CIDR(s string) error {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "/") {
		return fmt.Errorf("缺少前缀长度（例如 10.126.126.1/24）")
	}
	ip, ipnet, err := net.ParseCIDR(s)
	if err != nil {
		return fmt.Errorf("不是合法的 IPv4 网段")
	}
	if ip.To4() == nil {
		return fmt.Errorf("仅支持 IPv4 网段")
	}
	ones, bits := ipnet.Mask.Size()
	if bits != 32 || ones == 0 {
		return fmt.Errorf("前缀长度不合法")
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
		// proto:port 简写（如 wg:11011）：协议不支持监听时直接拦下。
		if i := strings.Index(s, ":"); i > 0 && isDigits(s[i+1:]) {
			if meta, known := schemeMetas[strings.ToLower(s[:i])]; known && !meta.listener {
				return fmt.Errorf("监听地址不支持 %q 协议（该协议仅用于对端连接或发现地址）", strings.ToLower(s[:i]))
			}
		}
		return validateHostPort(s)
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
