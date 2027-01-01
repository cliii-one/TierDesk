package api

import (
	"net"
	"net/http"
	"strings"

	"tierdesk/internal/easytier"
)

// 临时凭证接口：访客凭限时、可撤销的凭证接入网络，不必交出永久网络密钥。
// 生成与撤销需要管理员权限（由统一网关鉴权层保证），查询运行中实例的凭证列表。

// 有效期上下限：最短 1 分钟，最长 30 天，避免误填导致凭证几乎立刻失效或长期有效。
const (
	minCredentialTTL = 60
	maxCredentialTTL = 30 * 24 * 3600
)

// credentialRequest 是生成临时凭证的请求体。
type credentialRequest struct {
	TTLSeconds        int      `json:"ttlSeconds"`
	Groups            []string `json:"groups"`
	AllowRelay        bool     `json:"allowRelay"`
	AllowedProxyCIDRs []string `json:"allowedProxyCidrs"`
	Reusable          *bool    `json:"reusable"` // 缺省 true，可被多个访客同时使用
}

// credentialListResponse 是凭证列表响应。
type credentialListResponse struct {
	Items []easytier.Credential `json:"items"`
}

// credentialRPC 返回当前运行实例的 RPC 地址；网络未运行时直接写出 409 错误。
func (s *Server) credentialRPC(w http.ResponseWriter) (string, bool) {
	snap := s.sup.Snapshot()
	if !snap.Running || snap.RPCPortal == "" {
		writeError(w, http.StatusConflict, "network_stopped", "网络未运行，请先启动网络后再管理临时凭证")
		return "", false
	}
	return snap.RPCPortal, true
}

// handleListCredentials 列出当前实例的有效临时凭证。
func (s *Server) handleListCredentials(w http.ResponseWriter, r *http.Request) {
	rpc, ok := s.credentialRPC(w)
	if !ok {
		return
	}
	items, err := s.cli.QueryCredentials(r.Context(), rpc)
	if err != nil {
		writeError(w, http.StatusBadGateway, "cli_failed", "读取临时凭证失败："+err.Error())
		return
	}
	if items == nil {
		items = []easytier.Credential{}
	}
	writeJSON(w, http.StatusOK, credentialListResponse{Items: items})
}

// handleGenerateCredential 生成一条临时凭证，响应中包含只返回一次的密钥。
func (s *Server) handleGenerateCredential(w http.ResponseWriter, r *http.Request) {
	var req credentialRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	opts, msg := normalizeCredentialRequest(req)
	if msg != "" {
		writeError(w, http.StatusBadRequest, "invalid_request", msg)
		return
	}
	rpc, ok := s.credentialRPC(w)
	if !ok {
		return
	}
	cred, err := s.cli.GenerateCredential(r.Context(), rpc, opts)
	if err != nil {
		writeError(w, http.StatusBadGateway, "cli_failed", "生成临时凭证失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cred)
}

// handleRevokeCredential 撤销指定凭证。
func (s *Server) handleRevokeCredential(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("id"))
	if id == "" {
		writeError(w, http.StatusBadRequest, "invalid_request", "缺少凭证 ID")
		return
	}
	rpc, ok := s.credentialRPC(w)
	if !ok {
		return
	}
	if err := s.cli.RevokeCredential(r.Context(), rpc, id); err != nil {
		writeError(w, http.StatusBadGateway, "cli_failed", "撤销临时凭证失败："+err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// normalizeCredentialRequest 校验并归一化请求参数，返回空字符串表示通过。
func normalizeCredentialRequest(req credentialRequest) (easytier.GenerateCredentialOptions, string) {
	opts := easytier.GenerateCredentialOptions{
		TTLSeconds: req.TTLSeconds,
		Groups:     cleanStringList(req.Groups),
		AllowRelay: req.AllowRelay,
		Reusable:   true,
	}
	if req.Reusable != nil {
		opts.Reusable = *req.Reusable
	}
	if opts.TTLSeconds < minCredentialTTL || opts.TTLSeconds > maxCredentialTTL {
		return opts, "有效期需在 1 分钟到 30 天之间"
	}
	for _, cidr := range cleanStringList(req.AllowedProxyCIDRs) {
		if _, _, err := net.ParseCIDR(cidr); err != nil {
			return opts, "允许代理的网段格式不正确：" + cidr
		}
		opts.AllowedCIDRs = append(opts.AllowedCIDRs, cidr)
	}
	return opts, ""
}

// cleanStringList 去掉空白项与首尾空格，保持输入顺序。
func cleanStringList(in []string) []string {
	out := make([]string, 0, len(in))
	for _, v := range in {
		v = strings.TrimSpace(v)
		if v != "" {
			out = append(out, v)
		}
	}
	return out
}
