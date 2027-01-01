package easytier

import (
	"fmt"
	"strings"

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
	return nil
}

// FormFromToml 把 TOML 解析为表单模型。缺失字段取合理默认值；
// 表单未建模的字段不在此结构里，但它们仍保留在原始 TOML 中（见 BuildFormToml）。
func FormFromToml(name, content string) (FormConfig, error) {
	m, err := ParseTomlMap(content)
	if err != nil {
		return FormConfig{}, err
	}
	// 未配置门户时也要提供真正的默认监听值，不能只在输入框显示占位文字。
	// 已有门户表在下方整体覆盖，显式配置的地址和空值均保持原样。
	f := FormConfig{Name: name, WG: DefaultFormConfig("").WG}
	f.Hostname = asString(m["hostname"])

	ni := asMap(m["network_identity"])
	if ni != nil {
		f.NetworkName = asString(ni["network_name"])
		f.NetworkSecret = asString(ni["network_secret"])
	}
	f.DHCP = asBool(m["dhcp"], false)
	f.IPv4 = asString(m["ipv4"])
	f.Peers = parsePeers(m["peer"])
	f.Listeners = asStringList(m["listeners"])
	f.ProxyNetworks = parseProxyNetworks(m["proxy_network"])
	f.PortForwards = parsePortForwards(m["port_forward"])

	fl := asMap(m["flags"])
	f.Flags = FlagsForm{
		LatencyFirst:     asBool(fl["latency_first"], false),
		MultiThread:      asBool(fl["multi_thread"], false),
		PrivateMode:      asBool(fl["private_mode"], false),
		EnableEncryption: asBool(fl["enable_encryption"], true),
		NoTun:            asBool(fl["no_tun"], false),
		AcceptDNS:        asBool(fl["accept_dns"], false),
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

	// 网络身份：network_name 为空时不写空表（内核会拒绝缺字段的 [network_identity]）。
	if form.NetworkName != "" {
		ni := map[string]any{"network_name": form.NetworkName}
		if form.NetworkSecret != "" {
			ni["network_secret"] = form.NetworkSecret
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

	data["dhcp"] = form.DHCP
	if !form.DHCP && form.IPv4 != "" {
		data["ipv4"] = form.IPv4
	} else {
		delete(data, "ipv4")
	}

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

	// flags：保留已有的未知 flag（如 p2p_only、data_compress_algo），再写入表单开关。
	flags := map[string]any{}
	for k, v := range asMap(existing["flags"]) {
		flags[k] = v
	}
	flags["latency_first"] = form.Flags.LatencyFirst
	flags["multi_thread"] = form.Flags.MultiThread
	flags["private_mode"] = form.Flags.PrivateMode
	flags["enable_encryption"] = form.Flags.EnableEncryption
	flags["no_tun"] = form.Flags.NoTun
	flags["accept_dns"] = form.Flags.AcceptDNS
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
			if len(oldGroups[c.Name]) > 0 {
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
