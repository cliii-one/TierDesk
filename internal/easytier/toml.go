package easytier

import (
	"fmt"
	"math"
	"strconv"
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
	// 以默认表单为底（含默认 flags 与门户默认监听），再逐项覆盖 TOML 中已有的值。
	f := DefaultFormConfig("")
	f.Name = name
	f.Hostname = asString(m["hostname"])
	f.InstanceName = asString(m["instance_name"])
	f.Netns = asString(m["netns"])

	ni := asMap(m["network_identity"])
	if ni != nil {
		f.NetworkName = asString(ni["network_name"])
		f.NetworkSecret = asString(ni["network_secret"])
	}
	f.DHCP, f.DHCPCIDR = parseDHCPConfig(m["dhcp"])
	f.IPv4 = asString(m["ipv4"])
	f.IPv6 = asString(m["ipv6"])
	f.DHCPv6, f.DHCPv6CIDR = parseDHCPConfig(m["dhcpv6"])
	f.IPv6PublicAddrProvider = asBool(m["ipv6_public_addr_provider"], false)
	f.IPv6PublicAddrAuto = asBool(m["ipv6_public_addr_auto"], false)
	f.IPv6PublicAddrPrefix = asString(m["ipv6_public_addr_prefix"])
	f.Peers = parsePeers(m["peer"])
	f.Listeners = asStringList(m["listeners"])
	f.MappedListeners = asStringList(m["mapped_listeners"])
	f.ProxyNetworks = parseProxyNetworks(m["proxy_network"])
	f.ExitNodes = asStringList(m["exit_nodes"])
	f.Routes = asStringList(m["routes"])
	f.Socks5Proxy = normalizeSocks5Proxy(asString(m["socks5_proxy"]))
	f.PortForwards = parsePortForwards(m["port_forward"])
	f.TCPWhitelist = asStringList(m["tcp_whitelist"])
	f.UDPWhitelist = asStringList(m["udp_whitelist"])
	f.StunServers = asStringList(m["stun_servers"])
	f.TCPStunServers = asStringList(m["tcp_stun_servers"])
	f.StunServersV6 = asStringList(m["stun_servers_v6"])

	f.Flags = parseFlagsForm(asMap(m["flags"]))

	// [secure_mode]：网络密钥为空且已启用私钥时视为凭证接入（与官方 GUI 的 credential_secret 一致）。
	if sec := asMap(m["secure_mode"]); sec != nil {
		enabled := asBool(sec["enabled"], false)
		priv := asString(sec["local_private_key"])
		pub := asString(sec["local_public_key"])
		if f.NetworkSecret == "" && enabled && priv != "" {
			f.CredentialSecret = priv
			f.Secure = SecureForm{Enabled: true, LocalPublicKey: pub}
		} else {
			f.Secure = SecureForm{Enabled: enabled, LocalPrivateKey: priv, LocalPublicKey: pub}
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

	// 网络身份：network_name 为空时不写空表（内核会拒绝缺字段的 [network_identity]）。
	// 凭证接入时 network_secret 不写出（内核按 secure_mode 凭证模式处理）。
	if form.NetworkName != "" {
		ni := map[string]any{}
		for k, v := range asMap(existing["network_identity"]) {
			ni[k] = v
		}
		ni["network_name"] = form.NetworkName
		if form.CredentialSecret == "" && form.NetworkSecret != "" {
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

	if form.InstanceName != "" {
		data["instance_name"] = form.InstanceName
	} else {
		delete(data, "instance_name")
	}
	if form.Netns != "" {
		data["netns"] = form.Netns
	} else {
		delete(data, "netns")
	}

	writeDHCPConfig(data, "dhcp", form.DHCP, form.DHCPCIDR, true)
	if !form.DHCP && form.IPv4 != "" {
		data["ipv4"] = form.IPv4
	} else {
		delete(data, "ipv4")
	}
	if form.IPv6 != "" {
		data["ipv6"] = form.IPv6
	} else {
		delete(data, "ipv6")
	}
	writeDHCPConfig(data, "dhcpv6", form.DHCPv6, form.DHCPv6CIDR, false)
	writeOptionalBool(data, "ipv6_public_addr_provider", form.IPv6PublicAddrProvider)
	writeOptionalBool(data, "ipv6_public_addr_auto", form.IPv6PublicAddrAuto)
	if form.IPv6PublicAddrPrefix != "" {
		data["ipv6_public_addr_prefix"] = form.IPv6PublicAddrPrefix
	} else {
		delete(data, "ipv6_public_addr_prefix")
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
	writeStringList(data, "mapped_listeners", form.MappedListeners)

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
	writeStringList(data, "exit_nodes", form.ExitNodes)
	writeStringList(data, "routes", form.Routes)
	if form.Socks5Proxy != "" {
		data["socks5_proxy"] = form.Socks5Proxy
	} else {
		delete(data, "socks5_proxy")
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

	writeStringList(data, "tcp_whitelist", form.TCPWhitelist)
	writeStringList(data, "udp_whitelist", form.UDPWhitelist)
	writeStringList(data, "stun_servers", form.StunServers)
	writeStringList(data, "tcp_stun_servers", form.TCPStunServers)
	writeStringList(data, "stun_servers_v6", form.StunServersV6)

	applySecureToMap(data, existing, form)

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

func writeOptionalBool(data map[string]any, key string, val bool) {
	if val {
		data[key] = true
	} else {
		delete(data, key)
	}
}

func writeStringList(data map[string]any, key string, list []string) {
	if len(list) == 0 {
		delete(data, key)
		return
	}
	out := make([]string, len(list))
	copy(out, list)
	data[key] = out
}

// asStringDefault 读取字符串值：键不存在或类型不是字符串时返回默认值，显式空串保留空串。
func asStringDefault(v any, def string) string {
	if v == nil {
		return def
	}
	if s, ok := v.(string); ok {
		return s
	}
	return def
}

// asDecimalString 把 TOML 中的整数（int64/uint64/float64）或字符串转成表单使用的十进制字符串。
func asDecimalString(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case int:
		return strconv.Itoa(x)
	case uint64:
		return strconv.FormatUint(x, 10)
	case float64:
		if x == math.Trunc(x) {
			return strconv.FormatFloat(x, 'f', 0, 64)
		}
		return ""
	default:
		return ""
	}
}

// parseFlagsForm 把 TOML [flags] 解析为表单模型；缺失项按内核默认值补齐。
func parseFlagsForm(fl map[string]any) FlagsForm {
	if fl == nil {
		fl = map[string]any{}
	}
	return FlagsForm{
		LatencyFirst:                  asBool(fl["latency_first"], false),
		MultiThread:                   asBool(fl["multi_thread"], false),
		PrivateMode:                   asBool(fl["private_mode"], false),
		EnableEncryption:              asBool(fl["enable_encryption"], true),
		NoTun:                         asBool(fl["no_tun"], false),
		AcceptDNS:                     asBool(fl["accept_dns"], false),
		EnableIPv6:                    asBool(fl["enable_ipv6"], true),
		BindDevice:                    asBool(fl["bind_device"], true),
		UseSmoltcp:                    asBool(fl["use_smoltcp"], false),
		DisableP2P:                    asBool(fl["disable_p2p"], false),
		P2POnly:                       asBool(fl["p2p_only"], false),
		LazyP2P:                       asBool(fl["lazy_p2p"], false),
		NeedP2P:                       asBool(fl["need_p2p"], false),
		DisableUPNP:                   asBool(fl["disable_upnp"], false),
		DisableTCPHolePunching:        asBool(fl["disable_tcp_hole_punching"], false),
		DisableUDPHolePunching:        asBool(fl["disable_udp_hole_punching"], false),
		DisableSymHolePunching:        asBool(fl["disable_sym_hole_punching"], false),
		EnableUDPBroadcastRelay:       asBool(fl["enable_udp_broadcast_relay"], false),
		EnableExitNode:                asBool(fl["enable_exit_node"], false),
		DisableRelayData:              asBool(fl["disable_relay_data"], false),
		RelayAllPeerRPC:               asBool(fl["relay_all_peer_rpc"], false),
		PreferPeerRelay:               asBool(fl["prefer_peer_relay"], false),
		EnableRelayForeignNetworkKCP:  asBool(fl["enable_relay_foreign_network_kcp"], false),
		EnableRelayForeignNetworkQUIC: asBool(fl["enable_relay_foreign_network_quic"], false),
		ProxyForwardBySystem:          asBool(fl["proxy_forward_by_system"], false),
		EnableKCPProxy:                asBool(fl["enable_kcp_proxy"], false),
		DisableKCPInput:               asBool(fl["disable_kcp_input"], false),
		DisableRelayKCP:               asBool(fl["disable_relay_kcp"], false),
		EnableQUICProxy:               asBool(fl["enable_quic_proxy"], false),
		DisableQUICInput:              asBool(fl["disable_quic_input"], false),
		DisableRelayQUIC:              asBool(fl["disable_relay_quic"], false),
		EnableUDPFEC:                  asBool(fl["enable_udp_fec"], false),
		EnableUDPFECKCP:               asBool(fl["enable_udp_fec_kcp"], false),
		EnableUDPFECQUIC:              asBool(fl["enable_udp_fec_quic"], false),
		DefaultProtocol:               asStringDefault(fl["default_protocol"], "tcp"),
		DevName:                       asString(fl["dev_name"]),
		MTU:                           asDecimalString(fl["mtu"]),
		RelayNetworkWhitelist:         asStringDefault(fl["relay_network_whitelist"], "*"),
		DataCompressAlgo:              asStringDefault(fl["data_compress_algo"], "None"),
		EncryptionAlgorithm:           asStringDefault(fl["encryption_algorithm"], "aes-gcm"),
		ForeignRelayBpsLimit:          asDecimalString(fl["foreign_relay_bps_limit"]),
		MultiThreadCount:              asDecimalString(fl["multi_thread_count"]),
		InstanceRecvBpsLimit:          asDecimalString(fl["instance_recv_bps_limit"]),
		SocketMark:                    asDecimalString(fl["socket_mark"]),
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
	setBool("use_smoltcp", f.UseSmoltcp)
	setBool("disable_p2p", f.DisableP2P)
	setBool("p2p_only", f.P2POnly)
	setBool("lazy_p2p", f.LazyP2P)
	setBool("need_p2p", f.NeedP2P)
	setBool("disable_upnp", f.DisableUPNP)
	setBool("disable_tcp_hole_punching", f.DisableTCPHolePunching)
	setBool("disable_udp_hole_punching", f.DisableUDPHolePunching)
	setBool("disable_sym_hole_punching", f.DisableSymHolePunching)
	setBool("enable_udp_broadcast_relay", f.EnableUDPBroadcastRelay)
	setBool("enable_exit_node", f.EnableExitNode)
	setBool("disable_relay_data", f.DisableRelayData)
	setBool("relay_all_peer_rpc", f.RelayAllPeerRPC)
	setBool("prefer_peer_relay", f.PreferPeerRelay)
	setBool("enable_relay_foreign_network_kcp", f.EnableRelayForeignNetworkKCP)
	setBool("enable_relay_foreign_network_quic", f.EnableRelayForeignNetworkQUIC)
	setBool("proxy_forward_by_system", f.ProxyForwardBySystem)
	setBool("enable_kcp_proxy", f.EnableKCPProxy)
	setBool("disable_kcp_input", f.DisableKCPInput)
	setBool("disable_relay_kcp", f.DisableRelayKCP)
	setBool("enable_quic_proxy", f.EnableQUICProxy)
	setBool("disable_quic_input", f.DisableQUICInput)
	setBool("disable_relay_quic", f.DisableRelayQUIC)
	setBool("enable_udp_fec", f.EnableUDPFEC)
	setBool("enable_udp_fec_kcp", f.EnableUDPFECKCP)
	setBool("enable_udp_fec_quic", f.EnableUDPFECQUIC)

	setStringOrDelete := func(key, val string) {
		if val == "" {
			delete(flags, key)
		} else {
			flags[key] = val
		}
	}
	setStringOrDelete("default_protocol", f.DefaultProtocol)
	setStringOrDelete("dev_name", f.DevName)
	setStringOrDelete("data_compress_algo", f.DataCompressAlgo)
	setStringOrDelete("encryption_algorithm", f.EncryptionAlgorithm)
	// 允许显式空串（例如关闭中继白名单），因此始终写出。
	flags["relay_network_whitelist"] = f.RelayNetworkWhitelist

	setNumeric := func(key, raw string) {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			delete(flags, key)
			return
		}
		if n, err := strconv.ParseInt(raw, 10, 64); err == nil && n >= 0 {
			flags[key] = n
			return
		}
		if _, err := strconv.ParseUint(raw, 10, 64); err == nil {
			// 超过 int64 的 u64（如 bps 上限）以字符串写出，内核支持该写法。
			flags[key] = raw
			return
		}
		// 预览阶段允许尚未填完整的值，写字符串交给保存校验。
		flags[key] = raw
	}
	setNumeric("mtu", f.MTU)
	setNumeric("foreign_relay_bps_limit", f.ForeignRelayBpsLimit)
	setNumeric("multi_thread_count", f.MultiThreadCount)
	setNumeric("instance_recv_bps_limit", f.InstanceRecvBpsLimit)
	setNumeric("socket_mark", f.SocketMark)
}

// applySecureToMap 把 [secure_mode] 写入 data。凭证接入时以凭证密钥作为本地私钥并启用安全模式。
func applySecureToMap(data, existing map[string]any, f FormConfig) {
	priv := f.Secure.LocalPrivateKey
	enabled := f.Secure.Enabled
	if f.CredentialSecret != "" {
		priv = f.CredentialSecret
		enabled = true
	}
	pub := f.Secure.LocalPublicKey
	if !enabled && priv == "" && pub == "" {
		delete(data, "secure_mode")
		return
	}
	sec := map[string]any{}
	for k, v := range asMap(existing["secure_mode"]) {
		sec[k] = v
	}
	sec["enabled"] = enabled
	if priv != "" {
		sec["local_private_key"] = priv
	} else {
		delete(sec, "local_private_key")
	}
	if pub != "" {
		sec["local_public_key"] = pub
	} else {
		delete(sec, "local_public_key")
	}
	data["secure_mode"] = sec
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
