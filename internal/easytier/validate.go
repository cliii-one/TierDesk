package easytier

import (
	"fmt"
	"net"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxWGClients 与 v2.7.2 内核的 MAX_VPN_PORTAL_CLIENTS 保持一致。
const maxWGClients = 64

// validateDerpRules 校验使用 DERP 中继时的内核硬性要求（见 easytier-core 配置校验）：
//   - DERP 需要非空且至少 16 字节的 network_secret；
//   - network_name 需为 3-64 个字符；
//   - 不能显式关闭安全模式（[secure_mode] enabled = false）；
//   - 不支持临时凭证接入（无 network_secret）。
//
// 草稿保存时仅对已填写的内容做检查；启动校验（forStart）时全部检查。
func validateDerpRules(f FormConfig, forStart bool) error {
	hasDerp := false
	for _, p := range f.Peers {
		if scheme, _, ok := splitScheme(strings.TrimSpace(p)); ok && scheme == "derp" {
			hasDerp = true
			break
		}
	}
	if !hasDerp {
		return nil
	}
	if f.SecureModeDisabled {
		return fmt.Errorf("使用 DERP 中继时需要启用安全模式（[secure_mode] enabled = true）")
	}
	if f.CredentialMode {
		return fmt.Errorf("DERP 中继不支持临时凭证接入，请改用网络密钥")
	}
	if forStart || strings.TrimSpace(f.NetworkName) != "" {
		n := utf8.RuneCountInString(strings.TrimSpace(f.NetworkName))
		if n < 3 || n > 64 {
			return fmt.Errorf("使用 DERP 中继时，网络名称需为 3-64 个字符")
		}
	}
	if forStart || strings.TrimSpace(f.NetworkSecret) != "" {
		secret := strings.TrimSpace(f.NetworkSecret)
		if len(secret) < 16 {
			return fmt.Errorf("使用 DERP 中继时，网络密钥至少需要 16 个字节（UTF-8）")
		}
	}
	return nil
}

// EnsureWGPrivateKey 在启用 WireGuard 门户但未填私钥时自动生成一个并写回表单。
// 私钥持久化到 TOML，保证重启后已导入的 WireGuard 客户端配置继续有效。
func EnsureWGPrivateKey(f *FormConfig) error {
	if !f.WG.Enabled || strings.TrimSpace(f.WG.PrivateKey) != "" {
		return nil
	}
	key, err := GenerateWGPrivateKey()
	if err != nil {
		return err
	}
	f.WG.PrivateKey = key
	return nil
}

// ValidateWG 校验 WireGuard 门户配置。规则对齐 EasyTier v2.7.2 内核：
// maxPortForwardComment 端口转发备注的最大字符数。
const maxPortForwardComment = 100

// validatePortForwards 校验端口转发规则：
//   - proto 只能是 tcp 或 udp；
//   - bind_addr 为 主机:端口（如 0.0.0.0:8080 或 127.0.0.1:5202）；
//   - dst_addr 为虚拟网内目标 主机:端口（如 10.144.0.20:5201）；
//   - (协议, bind 地址) 必须唯一，重复绑定会导致内核启动失败。
func validatePortForwards(list []PortForward) error {
	seen := make(map[string]struct{}, len(list))
	for i, pf := range list {
		label := fmt.Sprintf("第 %d 条端口转发", i+1)
		proto := strings.ToLower(strings.TrimSpace(pf.Proto))
		if proto != "tcp" && proto != "udp" {
			return fmt.Errorf("%s：协议只能是 tcp 或 udp", label)
		}
		if pf.BindAddr == "" {
			return fmt.Errorf("%s：缺少本机监听地址（如 0.0.0.0:8080）", label)
		}
		if err := validateIPHostPort(pf.BindAddr); err != nil {
			return fmt.Errorf("%s：本机监听地址不合法（%v）", label, err)
		}
		if pf.DstAddr == "" {
			return fmt.Errorf("%s：缺少虚拟网内目标地址（如 10.144.0.20:5201）", label)
		}
		if err := validateIPHostPort(pf.DstAddr); err != nil {
			return fmt.Errorf("%s：目标地址不合法（%v）", label, err)
		}
		// 备注仅作说明，限制长度并拒绝换行/控制字符，避免写回 TOML 时破坏格式。
		if len([]rune(pf.Comment)) > maxPortForwardComment {
			return fmt.Errorf("%s：备注最多 %d 个字符", label, maxPortForwardComment)
		}
		if strings.ContainsAny(pf.Comment, "\r\n\t") {
			return fmt.Errorf("%s：备注不能包含换行或制表符", label)
		}
		key := proto + "|" + pf.BindAddr
		if _, dup := seen[key]; dup {
			return fmt.Errorf("%s：同一协议与监听地址（%s %s）重复，请只保留一条", label, proto, pf.BindAddr)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// ValidateWG 校验 WireGuard 门户配置。规则对齐 EasyTier v2.7.2 内核：
//   - 启用时必须有网络密钥（network_secret）与监听地址；
//   - 私钥必须为合法 base64（32 字节）；
//   - 客户端名 1-63 位，仅字母数字与 '-'，首尾必须字母数字，且不重复；
//   - 虚拟 IP 必须带前缀（如 10.14.14.2/24），不能是网络地址/广播地址，
//     不能与本机虚拟 IP 冲突，客户端间不重复；最多 64 个。
//
// 旧版 client_cidr 结构在启动时直接拒绝；表单保存时由调用方迁移为新格式。
func ValidateWG(f FormConfig, forStart bool) error {
	wg := f.WG
	if wg.Legacy {
		if forStart {
			return fmt.Errorf("旧版 WireGuard 门户格式（client_cidr）已不被 v2.7 内核支持，请重新填写客户端列表并保存")
		}
		// 表单保存会重写为新结构，跳过旧字段的进一步校验。
		return nil
	}

	// 已填写的值始终校验格式，避免保存下无法启动的草稿。
	if wg.PrivateKey != "" {
		if err := ValidateWGPrivateKey(wg.PrivateKey); err != nil {
			return fmt.Errorf("WireGuard 服务器私钥不合法：%v", err)
		}
	}
	if wg.Listen != "" {
		if err := validateIPHostPort(wg.Listen); err != nil {
			return fmt.Errorf("WireGuard 监听地址不合法：%v", err)
		}
	}
	if len(wg.Clients) > maxWGClients {
		return fmt.Errorf("WireGuard 客户端最多支持 %d 个（当前 %d 个）", maxWGClients, len(wg.Clients))
	}

	seenNames := make(map[string]struct{}, len(wg.Clients))
	seenAddrs := make(map[string]struct{}, len(wg.Clients))
	hostIPv4 := parseIPv4OfCIDR(f.IPv4)
	for i, c := range wg.Clients {
		label := fmt.Sprintf("第 %d 个 WireGuard 客户端", i+1)
		if c.Name != "" {
			label = fmt.Sprintf("WireGuard 客户端 %q", c.Name)
		}
		if err := validateWGClientName(c.Name); err != nil {
			return fmt.Errorf("%s：%v", label, err)
		}
		if _, dup := seenNames[c.Name]; dup {
			return fmt.Errorf("WireGuard 客户端名称重复：%s", c.Name)
		}
		seenNames[c.Name] = struct{}{}

		addr, err := validateWGClientIP(c.VirtualIP)
		if err != nil {
			return fmt.Errorf("%s：%v", label, err)
		}
		if _, dup := seenAddrs[addr]; dup {
			return fmt.Errorf("WireGuard 客户端虚拟 IP 重复：%s", c.VirtualIP)
		}
		seenAddrs[addr] = struct{}{}
		if hostIPv4 != nil && hostIPv4.String() == addr {
			return fmt.Errorf("%s：虚拟 IP 不能与本机虚拟 IP（%s）相同", label, addr)
		}
	}

	if wg.Enabled {
		if strings.TrimSpace(f.NetworkSecret) == "" && !f.CredentialMode {
			return fmt.Errorf("启用 WireGuard 接入前，必须填写网络密钥（network_secret）")
		}
		if strings.TrimSpace(wg.Listen) == "" {
			return fmt.Errorf("启用 WireGuard 接入时，必须填写监听地址（如 0.0.0.0:11013）")
		}
		if strings.TrimSpace(wg.PrivateKey) == "" && forStart {
			return fmt.Errorf("启用 WireGuard 接入时缺少服务器私钥，请在配置页重新生成或填写")
		}
	}
	return nil
}

// validateWGClientName 对齐内核 validate_client_name 规则：1-63 字节，ASCII 字母数字或 '-'，
// 首尾必须为字母数字。
func validateWGClientName(name string) error {
	if name == "" {
		return fmt.Errorf("名称不能为空")
	}
	if len(name) > 63 {
		return fmt.Errorf("名称最长 63 个字符")
	}
	for i := 0; i < len(name); i++ {
		b := name[i]
		isAlnum := (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9')
		if !isAlnum && b != '-' {
			return fmt.Errorf("名称只能包含字母、数字和短横线（-）")
		}
		if i == 0 || i == len(name)-1 {
			if !isAlnum {
				return fmt.Errorf("名称必须以字母或数字开头和结尾")
			}
		}
	}
	return nil
}

// validateWGClientIP 校验客户端虚拟 IP，返回归一后的地址字符串（不含前缀）。
func validateWGClientIP(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", fmt.Errorf("虚拟 IP 不能为空")
	}
	// 内核接受裸 IPv4（按 /32 处理）；返回地址字符串供重复检测。
	if !strings.Contains(raw, "/") {
		ip := net.ParseIP(raw)
		if ip == nil || ip.To4() == nil {
			return "", fmt.Errorf("虚拟 IP 需为合法的 IPv4 地址或网段（例如 10.14.14.2/24）")
		}
		return ip.To4().String(), nil
	}
	// 先确认地址部分是 IPv4，再检查前缀长度（net.ParseCIDR 对 /33 只返回笼统错误）。
	slash := strings.LastIndex(raw, "/")
	hostPart := raw[:slash]
	if ip := net.ParseIP(hostPart); ip == nil || ip.To4() == nil {
		return "", fmt.Errorf("虚拟 IP 需为合法的 IPv4 网段地址（例如 10.14.14.2/24）")
	}
	if ones, err := strconv.Atoi(raw[slash+1:]); err != nil || ones < 1 || ones > 32 {
		return "", fmt.Errorf("虚拟 IP 前缀长度需在 1-32 之间（例如 /24）")
	}
	ip, ipnet, err := net.ParseCIDR(raw)
	if err != nil || ip.To4() == nil {
		return "", fmt.Errorf("虚拟 IP 需为合法的 IPv4 网段地址（例如 10.14.14.2/24）")
	}
	ip4 := ip.To4()
	ones, bits := ipnet.Mask.Size()
	if bits != 32 || ones < 1 || ones > 32 {
		return "", fmt.Errorf("虚拟 IP 前缀长度需在 1-32 之间（例如 /24）")
	}
	// /31、/32 没有网络地址与广播地址之分，允许直接使用主机地址。
	if ones >= 31 {
		return ip4.String(), nil
	}
	network := ipnet.IP.To4()
	if ip4.Equal(network) {
		return "", fmt.Errorf("虚拟 IP 不能是网段地址（%s 是网络地址）", ip4)
	}
	// 计算广播地址：网络地址按位或掩码取反。
	broadcast := make(net.IP, 4)
	mask := ipnet.Mask
	for i := 0; i < 4; i++ {
		broadcast[i] = network[i] | ^mask[i]
	}
	if ip4.Equal(broadcast) {
		return "", fmt.Errorf("虚拟 IP 不能是广播地址（%s）", ip4)
	}
	return ip4.String(), nil
}

// parseIPv4OfCIDR 从形如 10.126.126.1/24 的字符串中取出 IPv4 地址；解析失败返回 nil。
func parseIPv4OfCIDR(s string) net.IP {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	// 内核接受裸 IPv4 地址（按 /24 处理）。
	if !strings.Contains(s, "/") {
		if ip := net.ParseIP(s); ip != nil {
			return ip.To4()
		}
		return nil
	}
	ip, _, err := net.ParseCIDR(s)
	if err != nil {
		return nil
	}
	return ip.To4()
}
