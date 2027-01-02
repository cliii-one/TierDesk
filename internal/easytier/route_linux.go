//go:build !windows

package easytier

import (
	"context"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// routeCmdTimeout 单条路由命令的超时。
const routeCmdTimeout = 3 * time.Second

// findTunnelInterface 找到绑定了本机 EasyTier 虚拟 IPv4 的网络接口（如 tun0）。
// 除地址精确匹配外，还要求是 Linux TUN 设备：不依赖网卡名称，也不将
// 恰好同地址的物理网卡、回环接口或其他点对点设备当作 EasyTier 网卡。
func findTunnelInterface(addr string) string {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return ""
	}
	// 支持 "10.10.100.1/24" 与不带掩码的 "10.10.100.1"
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
		if iface.Flags&net.FlagPointToPoint == 0 || iface.Flags&net.FlagUp == 0 {
			continue
		}
		if _, err := os.Stat(filepath.Join("/sys/class/net", iface.Name, "tun_flags")); err != nil {
			continue
		}
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			ipnet, ok := a.(*net.IPNet)
			if ok && ipnet.IP.Equal(target) {
				return iface.Name
			}
		}
	}
	return ""
}

// findIPCommand 查找系统 ip 命令（fnOS 的 ip 通常在 /usr/bin/ip 或 /bin/ip）。
func findIPCommand() string {
	if p, err := exec.LookPath("ip"); err == nil {
		return p
	}
	for _, p := range []string{"/usr/bin/ip", "/bin/ip", "/usr/sbin/ip", "/sbin/ip"} {
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return p
		}
	}
	return ""
}

// runIP 执行 ip 命令并返回输出；所有参数均为程序内生成，不经过 shell。
func runIP(ctx context.Context, ipBin string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, routeCmdTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, ipBin, args...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return "", fmt.Errorf("执行 ip 命令超时")
		}
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("执行 ip %s 失败：%s", strings.Join(args, " "), msg)
	}
	return string(out), nil
}

// ensureRouteForCIDR 确保到达 cidr 的路由指向 iface。
//   - 已存在且指向同一网卡：直接返回；
//   - 已存在但指向其他网卡：不覆盖，返回错误（防止覆盖用户局域网等正常路由）；
//   - 不存在：只用 add 添加，查询后其他程序先加了路由也不能覆盖。
func ensureRouteForCIDR(ctx context.Context, ipBin, cidr, iface string) error {
	out, err := runIP(ctx, ipBin, "route", "show", "exact", cidr)
	if err != nil {
		return err
	}
	if strings.TrimSpace(out) != "" {
		dev := routeDevFromOutput(out)
		if dev == iface {
			return nil
		}
		if dev == "" {
			return fmt.Errorf("网段 %s 已存在无明确网卡的路由，跳过以保留原有路由", cidr)
		}
		return fmt.Errorf("网段 %s 已存在路由并指向 %s，跳过以保留原有路由", cidr, dev)
	}
	_, err = runIP(ctx, ipBin, "route", "add", cidr, "dev", iface, "scope", "link")
	return err
}
