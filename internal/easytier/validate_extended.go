package easytier

import (
	"crypto/ecdh"
	"encoding/base64"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// 表单允许的协议/算法枚举，与 EasyTier v2.7.2 的文档和配置解析保持一致。
var (
	tunnelSchemeSet = map[string]bool{
		"tcp": true, "udp": true, "ws": true, "wss": true, "wg": true, "quic": true, "faketcp": true,
	}
	compressionAlgos = map[string]bool{
		"None": true, "Zstd": true, "Lzo": true,
	}
	encryptionAlgos = map[string]bool{
		"aes-gcm": true, "aes-gcm-256": true, "chacha20": true, "xor": true,
		"openssl-aes128-gcm": true, "openssl-aes256-gcm": true, "openssl-chacha20": true,
	}
	ifaceNamePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,15}$`)
	netnsPattern     = regexp.MustCompile(`^[A-Za-z0-9_./-]+$`)
)

// EnsureSecurePrivateKey 在启用安全模式但未填写私钥时自动生成一个 X25519 私钥并写回表单。
// 私钥持久化到 TOML，保证重启后节点身份不变；凭证接入模式直接使用凭证密钥，不额外生成。
func EnsureSecurePrivateKey(f *FormConfig) error {
	if f.CredentialSecret != "" {
		f.Secure.Enabled = true
		return nil
	}
	if !f.Secure.Enabled || strings.TrimSpace(f.Secure.LocalPrivateKey) != "" || strings.TrimSpace(f.Secure.LocalPublicKey) != "" {
		return nil
	}
	key, err := GenerateWGPrivateKey()
	if err != nil {
		return err
	}
	f.Secure.LocalPrivateKey = key
	return nil
}

// X25519PublicKeyFromPrivate 根据 base64 私钥推导 X25519 公钥（base64）。
func X25519PublicKeyFromPrivate(privateBase64 string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(privateBase64))
	if err != nil {
		return "", fmt.Errorf("私钥不是合法的 base64 字符串")
	}
	if len(raw) != 32 {
		return "", fmt.Errorf("私钥解码后长度应为 32 字节，当前为 %d 字节", len(raw))
	}
	priv, err := ecdh.X25519().NewPrivateKey(raw)
	if err != nil {
		return "", fmt.Errorf("私钥格式不正确：%v", err)
	}
	return base64.StdEncoding.EncodeToString(priv.PublicKey().Bytes()), nil
}

// validateExtendedForm 校验 EasyTier v2.7.2 新增的顶层字段、安全模式与全部 flags。
// 只拦截明确的格式/范围错误；内核专属细节仍由启动前的 --check-config 兜底。
func validateExtendedForm(f FormConfig) error {
	if f.InstanceName != "" && strings.ContainsAny(f.InstanceName, " \t\r\n") {
		return fmt.Errorf("实例名称不能包含空白字符")
	}
	if f.Netns != "" && !netnsPattern.MatchString(f.Netns) {
		return fmt.Errorf("网络命名空间名称不合法（仅允许字母、数字及 _ . / -）")
	}
	if f.DHCPCIDR != "" {
		if err := validateIPv4CIDR(f.DHCPCIDR); err != nil {
			return fmt.Errorf("DHCP 自定义网段不正确：%v", err)
		}
	}
	if f.IPv6 != "" {
		if err := validateIPv6AddrOrCIDR(f.IPv6); err != nil {
			return fmt.Errorf("虚拟 IPv6 格式不正确：%v", err)
		}
	}
	if f.DHCPv6CIDR != "" {
		if err := validateIPv6CIDR(f.DHCPv6CIDR); err != nil {
			return fmt.Errorf("DHCPv6 自定义网段不正确：%v", err)
		}
	}
	if f.IPv6PublicAddrPrefix != "" {
		if err := validateIPv6CIDR(f.IPv6PublicAddrPrefix); err != nil {
			return fmt.Errorf("公网 IPv6 前缀不正确：%v", err)
		}
	}
	for _, s := range f.MappedListeners {
		if err := validateMappedListenerURI(s); err != nil {
			return fmt.Errorf("映射监听地址 %q 格式不正确：%v", s, err)
		}
	}
	for _, s := range f.ExitNodes {
		if net.ParseIP(strings.TrimSpace(s)) == nil {
			return fmt.Errorf("出口节点 %q 需为 IP 地址（如 10.0.0.1 或 fd00::2）", s)
		}
	}
	for _, s := range f.Routes {
		if err := validateIPv4CIDR(s); err != nil {
			return fmt.Errorf("手动路由 %q 格式不正确：%v", s, err)
		}
	}
	if f.Socks5Proxy != "" {
		if err := validateSocks5Proxy(f.Socks5Proxy); err != nil {
			return err
		}
	}
	for _, s := range f.TCPWhitelist {
		if err := validatePortRange(s); err != nil {
			return fmt.Errorf("TCP 端口白名单 %q 格式不正确：%v", s, err)
		}
	}
	for _, s := range f.UDPWhitelist {
		if err := validatePortRange(s); err != nil {
			return fmt.Errorf("UDP 端口白名单 %q 格式不正确：%v", s, err)
		}
	}
	for label, list := range map[string][]string{
		"STUN 服务器":      f.StunServers,
		"TCP STUN 服务器":  f.TCPStunServers,
		"IPv6 STUN 服务器": f.StunServersV6,
	} {
		for _, s := range list {
			if err := validateHostPortRule(s, portOptional); err != nil {
				return fmt.Errorf("%s %q 格式不正确：%v", label, s, err)
			}
		}
	}
	if err := validateSecureMode(f); err != nil {
		return err
	}
	if err := validateFlagsForm(f.Flags); err != nil {
		return err
	}
	return nil
}

// validateIPv6AddrOrCIDR 接受 IPv6 地址或带前缀的 IPv6 CIDR（内核两种写法都支持）。
func validateIPv6AddrOrCIDR(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("不能为空")
	}
	if strings.Contains(s, "/") {
		return validateIPv6CIDR(s)
	}
	ip := net.ParseIP(strings.Trim(s, "[]"))
	if ip == nil {
		return fmt.Errorf("不是合法的 IPv6 地址（例如 fd00::1 或 fd00::1/64）")
	}
	if ip.To4() != nil {
		return fmt.Errorf("需要 IPv6 地址，不能填写 IPv4")
	}
	return nil
}

// validateIPv6CIDR 校验 IPv6 CIDR（前缀 1-128）。
func validateIPv6CIDR(s string) error {
	s = strings.TrimSpace(s)
	if !strings.Contains(s, "/") {
		return fmt.Errorf("缺少前缀长度（例如 fd00::1/64）")
	}
	ip, ipnet, err := net.ParseCIDR(s)
	if err != nil {
		return fmt.Errorf("不是合法的 IPv6 网段")
	}
	if ip.To4() != nil {
		return fmt.Errorf("需要 IPv6 网段，不能填写 IPv4")
	}
	ones, bits := ipnet.Mask.Size()
	if bits != 128 || ones < 1 {
		return fmt.Errorf("前缀长度不合法")
	}
	return nil
}

// validateMappedListenerURI 校验 mapped_listeners：仅允许隧道协议，端口可省略。
func validateMappedListenerURI(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("不能为空")
	}
	if strings.ContainsAny(s, " \t\r\n") {
		return fmt.Errorf("不能包含空白字符")
	}
	scheme, rest, ok := splitScheme(s)
	if !ok {
		return fmt.Errorf("应为 协议://主机:端口 形式（如 tcp://1.2.3.4:11010）")
	}
	if !tunnelSchemeSet[scheme] {
		return fmt.Errorf("不支持的协议 %q（支持 tcp/udp/ws/wss/wg/quic/faketcp）", scheme)
	}
	return validateHostPortRule(rest, portOptional)
}

// validateSocks5Proxy 校验 socks5_proxy：socks5://主机:端口（也接受 socks5h://）。
func validateSocks5Proxy(s string) error {
	s = strings.TrimSpace(s)
	u, err := url.Parse(s)
	if err != nil {
		return fmt.Errorf("SOCKS5 代理地址格式不正确：应为 socks5://主机:端口（如 socks5://0.0.0.0:1080）")
	}
	if u.Scheme != "socks5" && u.Scheme != "socks5h" {
		return fmt.Errorf("SOCKS5 代理地址需以 socks5:// 开头（如 socks5://0.0.0.0:1080）")
	}
	if u.Hostname() == "" {
		return fmt.Errorf("SOCKS5 代理地址缺少主机（如 socks5://0.0.0.0:1080）")
	}
	if err := validatePort(u.Port()); err != nil {
		return fmt.Errorf("SOCKS5 代理地址端口不正确：%v", err)
	}
	return nil
}

// validatePortRange 校验白名单端口：单个端口或 start-end 范围（1-65535，start <= end）。
func validatePortRange(s string) error {
	s = strings.TrimSpace(s)
	if s == "" {
		return fmt.Errorf("不能为空")
	}
	if strings.Contains(s, "-") {
		parts := strings.Split(s, "-")
		if len(parts) != 2 {
			return fmt.Errorf("端口范围应为 起始-结束（如 8000-9000）")
		}
		start, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		end, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		if err1 != nil || err2 != nil {
			return fmt.Errorf("端口范围需为数字（如 8000-9000）")
		}
		if start < 1 || start > 65535 || end < 1 || end > 65535 {
			return fmt.Errorf("端口需在 1-65535 之间")
		}
		if start > end {
			return fmt.Errorf("起始端口不能大于结束端口")
		}
		return nil
	}
	return validatePort(s)
}

// validateSecureMode 校验安全模式与凭证接入：
//   - 临时凭证与网络密钥不能同时填写；
//   - 私钥/公钥必须是合法 base64（32 字节）；
//   - 同时填写私钥与公钥时，公钥必须与私钥推导结果一致（内核 normalize 会拒绝不匹配）。
func validateSecureMode(f FormConfig) error {
	priv := strings.TrimSpace(f.Secure.LocalPrivateKey)
	pub := strings.TrimSpace(f.Secure.LocalPublicKey)
	cred := strings.TrimSpace(f.CredentialSecret)
	if cred != "" {
		if strings.TrimSpace(f.NetworkSecret) != "" {
			return fmt.Errorf("临时凭证与网络密钥不能同时填写，请二选一")
		}
		if priv != "" && priv != cred {
			return fmt.Errorf("安全模式私钥与临时凭证不一致，请只保留一个")
		}
		priv = cred
	}
	if priv != "" {
		if err := ValidateWGPrivateKey(priv); err != nil {
			return fmt.Errorf("安全模式私钥不合法：%v", err)
		}
	}
	if pub != "" {
		if err := ValidateWGPrivateKey(pub); err != nil {
			return fmt.Errorf("安全模式公钥不合法：%v", err)
		}
		if priv == "" {
			return fmt.Errorf("填写了安全模式公钥时必须同时填写私钥")
		}
		derived, err := X25519PublicKeyFromPrivate(priv)
		if err != nil {
			return fmt.Errorf("安全模式私钥不合法：%v", err)
		}
		if derived != pub {
			return fmt.Errorf("安全模式公钥与私钥不匹配，请留空公钥或填写对应公钥")
		}
	}
	return nil
}

// validateFlagsForm 校验 flags 中的文本、数值与枚举字段。
func validateFlagsForm(fl FlagsForm) error {
	if fl.DefaultProtocol != "" {
		if !tunnelSchemeSet[strings.ToLower(fl.DefaultProtocol)] {
			return fmt.Errorf("默认协议不合法：支持 tcp/udp/ws/wss/wg/quic/faketcp")
		}
	}
	if fl.DevName != "" && !ifaceNamePattern.MatchString(fl.DevName) {
		return fmt.Errorf("TUN 网卡名不合法：仅允许字母、数字及 _ . -，最长 15 个字符")
	}
	if fl.MTU != "" {
		n, err := strconv.Atoi(fl.MTU)
		if err != nil || n < 68 || n > 65535 {
			return fmt.Errorf("MTU 需为 68-65535 之间的整数")
		}
	}
	if strings.ContainsAny(fl.RelayNetworkWhitelist, "\r\n\t") {
		return fmt.Errorf("中继网络白名单不能包含换行或制表符")
	}
	if fl.DataCompressAlgo != "" && !compressionAlgos[fl.DataCompressAlgo] {
		return fmt.Errorf("压缩算法不合法：支持 None、Zstd、Lzo")
	}
	if fl.EncryptionAlgorithm != "" && !encryptionAlgos[fl.EncryptionAlgorithm] {
		return fmt.Errorf("加密算法不合法：支持 aes-gcm、aes-gcm-256、chacha20、xor、openssl-*")
	}
	if err := validateUintField(fl.ForeignRelayBpsLimit, "外网中继带宽限制", 64); err != nil {
		return err
	}
	if err := validateUintField(fl.InstanceRecvBpsLimit, "实例接收带宽限制", 64); err != nil {
		return err
	}
	if fl.MultiThreadCount != "" {
		n, err := strconv.ParseUint(fl.MultiThreadCount, 10, 32)
		if err != nil || n < 1 || n > 65535 {
			return fmt.Errorf("多线程数量需为 1-65535 之间的整数")
		}
	}
	if fl.SocketMark != "" {
		if _, err := strconv.ParseUint(fl.SocketMark, 10, 32); err != nil {
			return fmt.Errorf("socket_mark 需为 0-4294967295 之间的整数")
		}
	}
	return nil
}

func validateUintField(raw, label string, bits int) error {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	if _, err := strconv.ParseUint(raw, 10, bits); err != nil {
		if bits == 64 {
			return fmt.Errorf("%s需为非负整数（最大 18446744073709551615）", label)
		}
		return fmt.Errorf("%s需为非负整数", label)
	}
	return nil
}
