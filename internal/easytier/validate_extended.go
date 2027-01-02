package easytier

import (
	"fmt"
	"net"
	"strings"
)

// validateExtendedForm 校验 EasyTier v2.7.2 的常用顶层字段（IPv6 与 DHCP 网段）。
// 安全模式、端口白名单等进阶字段不在表单展示，保留在高级 TOML 中，由启动前的 --check-config 兜底。
// 只拦截明确的格式/范围错误。
func validateExtendedForm(f FormConfig) error {
	if f.DHCPCIDR != "" {
		if err := validateDHCPv4CIDR(f.DHCPCIDR); err != nil {
			return fmt.Errorf("DHCP 自定义网段不正确：%v", err)
		}
	}
	if f.IPv6 != "" {
		if err := validateIPv6AddrOrCIDR(f.IPv6); err != nil {
			return fmt.Errorf("虚拟 IPv6 格式不正确：%v", err)
		}
	}
	if f.DHCPv6CIDR != "" {
		if err := validateDHCPv6CIDR(f.DHCPv6CIDR); err != nil {
			return fmt.Errorf("DHCPv6 自定义网段不正确：%v", err)
		}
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

// validateDHCPv6CIDR 校验 DHCPv6 初始网段，规则对齐内核 valid_ipv6_subnet：
// 需为 fc00::/7 或 2000::/3 内的单播网段，且前缀长度不超过 /126（保留网段端点供自动分配）。
func validateDHCPv6CIDR(s string) error {
	if err := validateIPv6CIDR(s); err != nil {
		return err
	}
	ip, ipnet, err := net.ParseCIDR(strings.TrimSpace(s))
	if err != nil {
		return fmt.Errorf("不是合法的 IPv6 网段")
	}
	// 内核要求 DHCPv6 网段为主机位为 0 的网段地址（如 fd00:1234::/64）。
	if !ip.Equal(ipnet.IP) {
		return fmt.Errorf("需为网段地址（主机位为 0，如 fd00:1234::/64）")
	}
	ones, bits := ipnet.Mask.Size()
	if bits != 128 || ones > 126 {
		return fmt.Errorf("前缀长度不能超过 /126（需保留网段端点）")
	}
	ip16 := ip.To16()
	if ip16 == nil {
		return fmt.Errorf("不是合法的 IPv6 网段")
	}
	first := uint16(ip16[0])<<8 | uint16(ip16[1])
	// fc00::/7（ULA）或 2000::/3（公网单播）内才允许自动分配。
	ula := ones >= 7 && first&0xfe00 == 0xfc00
	global := ones >= 3 && first&0xe000 == 0x2000
	if !ula && !global {
		return fmt.Errorf("需为 fc00::/7 或 2000::/3 内的单播网段（如 fd00:1234::/64）")
	}
	return nil
}
