package api

import (
	"net/url"
	"strings"
)

// parseWindowsProxyServer 解析 Windows 系统代理的 ProxyServer 值：
//   - "host:port" 形式，供 HTTP/HTTPS 共用；
//   - "http=host:port;https=host:port;socks=host:port" 分协议形式。
func parseWindowsProxyServer(raw string) *url.URL {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	value := raw
	if strings.Contains(raw, "=") {
		var httpVal, httpsVal, socksVal string
		for _, part := range strings.Split(raw, ";") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			kv := strings.SplitN(part, "=", 2)
			if len(kv) != 2 {
				continue
			}
			key := strings.ToLower(strings.TrimSpace(kv[0]))
			val := strings.TrimSpace(kv[1])
			switch key {
			case "https":
				httpsVal = val
			case "http":
				httpVal = val
			case "socks", "socks5":
				socksVal = val
			}
		}
		switch {
		case httpsVal != "":
			value = httpsVal
		case httpVal != "":
			value = httpVal
		case socksVal != "":
			if !strings.HasPrefix(strings.ToLower(socksVal), "socks") {
				return parseProxyAddress("socks5", socksVal)
			}
			value = socksVal
		default:
			return nil
		}
	}
	if strings.Contains(value, "://") {
		u, err := url.Parse(value)
		if err != nil || u.Host == "" {
			return nil
		}
		return u
	}
	return parseProxyAddress("http", value)
}

// parseProxyAddress 给 host:port 补上协议前缀。
func parseProxyAddress(scheme, addr string) *url.URL {
	u, err := url.Parse(scheme + "://" + strings.TrimSpace(addr))
	if err != nil || u.Host == "" {
		return nil
	}
	return u
}

// hostBypassed 判断主机是否命中系统代理的绕过列表（支持 *.example.com 与 <local>）。
func hostBypassed(host string, patterns []string) bool {
	host = strings.ToLower(host)
	if host == "" {
		return false
	}
	for _, p := range patterns {
		p = strings.ToLower(strings.TrimSpace(p))
		switch {
		case p == "":
			continue
		case p == "<local>":
			if !strings.Contains(host, ".") {
				return true
			}
		case strings.HasPrefix(p, "*."):
			if base := p[2:]; host == base || strings.HasSuffix(host, "."+base) {
				return true
			}
		case strings.HasPrefix(p, "."):
			if strings.HasSuffix(host, p) || host == strings.TrimPrefix(p, ".") {
				return true
			}
		default:
			if host == p || strings.HasSuffix(host, "."+p) {
				return true
			}
		}
	}
	return false
}
