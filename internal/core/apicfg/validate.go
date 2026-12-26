package apicfg

import (
	"net/url"
	"strings"

	"opstool/internal/core"
)

// ValidateFrozen 对变量替换后的冻结快照做出站前校验（G24）。
// 规则（冻结）：
//   - URL 必须是合法的 http/https 绝对地址，主机非空；
//   - URL 不得内嵌用户信息（user:pass@host）；
//   - 请求头键必须是合法 token（RFC 7230），值不得包含换行等控制字符
//     （防头注入）；键内不允许空格与冒号。
func ValidateFrozen(f FrozenRequest) *core.Error {
	u, err := url.Parse(f.URL)
	if err != nil {
		return core.NewError(core.ErrInvalid, "apicfg.validate", "URL 无法解析", err)
	}
	switch u.Scheme {
	case "http", "https":
	default:
		return core.NewError(core.ErrInvalid, "apicfg.validate",
			"仅支持 http/https 地址", nil)
	}
	if u.Host == "" {
		return core.NewError(core.ErrInvalid, "apicfg.validate", "URL 缺少主机", nil)
	}
	if u.User != nil {
		return core.NewError(core.ErrInvalid, "apicfg.validate",
			"URL 不得内嵌用户名或密码，请改用认证配置", nil)
	}
	for i, h := range f.Headers {
		if err := validateHeaderKey(h.Key); err != nil {
			return core.NewError(core.ErrInvalid, "apicfg.validate",
				"请求头键非法（第 "+itoa2(i+1)+" 个）", err)
		}
		if err := validateHeaderValue(h.Value); err != nil {
			return core.NewError(core.ErrInvalid, "apicfg.validate",
				"请求头值包含非法字符（"+h.Key+"）", err)
		}
	}
	if err := validateProxy(f); err != nil {
		return err
	}
	if err := validateClientCertificate(f); err != nil {
		return err
	}
	return nil
}

func validateClientCertificate(f FrozenRequest) *core.Error {
	cert := strings.TrimSpace(f.ClientCertPath)
	key := strings.TrimSpace(f.ClientKeyPath)
	if (cert == "") != (key == "") {
		return core.NewError(core.ErrInvalid, "apicfg.validate", "客户端证书与私钥必须成对填写", nil)
	}
	for _, p := range []string{cert, key} {
		for i := 0; i < len(p); i++ {
			if p[i] < 0x20 || p[i] == 0x7f {
				return core.NewError(core.ErrInvalid, "apicfg.validate", "客户端证书路径不得包含控制字符", nil)
			}
		}
	}
	return nil
}

// ValidateProxyAddress 校验单个代理地址（不含变量替换）。返回空串表示合法，
// 否则返回可直接展示给用户的中文原因；供 UI 与出站校验共用同一规则。
func ValidateProxyAddress(proxy string) string {
	proxy = strings.TrimSpace(proxy)
	if proxy == "" {
		return ""
	}
	for i := 0; i < len(proxy); i++ {
		if proxy[i] < 0x20 || proxy[i] == 0x7f {
			return "代理地址不得包含控制字符"
		}
	}
	pu, err := url.Parse(proxy)
	if err != nil {
		return "代理地址无法解析"
	}
	switch pu.Scheme {
	case "http", "https", "socks5", "socks5h":
	default:
		return "代理仅支持 http/https/socks5/socks5h"
	}
	if pu.Host == "" {
		return "代理地址缺少主机"
	}
	if pu.User != nil {
		return "代理地址不得内嵌用户名或密码"
	}
	return ""
}

// validateProxy 校验出站代理地址：仅允许四种无凭据 scheme，且不可与 SSH 隧道同时启用。
func validateProxy(f FrozenRequest) *core.Error {
	proxy := strings.TrimSpace(f.ProxyURL)
	if proxy == "" {
		return nil
	}
	if f.SSHHostID != "" {
		return core.NewError(core.ErrInvalid, "apicfg.validate",
			"SSH 隧道与 HTTP/SOCKS5 代理不可同时启用，请二选一", nil)
	}
	if msg := ValidateProxyAddress(proxy); msg != "" {
		return core.NewError(core.ErrInvalid, "apicfg.validate", msg, nil)
	}
	return nil
}

func validateHeaderKey(key string) error {
	if key == "" {
		return errInvalidHeaderKey
	}
	for i := 0; i < len(key); i++ {
		c := key[i]
		if !isTokenChar(c) {
			return errInvalidHeaderKey
		}
	}
	return nil
}

func validateHeaderValue(value string) error {
	for i := 0; i < len(value); i++ {
		c := value[i]
		// 可见字符 + 空白（含 HTAB）；拒绝 CR/LF 与其他控制字符（防头注入）。
		if c == '\t' || c == ' ' || c > 0x1f && c < 0x7f {
			continue
		}
		return errInvalidHeaderValue
	}
	return nil
}

func isTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	}
	switch c {
	case '!', '#', '$', '%', '&', '\'', '*', '+', '-', '.', '^', '_', '`', '|', '~':
		return true
	}
	return false
}

type headerError string

func (e headerError) Error() string { return string(e) }

const (
	errInvalidHeaderKey   = headerError("header key invalid")
	errInvalidHeaderValue = headerError("header value invalid")
)

func itoa2(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [8]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}
