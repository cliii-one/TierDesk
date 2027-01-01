package easytier

import (
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"strings"
)

// GenerateWGPrivateKey 生成 WireGuard 门户私钥（base64 编码的 32 字节）。
// 按 Curve25519 规范钳位（clamp）位：首字节清零低 3 位、末字节清最高位并置次高位。
// 生成的私钥会持久化到配置 TOML，保证重启后客户端配置不变。
func GenerateWGPrivateKey() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("生成随机密钥失败: %w", err)
	}
	buf[0] &= 248
	buf[31] &= 127
	buf[31] |= 64
	return base64.StdEncoding.EncodeToString(buf), nil
}

// ValidateWGPrivateKey 校验私钥是否为合法 base64 且解码后恰为 32 字节。
func ValidateWGPrivateKey(key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return fmt.Errorf("WireGuard 门户私钥不能为空")
	}
	raw, err := base64.StdEncoding.DecodeString(key)
	if err != nil {
		return fmt.Errorf("私钥不是合法的 base64 字符串")
	}
	if len(raw) != 32 {
		return fmt.Errorf("私钥解码后长度应为 32 字节，当前为 %d 字节", len(raw))
	}
	return nil
}
