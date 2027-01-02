package api

import (
	"net/http"
	"net/url"
)

// updateProxyFunc 返回更新相关 HTTP 请求使用的代理选择函数。
// 默认读取 HTTPS_PROXY / HTTP_PROXY 等环境变量；Windows 上额外支持系统代理设置。
func updateProxyFunc() func(*http.Request) (*url.URL, error) {
	if fn := systemProxyFunc(); fn != nil {
		return fn
	}
	return http.ProxyFromEnvironment
}
