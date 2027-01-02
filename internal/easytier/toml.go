package easytier

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

// ParseTomlMap 把 TOML 文本解析为通用 map，保留所有未知字段。
func ParseTomlMap(content string) (map[string]any, error) {
	if strings.TrimSpace(content) == "" {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := toml.Unmarshal([]byte(content), &out); err != nil {
		return nil, fmt.Errorf("TOML 解析失败：%v", err)
	}
	if out == nil {
		out = map[string]any{}
	}
	return out, nil
}

// ValidateTomlDocument 校验用户直接编辑的 TOML 原文：
// 必须能解析；且不能包含 v2.7 内核已拒绝的旧版 WireGuard 门户结构（client_cidr）。
func ValidateTomlDocument(content string) error {
	m, err := ParseTomlMap(content)
	if err != nil {
		return err
	}
	if wg := asMap(m["vpn_portal_config"]); wg != nil {
		if _, ok := wg["client_cidr"]; ok {
			return fmt.Errorf("旧版 WireGuard 门户格式（client_cidr）已不被 v2.7 内核支持，请改用 [vpn_portal_config] 的 clients 列表")
		}
	}
	// socks5_proxy 在 TOML 中必须是 URL（内核按 url::Url 解析，纯端口如 "1080" 会被拒绝）。
	if raw, ok := m["socks5_proxy"]; ok && raw != nil {
		s := strings.TrimSpace(asString(raw))
		if s != "" && !strings.Contains(s, "://") {
			return fmt.Errorf("socks5_proxy 需写成 URL（如 socks5://0.0.0.0:1080），TOML 中不接受纯端口")
		}
	}
	if err := validateTomlDerpRules(m); err != nil {
		return err
	}
	return nil
}

// validateTomlDerpRules 对高级 TOML 原文检查 DERP 中继的内核硬性要求：
// 安全模式不能显式关闭、不支持凭证模式、网络名称 3-64 字符、网络密钥至少 16 字节。
// 空草稿（网络名称与密钥都未填）放行，由启动校验兜底。
func validateTomlDerpRules(m map[string]any) error {
	hasDerp := false
	for _, p := range parsePeers(m["peer"]) {
		if scheme, _, ok := splitScheme(strings.TrimSpace(p)); ok && scheme == "derp" {
			hasDerp = true
			break
		}
	}
	if !hasDerp {
		return nil
	}
	sec := asMap(m["secure_mode"])
	enabled := false
	if sec != nil {
		enabled = asBool(sec["enabled"], false)
		if !enabled {
			return fmt.Errorf("使用 DERP 中继时需要启用安全模式（[secure_mode] enabled = true）")
		}
	}
	ni := asMap(m["network_identity"])
	name := strings.TrimSpace(asString(ni["network_name"]))
	secret := strings.TrimSpace(asString(ni["network_secret"]))
	if name == "" && secret == "" {
		return nil
	}
	if secret == "" && sec != nil && enabled && asString(sec["local_private_key"]) != "" {
		return fmt.Errorf("DERP 中继不支持临时凭证接入，请改用网络密钥")
	}
	if name != "" {
		if n := utf8.RuneCountInString(name); n < 3 || n > 64 {
			return fmt.Errorf("使用 DERP 中继时，网络名称需为 3-64 个字符")
		}
	}
	if secret != "" && len(secret) < 16 {
		return fmt.Errorf("使用 DERP 中继时，网络密钥至少需要 16 个字节（UTF-8）")
	}
	return nil
}

// FormFromToml 把 TOML 解析为表单模型。缺失字段取合理默认值；
// 表单未建模的字段不在此结构里，但它们仍保留在原始 TOML 中（见 BuildFormToml）。
func FormFromToml(name, content string) (FormConfig, error) {
	m, err := ParseTomlMap(content)
	if err != nil {
		return FormConfig{}, err
	}
	// 以默认表单为底（含默认 flags 与门户默认监听），再逐项覆盖 TOML 中已有的值。
	f := DefaultFormConfig("")
	f.Name = name
	f.Hostname = asString(m["hostname"])

	ni := asMap(m["network_identity"])
	if ni != nil {
		f.NetworkName = asString(ni["network_name"])
		f.NetworkSecret = asString(ni["network_secret"])
	}
	f.DHCP, f.DHCPCIDR = parseDHCPConfig(m["dhcp"])
	f.IPv4 = asString(m["ipv4"])
	f.IPv6 = asString(m["ipv6"])
	f.DHCPv6, f.DHCPv6CIDR = parseDHCPConfig(m["dhcpv6"])
	f.Peers = parsePeers(m["peer"])
	f.Listeners = asStringList(m["listeners"])
	f.ProxyNetworks = parseProxyNetworks(m["proxy_network"])
	f.PortForwards = parsePortForwards(m["port_forward"])

	f.Flags = parseFlagsForm(asMap(m["flags"]))

	// [secure_mode] 不在表单展示，TOML 内容由 existing 原样保留；
	// 这里只识别“凭证接入”（无网络密钥且启用私钥）与显式关闭安全模式，设置只读标记供启动/表单校验使用。
	if sec := asMap(m["secure_mode"]); sec != nil {
		enabled := asBool(sec["enabled"], false)
		if enabled && asString(sec["local_private_key"]) != "" && f.NetworkSecret == "" {
			f.CredentialMode = true
		}
		if !enabled {
			f.SecureModeDisabled = true
		}
	}

	// [vpn_portal_config]：区分 v2.7 新结构（clients）与旧结构（client_cidr）。
	if wg := asMap(m["vpn_portal_config"]); wg != nil {
		_, hasLegacy := wg["client_cidr"]
		enabled := asBool(wg["enabled"], hasLegacy || len(wg) > 0)
		if raw, ok := wg["enabled"]; ok {
			enabled = asBool(raw, enabled)
		}
		f.WG = WGForm{
			Enabled:    enabled,
			Listen:     asString(wg["wireguard_listen"]),
			PrivateKey: asString(wg["wireguard_private_key"]),
			Legacy:     hasLegacy,
		}
		if arr, ok := wg["clients"].([]any); ok {
			for _, item := range arr {
				cm := asMap(item)
				if cm == nil {
					continue
				}
				client := WGClient{Name: asString(cm["name"]), VirtualIP: asString(cm["virtual_ip"])}
				if groups := asStringList(cm["groups"]); len(groups) > 0 {
					client.Groups = groups
				}
				if client.Name == "" && client.VirtualIP == "" {
					continue
				}
				f.WG.Clients = append(f.WG.Clients, client)
			}
		}
	}
	return f, nil
}

// BuildFormToml 把表单模型合并回 TOML 文本。
// 以现有 TOML（existing）为底，保留表单未建模的顶层键/子表与 peer/proxy 的额外字段；
// 仅覆盖表单管理的键，并清理空值。existing 为 nil 时表示新建配置。
func BuildFormToml(name string, form FormConfig, existing map[string]any) (string, error) {
	// 网络名与密钥均为空时仍允许保存草稿；只有密钥时无法生成有效身份表，
	// 预览和保存都要明确提示，避免用户切换编辑模式后丢失已填写的密钥。
	if form.NetworkName == "" && form.NetworkSecret != "" {
		return "", fmt.Errorf("已填写网络密钥，请先填写网络名称，或清空密钥后再继续")
	}
	data := map[string]any{}
	for k, v := range existing {
		data[k] = v
	}
	// socks5_proxy 不在表单展示；若高级 TOML 按官方命令行文档写成纯端口（如 "1080"），
	// 表单保存时规范成 URL，避免内核解析失败。
	if raw, ok := data["socks5_proxy"].(string); ok {
		if s := strings.TrimSpace(raw); s != "" && isDigits(s) {
			data["socks5_proxy"] = "socks5://0.0.0.0:" + s
		}
	}

	// 网络身份：network_name 为空时不写空表（内核会拒绝缺字段的 [network_identity]）。
	if form.NetworkName != "" {
		ni := map[string]any{}
		for k, v := range asMap(existing["network_identity"]) {
			ni[k] = v
		}
		ni["network_name"] = form.NetworkName
		if form.NetworkSecret != "" {
			ni["network_secret"] = form.NetworkSecret
		} else {
			delete(ni, "network_secret")
		}
		data["network_identity"] = ni
	} else {
		delete(data, "network_identity")
	}

	if form.Hostname != "" {
		data["hostname"] = form.Hostname
	} else {
		delete(data, "hostname")
	}

	writeDHCPConfig(data, "dhcp", form.DHCP, form.DHCPCIDR, true)
	if !form.DHCP && form.IPv4 != "" {
		data["ipv4"] = form.IPv4
	} else {
		delete(data, "ipv4")
	}
	// 自动分配 IPv6（DHCPv6）开启时由内核自动分配地址，不写入手动指定的 ipv6（与 IPv4 的 DHCP 逻辑一致）。
	if !form.DHCPv6 && form.IPv6 != "" {
		data["ipv6"] = form.IPv6
	} else {
		delete(data, "ipv6")
	}
	writeDHCPConfig(data, "dhcpv6", form.DHCPv6, form.DHCPv6CIDR, false)

	// 对端节点：[[peer]] uri = "..."，并保留同 URI 的额外字段（如 peer_public_key）。
	if len(form.Peers) > 0 {
		extra := peerExtras(existing["peer"])
		peers := make([]map[string]any, 0, len(form.Peers))
		for _, uri := range form.Peers {
			entry := map[string]any{"uri": uri}
			if old, ok := extra[uri]; ok {
				for k, v := range old {
					if k != "uri" {
						entry[k] = v
					}
				}
			}
			peers = append(peers, entry)
		}
		data["peer"] = peers
	} else {
		delete(data, "peer")
	}

	if len(form.Listeners) > 0 {
		listeners := make([]string, len(form.Listeners))
		copy(listeners, form.Listeners)
		data["listeners"] = listeners
	} else {
		delete(data, "listeners")
	}

	// 子网代理：[[proxy_network]] cidr / mapped_cidr，并保留同 CIDR 的额外字段（如 allow）。
	if len(form.ProxyNetworks) > 0 {
		extra := proxyExtras(existing["proxy_network"])
		proxies := make([]map[string]any, 0, len(form.ProxyNetworks))
		for _, item := range form.ProxyNetworks {
			parts := strings.Split(item, "->")
			cidr := strings.TrimSpace(parts[0])
			entry := map[string]any{"cidr": cidr}
			if old, ok := extra[cidr]; ok {
				for k, v := range old {
					if k != "cidr" && k != "mapped_cidr" {
						entry[k] = v
					}
				}
			}
			if len(parts) == 2 {
				entry["mapped_cidr"] = strings.TrimSpace(parts[1])
			}
			proxies = append(proxies, entry)
		}
		data["proxy_network"] = proxies
	} else {
		delete(data, "proxy_network")
	}

	// flags：保留已有的未知 flag（如 p2p_only、data_compress_algo），再写入表单开关。
	// 端口转发：[[port_forward]] proto / bind_addr / dst_addr；保留同规则已有的额外字段。
	if len(form.PortForwards) > 0 {
		extra := portForwardExtras(existing["port_forward"])
		forwards := make([]map[string]any, 0, len(form.PortForwards))
		for _, pf := range form.PortForwards {
			entry := map[string]any{
				"proto":     strings.ToLower(pf.Proto),
				"bind_addr": pf.BindAddr,
				"dst_addr":  pf.DstAddr,
			}
			// 备注由表单管理，为空时不写出该字段
			if comment := strings.TrimSpace(pf.Comment); comment != "" {
				entry["comment"] = comment
			}
			key := strings.ToLower(pf.Proto) + "|" + pf.BindAddr + "|" + pf.DstAddr
			if old, ok := extra[key]; ok {
				for k, v := range old {
					if k != "proto" && k != "bind_addr" && k != "dst_addr" && k != "comment" {
						entry[k] = v
					}
				}
			}
			forwards = append(forwards, entry)
		}
		data["port_forward"] = forwards
	} else {
		delete(data, "port_forward")
	}

	flags := map[string]any{}
	for k, v := range asMap(existing["flags"]) {
		flags[k] = v
	}
	applyFlagsToMap(flags, form.Flags)
	data["flags"] = flags

	// WireGuard 门户（v2.7 新结构）。
	if err := applyWGToMap(data, existing, form.WG); err != nil {
		return "", err
	}

	out, err := toml.Marshal(data)
	if err != nil {
		return "", fmt.Errorf("生成 TOML 失败：%v", err)
	}
	text := string(out)
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	return text, nil
}

// applyWGToMap 把 WireGuard 门户表单写入 data（就地修改）。
func applyWGToMap(data, existing map[string]any, wg WGForm) error {
	if wg.Legacy {
		// 表单保存会把旧结构迁移为新结构，直接丢弃旧字段。
	}
	// 仅当实际启用、已配置私钥或客户端时才保留 vpn_portal_config；
	// 单纯默认的监听地址（0.0.0.0:11013）不应让新建配置凭空多出一张表。
	anySet := wg.Enabled || wg.PrivateKey != "" || len(wg.Clients) > 0
	if !anySet {
		delete(data, "vpn_portal_config")
		return nil
	}
	portal := map[string]any{}
	old := asMap(existing["vpn_portal_config"])
	for k, v := range old {
		portal[k] = v
	}
	// 旧结构字段必须移除，否则内核拒绝启动。
	delete(portal, "client_cidr")

	portal["enabled"] = wg.Enabled
	portal["wireguard_listen"] = wg.Listen
	if wg.PrivateKey != "" {
		portal["wireguard_private_key"] = wg.PrivateKey
	} else {
		delete(portal, "wireguard_private_key")
	}

	oldGroups := wgClientGroups(old)
	if len(wg.Clients) > 0 {
		clients := make([]map[string]any, 0, len(wg.Clients))
		for _, c := range wg.Clients {
			entry := map[string]any{"name": c.Name, "virtual_ip": c.VirtualIP}
			// 表单显式清空 groups 时不再保留旧分组；未提供 groups 字段（如旧调用）时沿用旧值。
			if c.Groups != nil {
				if len(c.Groups) > 0 {
					entry["groups"] = c.Groups
				}
			} else if len(oldGroups[c.Name]) > 0 {
				entry["groups"] = oldGroups[c.Name]
			}
			clients = append(clients, entry)
		}
		portal["clients"] = clients
	} else {
		delete(portal, "clients")
	}
	data["vpn_portal_config"] = portal
	return nil
}

// wgClientGroups 提取旧 TOML 中各客户端的 groups（表单不编辑 groups，保存时按名称保留）。
func wgClientGroups(oldWG map[string]any) map[string][]any {
	out := map[string][]any{}
	arr, ok := oldWG["clients"].([]any)
	if !ok {
		return out
	}
	for _, item := range arr {
		cm := asMap(item)
		if cm == nil {
			continue
		}
		name := asString(cm["name"])
		if name == "" {
			continue
		}
		if groups, ok := cm["groups"].([]any); ok && len(groups) > 0 {
			out[name] = groups
		}
	}
	return out
}

// parseDHCPConfig 解析 TOML 的 dhcp/dhcpv6：支持 bool 或 IPv4/IPv6 CIDR 字符串。
func parseDHCPConfig(v any) (bool, string) {
	switch x := v.(type) {
	case bool:
		return x, ""
	case string:
		s := strings.TrimSpace(x)
		if s == "" {
			return false, ""
		}
		return true, s
	default:
		return false, ""
	}
}

// writeDHCPConfig 把 DHCP 开关与可选自定义网段写回 TOML。
// alwaysWriteFalse 为 true 时关闭也写出 false（dhcp 保持原有行为）；否则关闭时删除键使用内核默认值。
func writeDHCPConfig(data map[string]any, key string, enabled bool, cidr string, alwaysWriteFalse bool) {
	if enabled {
		if c := strings.TrimSpace(cidr); c != "" {
			data[key] = c
		} else {
			data[key] = true
		}
		return
	}
	if alwaysWriteFalse {
		data[key] = false
	} else {
		delete(data, key)
	}
}

// parseFlagsForm 把 TOML [flags] 解析为表单模型；缺失项按表单默认值补齐
// （正向优化开关默认启用，限制/禁用类开关默认关闭，与 DefaultFormConfig 保持一致）。
func parseFlagsForm(fl map[string]any) FlagsForm {
	if fl == nil {
		fl = map[string]any{}
	}
	return FlagsForm{
		LatencyFirst:           asBool(fl["latency_first"], true),
		MultiThread:            asBool(fl["multi_thread"], true),
		PrivateMode:            asBool(fl["private_mode"], true),
		EnableEncryption:       asBool(fl["enable_encryption"], true),
		NoTun:                  asBool(fl["no_tun"], false),
		AcceptDNS:              asBool(fl["accept_dns"], false),
		EnableIPv6:             asBool(fl["enable_ipv6"], true),
		BindDevice:             asBool(fl["bind_device"], true),
		DisableP2P:             asBool(fl["disable_p2p"], false),
		P2POnly:                asBool(fl["p2p_only"], false),
		LazyP2P:                asBool(fl["lazy_p2p"], false),
		NeedP2P:                asBool(fl["need_p2p"], false),
		DisableUPNP:            asBool(fl["disable_upnp"], false),
		DisableTCPHolePunching: asBool(fl["disable_tcp_hole_punching"], false),
		DisableUDPHolePunching: asBool(fl["disable_udp_hole_punching"], false),
		DisableSymHolePunching: asBool(fl["disable_sym_hole_punching"], false),
		EnableExitNode:         asBool(fl["enable_exit_node"], false),
		EnableKCPProxy:         asBool(fl["enable_kcp_proxy"], true),
		EnableQUICProxy:        asBool(fl["enable_quic_proxy"], true),
		EnableUDPFEC:           asBool(fl["enable_udp_fec"], true),
	}
}

// applyFlagsToMap 把表单 flags 写入 flags 表（就地修改），未建模的旧键保持不动。
func applyFlagsToMap(flags map[string]any, f FlagsForm) {
	setBool := func(key string, val bool) { flags[key] = val }
	setBool("latency_first", f.LatencyFirst)
	setBool("multi_thread", f.MultiThread)
	setBool("private_mode", f.PrivateMode)
	setBool("enable_encryption", f.EnableEncryption)
	setBool("no_tun", f.NoTun)
	setBool("accept_dns", f.AcceptDNS)
	setBool("enable_ipv6", f.EnableIPv6)
	setBool("bind_device", f.BindDevice)
	setBool("disable_p2p", f.DisableP2P)
	setBool("p2p_only", f.P2POnly)
	setBool("lazy_p2p", f.LazyP2P)
	setBool("need_p2p", f.NeedP2P)
	setBool("disable_upnp", f.DisableUPNP)
	setBool("disable_tcp_hole_punching", f.DisableTCPHolePunching)
	setBool("disable_udp_hole_punching", f.DisableUDPHolePunching)
	setBool("disable_sym_hole_punching", f.DisableSymHolePunching)
	setBool("enable_exit_node", f.EnableExitNode)
	setBool("enable_kcp_proxy", f.EnableKCPProxy)
	setBool("enable_quic_proxy", f.EnableQUICProxy)
	setBool("enable_udp_fec", f.EnableUDPFEC)
}

func peerExtras(v any) map[string]map[string]any {
	out := map[string]map[string]any{}
	arr, ok := v.([]any)
	if !ok {
		return out
	}
	for _, item := range arr {
		pm := asMap(item)
		if pm == nil {
			continue
		}
		if uri := asString(pm["uri"]); uri != "" {
			out[uri] = pm
		}
	}
	return out
}

func proxyExtras(v any) map[string]map[string]any {
	out := map[string]map[string]any{}
	arr, ok := v.([]any)
	if !ok {
		return out
	}
	for _, item := range arr {
		pm := asMap(item)
		if pm == nil {
			continue
		}
		if cidr := asString(pm["cidr"]); cidr != "" {
			out[cidr] = pm
		}
	}
	return out
}

func parsePeers(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		switch val := item.(type) {
		case string:
			if val != "" {
				out = append(out, val)
			}
		case map[string]any:
			if uri := asString(val["uri"]); uri != "" {
				out = append(out, uri)
			}
		}
	}
	return out
}

