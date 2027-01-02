//go:build windows

package easytier

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// routeCmdTimeout 单条路由命令的超时。
const routeCmdTimeout = 3 * time.Second

// findTunnelInterface 在 Windows 上按 IP 查找 EasyTier 的 TUN 网卡（Wintun）。
// Windows 的接口标志与 Linux 不同，这里直接按绑定地址匹配，返回接口名称。
func findTunnelInterface(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	var target net.IP
	if ip, _, err := net.ParseCIDR(addr); err == nil {
		target = ip
	} else if ip := net.ParseIP(addr); ip != nil {
		target = ip
	}
	if target == nil || target.To4() == nil {
		return ""
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.Equal(target) {
				return iface.Name
			}
		}
	}
	return ""
}

// findIPCommand 在 Windows 上返回系统 route.exe 路径；找不到时返回空字符串。
func findIPCommand() string {
	for _, base := range []string{os.Getenv("SystemRoot"), `C:\Windows`} {
		if base == "" {
			continue
		}
		p := filepath.Join(base, "System32", "route.exe")
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	if p, err := exec.LookPath("route"); err == nil {
		return p
	}
	return ""
}

// runRoute 执行 route 命令并返回输出；参数均为程序内生成，不经过 shell。
func runRoute(ctx context.Context, routeBin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, routeCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, routeBin, args...)
	configureChildProcess(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("执行 route 命令超时")
		}
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("执行 route %s 失败：%s", strings.Join(args, " "), msg)
	}
	return string(out), nil
}

// ipv4MaskString 把 net.IPMask 转成点分十进制（如 255.255.255.0）。
func ipv4MaskString(mask net.IPMask) string {
	m := mask
	if len(m) == 16 {
		m = m[12:]
	}
	return net.IP(m).String()
}

// routeExistsForNetwork 解析 `route print -4 <network>` 输出：
// 路由行格式为 Network Destination / Netmask / Gateway / Interface / Metric（各语言系统列名不同，但列数据一致）。
// 找到与网段匹配的行时返回该路由指向的接口地址。
func routeExistsForNetwork(out, network, mask string) (bool, string) {
	for _, line := range strings.Split(out, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 4 && fields[0] == network && fields[1] == mask {
			return true, fields[3]
		}
	}
	return false, ""
}

// ifaceHasIPv4 判断接口是否绑定了指定 IPv4 地址。
func ifaceHasIPv4(iface *net.Interface, ip string) bool {
	target := net.ParseIP(ip)
	if target == nil {
		return false
	}
	addrs, err := iface.Addrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if ipnet, ok := a.(*net.IPNet); ok && ipnet.IP.Equal(target) {
			return true
		}
	}
	return false
}

// ensureRouteForCIDR 确保到达 cidr 的路由指向 iface（Windows 上用 route ADD ... IF <索引>）。
//   - 已存在且指向同一接口：直接返回；
//   - 已存在但指向其他接口：不覆盖，返回错误（防止覆盖用户局域网等正常路由）；
//   - 不存在：添加直连路由（网关 0.0.0.0）。
func ensureRouteForCIDR(ctx context.Context, routeBin, cidr, iface string) error {
	ifaceObj, err := net.InterfaceByName(iface)
	if err != nil {
		return fmt.Errorf("找不到网络接口 %s：%v", iface, err)
	}
	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil || ip.To4() == nil {
		return fmt.Errorf("网段 %s 格式不正确", cidr)
	}
	network := ipnet.IP.To4().String()
	mask := ipv4MaskString(ipnet.Mask)
	// 先查是否已有同网段路由，避免重复添加或覆盖。
	out, err := runRoute(ctx, routeBin, "PRINT", "-4", network)
	if err == nil {
		if exists, ifaceIP := routeExistsForNetwork(out, network, mask); exists {
			if ifaceHasIPv4(ifaceObj, ifaceIP) {
				return nil
			}
			return fmt.Errorf("网段 %s 已存在路由并指向 %s，跳过以保留原有路由", cidr, ifaceIP)
		}
	}
	_, err = runRoute(ctx, routeBin, "ADD", network, "MASK", mask, "0.0.0.0", "IF", strconv.Itoa(ifaceObj.Index))
	return err
}
