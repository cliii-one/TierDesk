package easytier

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"time"
)

const (
	// 网卡等待和全部路由命令共用超时，不因客户端或网段数增加而无限延长。
	portalRouteTimeout  = 20 * time.Second
	portalRetryInterval = time.Second
)

// nodeIPv4Addr 从 `easytier-cli node` 的 JSON 中提取本机虚拟 IPv4（如 "10.10.100.1/24"）。
// 该值用于定位 EasyTier 创建的 TUN 网卡；取不到时返回空字符串。
func nodeIPv4Addr(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return ""
	}
	if s, ok := m["ipv4_addr"].(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// routeDevFromOutput 从 `ip route show` 输出中解析出路由指向的网卡名（dev 后面的字段）。
func routeDevFromOutput(output string) string {
	fields := strings.Fields(output)
	for i := 0; i+1 < len(fields); i++ {
		if fields[i] == "dev" {
			return fields[i+1]
		}
	}
	return ""
}

// setupPortalRoutes 每次重试都读取最新节点地址。首次 RPC 成功不代表 DHCP、
// 地址绑定和网卡启用已完成；一旦发现目标网卡，仅尝试一次添加，避免反复写路由。
func setupPortalRoutes(ctx context.Context, cli *CLI, rpc string, node json.RawMessage, form FormConfig, lookup func(string) string) {
	ipBin := findIPCommand()
	if ipBin == "" {
		log.Print("[supervisor] 未找到系统路由工具，跳过 WireGuard 门户回程路由")
		return
	}
	ticker := time.NewTicker(portalRetryInterval)
	defer ticker.Stop()
	for ctx.Err() == nil {
		addr := nodeIPv4Addr(node)
		if addr == "" && !form.DHCP {
			addr = form.IPv4
		}
		if iface := lookup(addr); iface != "" {
			failures := ensurePortalClientRoutes(ctx, ipBin, iface, form)
			if len(failures) > 0 && ctx.Err() != context.Canceled {
				log.Printf("[supervisor] 添加 WireGuard 门户回程路由失败: %s", strings.Join(failures, "; "))
			}
			return
		}
		select {
		case <-ctx.Done():
		case <-ticker.C:
			node, _ = cli.QueryNode(ctx, rpc)
		}
	}
	if ctx.Err() == context.DeadlineExceeded {
		log.Print("[supervisor] 等待 EasyTier 虚拟网卡超时，跳过 WireGuard 门户回程路由")
	}
}

// portalClientCIDRs 提取配置中所有 WireGuard 门户客户端的虚拟网段（去重，仅 IPv4）。
// 例如客户端 10.14.14.2/24 → 10.14.14.0/24；未启用门户或没有客户端时返回空。
func portalClientCIDRs(form FormConfig) []string {
	if !form.WG.Enabled {
		return nil
	}
	seen := make(map[string]struct{}, len(form.WG.Clients))
	out := make([]string, 0, len(form.WG.Clients))
	for _, c := range form.WG.Clients {
		cidr := NetworkCIDRFromAddr(c.VirtualIP)
		if cidr == "" {
			continue
		}
		if _, ok := seen[cidr]; ok {
			continue
		}
		seen[cidr] = struct{}{}
		out = append(out, cidr)
	}
	return out
}

// ensurePortalClientRoutes 为 WireGuard 门户客户端所在网段补系统回程路由。
// EasyTier 2.7 的内核不会自动把门户客户端网段（如 10.14.14.0/24）写进系统路由表，
// 缺少该路由时手机可以握手并显示在线，但 NAS 的回复包无法回到手机（表现为打不开页面）。
// 返回值为实际添加/失败情况，由调用方记录日志；失败不阻止内核启动。
func ensurePortalClientRoutes(ctx context.Context, ipBin, iface string, form FormConfig) []string {
	if ipBin == "" || iface == "" || form.Flags.NoTun {
		return nil
	}
	var failures []string
	for _, cidr := range portalClientCIDRs(form) {
		if ctx.Err() != nil {
			break
		}
		if err := ensureRouteForCIDR(ctx, ipBin, cidr, iface); err != nil {
			failures = append(failures, err.Error())
		}
	}
	return failures
}