func parseProxyNetworks(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		switch val := item.(type) {
		case string:
			if val != "" {
				out = append(out, val)
			}
		case map[string]any:
			cidr := asString(val["cidr"])
			if cidr == "" {
				continue
			}
			if mapped := asString(val["mapped_cidr"]); mapped != "" {
				out = append(out, cidr+"->"+mapped)
			} else {
				out = append(out, cidr)
			}
		}
	}
	return out
}

// parsePortForwards 解析 TOML 的 [[port_forward]] 列表为结构化规则。
func parsePortForwards(v any) []PortForward {
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]PortForward, 0, len(arr))
	for _, item := range arr {
		pm := asMap(item)
		if pm == nil {
			continue
		}
		pf := PortForward{
			Proto:    asString(pm["proto"]),
			BindAddr: asString(pm["bind_addr"]),
			DstAddr:  asString(pm["dst_addr"]),
			Comment:  asString(pm["comment"]),
		}
		if pf.Proto == "" && pf.BindAddr == "" && pf.DstAddr == "" {
			continue
		}
		out = append(out, pf)
	}
	return out
}

// portForwardExtras 按「协议|bind|dst」索引旧规则，便于保存时保留额外字段（如 comment）。
func portForwardExtras(v any) map[string]map[string]any {
	out := map[string]map[string]any{}
	arr, ok := v.([]any)
	if !ok {
		return out
	}
	for _, item := range arr {
		pm := asMap(item)
		if pm == nil {
			continue
		}
		proto := strings.ToLower(asString(pm["proto"]))
		bind := asString(pm["bind_addr"])
		dst := asString(pm["dst_addr"])
		if proto == "" || bind == "" || dst == "" {
			continue
		}
		out[proto+"|"+bind+"|"+dst] = pm
	}
	return out
}

// asMap 安全地把任意值转为 map[string]any；不是表时返回 nil。
func asMap(v any) map[string]any {
	if m, ok := v.(map[string]any); ok {
		return m
	}
	return nil
}

func asString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

func asBool(v any, def bool) bool {
	if b, ok := v.(bool); ok {
		return b
	}
	return def
}

func asStringList(v any) []string {
	arr, ok := v.([]any)
	if !ok {
		if ss, ok := v.([]string); ok {
			out := make([]string, len(ss))
			copy(out, ss)
			return out
		}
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
