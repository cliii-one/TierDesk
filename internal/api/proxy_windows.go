//go:build windows

package api

import (
	"net/http"
	"net/url"
	"os"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// internetSettingsKey 是 Windows「Internet 选项」代理配置所在注册表位置。
const internetSettingsKey = `Software\Microsoft\Windows\CurrentVersion\Internet Settings`

// envProxySet 判断是否已通过环境变量显式配置代理（优先级高于系统代理）。
func envProxySet() bool {
	for _, k := range []string{"HTTPS_PROXY", "https_proxy", "HTTP_PROXY", "http_proxy", "ALL_PROXY", "all_proxy"} {
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return true
		}
	}
	return false
}

// systemProxyFunc 读取 Windows 系统代理（设置 → 网络和 Internet → 代理）。
// Go 默认的 http.ProxyFromEnvironment 只认环境变量、不读系统代理，因此这里补充读取注册表，
// 让启用了系统代理（如代理软件）的 Windows 也能正常下载更新。
func systemProxyFunc() func(*http.Request) (*url.URL, error) {
	if envProxySet() {
		return nil // 交给 http.ProxyFromEnvironment 处理环境变量代理
	}
	proxyURL, bypass := readWindowsSystemProxy()
	if proxyURL == nil {
		return nil
	}
	return func(req *http.Request) (*url.URL, error) {
		if hostBypassed(req.URL.Hostname(), bypass) {
			return nil, nil
		}
		return proxyURL, nil
	}
}

// readWindowsSystemProxy 从注册表读取已启用的系统代理地址与绕过列表。
func readWindowsSystemProxy() (*url.URL, []string) {
	k, err := registry.OpenKey(registry.CURRENT_USER, internetSettingsKey, registry.QUERY_VALUE)
	if err != nil {
		return nil, nil
	}
	defer func() { _ = k.Close() }()

	enabled, _, err := k.GetIntegerValue("ProxyEnable")
	if err != nil || enabled == 0 {
		return nil, nil
	}
	server, _, err := k.GetStringValue("ProxyServer")
	if err != nil || strings.TrimSpace(server) == "" {
		return nil, nil
	}
	proxyURL := parseWindowsProxyServer(server)
	if proxyURL == nil {
		return nil, nil
	}
	var bypass []string
	if raw, _, err := k.GetStringValue("ProxyOverride"); err == nil && strings.TrimSpace(raw) != "" {
		for _, item := range strings.Split(raw, ";") {
			if item = strings.TrimSpace(item); item != "" {
				bypass = append(bypass, item)
			}
		}
	}
	return proxyURL, bypass
}
