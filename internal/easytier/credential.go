package easytier

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// Credential 是内核中的一条临时凭证：访客凭 credentialId + credentialSecret 接入网络，
// 到期自动失效，也可由管理员提前撤销。对应官方 `easytier-cli credential` 子命令。
type Credential struct {
	CredentialID     string   `json:"credentialId"`
	CredentialSecret string   `json:"credentialSecret,omitempty"` // 只在生成时返回一次，列表不包含
	Groups           []string `json:"groups"`
	ExpiryUnix       int64    `json:"expiryUnix"`
	Reusable         bool     `json:"reusable"`
	Fingerprint      string   `json:"fingerprint,omitempty"`
}

// GenerateCredentialOptions 是生成临时凭证的选项。
type GenerateCredentialOptions struct {
	TTLSeconds   int      // 有效期（秒），必填
	Groups       []string // ACL 分组，可为空
	AllowRelay   bool     // 是否允许该凭证节点中继流量
	AllowedCIDRs []string // 允许代理的网段，可为空
	Reusable     bool     // 是否可被多个访客同时使用
}

// flexUnix 兼容官方把 expiry_unix 输出为字符串（"1798764454"）或数字两种写法。
type flexUnix int64

func (f *flexUnix) UnmarshalJSON(b []byte) error {
	s := strings.TrimSpace(string(b))
	if s == "" || s == "null" {
		return nil
	}
	// 去掉可能存在的引号后再按整数解析。
	s = strings.Trim(s, `"`)
	if s == "" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return err
	}
	*f = flexUnix(n)
	return nil
}

// credentialRow 是 CLI 返回的原始字段，便于兼容不同字段名与类型。
type credentialRow struct {
	CredentialID     string   `json:"credential_id"`
	CredentialSecret string   `json:"credential_secret"`
	Groups           []string `json:"groups"`
	ExpiryUnix       flexUnix `json:"expiry_unix"`
	Reusable         *bool    `json:"reusable"`
	Fingerprint      string   `json:"public_key_fingerprint"`
}

// toCredential 把原始行归一为 Credential；reusable 缺省按 true 处理（与内核默认一致）。
func (r credentialRow) toCredential() Credential {
	reusable := true
	if r.Reusable != nil {
		reusable = *r.Reusable
	}
	return Credential{
		CredentialID:     r.CredentialID,
		CredentialSecret: r.CredentialSecret,
		Groups:           r.Groups,
		ExpiryUnix:       int64(r.ExpiryUnix),
		Reusable:         reusable,
		Fingerprint:      r.Fingerprint,
	}
}

// QueryCredentials 查询当前实例的有效临时凭证列表。
// 官方输出可能是 {"credentials":[...]}，也可能是空对象 {}，均按空列表处理。
func (c *CLI) QueryCredentials(ctx context.Context, rpcPortal string) ([]Credential, error) {
	raw, err := c.run(ctx, rpcPortal, "credential", "list")
	if err != nil {
		return nil, err
	}
	return parseCredentials(raw)
}

// parseCredentials 解析 credential list 输出；兼容对象包裹与裸数组两种结构。
func parseCredentials(raw []byte) ([]Credential, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, nil
	}
	if trimmed[0] == '[' {
		var rows []credentialRow
		if err := json.Unmarshal(trimmed, &rows); err != nil {
			return nil, err
		}
		return rowsToCredentials(rows), nil
	}
	var obj struct {
		Credentials []credentialRow `json:"credentials"`
	}
	if err := json.Unmarshal(trimmed, &obj); err != nil {
		return nil, err
	}
	return rowsToCredentials(obj.Credentials), nil
}

func rowsToCredentials(rows []credentialRow) []Credential {
	out := make([]Credential, 0, len(rows))
	for _, r := range rows {
		if strings.TrimSpace(r.CredentialID) == "" {
			continue
		}
		out = append(out, r.toCredential())
	}
	return out
}

// GenerateCredential 生成一条临时凭证，返回值中包含只出现一次的 credentialSecret。
func (c *CLI) GenerateCredential(ctx context.Context, rpcPortal string, opts GenerateCredentialOptions) (Credential, error) {
	if opts.TTLSeconds <= 0 {
		return Credential{}, fmt.Errorf("有效期必须大于 0 秒")
	}
	args := []string{"credential", "generate", "--ttl", strconv.Itoa(opts.TTLSeconds)}
	if len(opts.Groups) > 0 {
		args = append(args, "--groups", strings.Join(opts.Groups, ","))
	}
	if opts.AllowRelay {
		args = append(args, "--allow-relay")
	}
	if len(opts.AllowedCIDRs) > 0 {
		args = append(args, "--allowed-proxy-cidrs", strings.Join(opts.AllowedCIDRs, ","))
	}
	args = append(args, "--reusable", strconv.FormatBool(opts.Reusable))

	raw, err := c.run(ctx, rpcPortal, args...)
	if err != nil {
		return Credential{}, err
	}
	var row credentialRow
	if err := json.Unmarshal(bytes.TrimSpace(raw), &row); err != nil {
		return Credential{}, fmt.Errorf("凭证生成结果解析失败：%v", err)
	}
	cred := row.toCredential()
	if cred.CredentialID == "" || cred.CredentialSecret == "" {
		return Credential{}, fmt.Errorf("凭证生成结果缺少凭证 ID 或密钥")
	}
	// 生成接口未回显分组与可复用标记，用请求参数补齐，便于前端直接展示。
	cred.Groups = opts.Groups
	cred.Reusable = opts.Reusable
	return cred, nil
}

// RevokeCredential 按凭证 ID 撤销一条临时凭证；已接入的会话会在下次认证时失效。
func (c *CLI) RevokeCredential(ctx context.Context, rpcPortal, credentialID string) error {
	credentialID = strings.TrimSpace(credentialID)
	if credentialID == "" {
		return fmt.Errorf("缺少凭证 ID")
	}
	// 凭证 ID 由内核生成（UUID），这里只做字符白名单校验，避免把异常字符传给 CLI。
	for _, r := range credentialID {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '-' && r != '_' {
			return fmt.Errorf("凭证 ID 格式不正确")
		}
	}
	_, err := c.run(ctx, rpcPortal, "credential", "revoke", credentialID)
	return err
}
