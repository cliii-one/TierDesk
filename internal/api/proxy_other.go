//go:build !windows

package api

import (
	"net/http"
	"net/url"
)

// systemProxyFunc 非 Windows 平台沿用 Go 标准的环境变量代理设置。
func systemProxyFunc() func(*http.Request) (*url.URL, error) { return nil }
