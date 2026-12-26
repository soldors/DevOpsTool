// G80 · 冻结请求内容绑定摘要（重试绑定原始发送）。
//
//   - Binding 对解析后的最终内容（方法/URL/头/正文/超时/认证风格/
//     凭据引用/环境）计算单向摘要；同一模板换环境或改动任何内容后
//     摘要必然变化，重试侧据此拒绝"冒充原请求"的重试；
//   - 摘要输入不含凭据解析值与受保护变量值（敏感内容仍走现有安全
//     入口）；受保护变量的使用位置（SecretSources）纳入摘要，
//     变量换位（如同值换头）也会被识别。

package apicfg

import (
	"crypto/sha256"
	"encoding/hex"
	"slices"
	"strconv"
	"strings"
)

// bindingSep 是绑定摘要输入的字段分隔符（控制字符，不会出现在
// 解析后的语义内容中）。
const bindingSep = "\x1f"

// Binding 返回冻结请求内容的稳定身份摘要（hex sha256）。
func (f FrozenRequest) Binding() string {
	h := sha256.New()
	write := func(parts ...string) {
		for _, p := range parts {
			h.Write([]byte(p))
			h.Write([]byte(bindingSep))
		}
	}
	write("method", string(f.Method))
	write("url", f.URL)
	write("body", f.Body)
	write("timeout", strconv.Itoa(f.TimeoutSec))
	write("auth", string(f.AuthStyle), string(f.CredentialRef))
	write("env", f.EnvironmentID)
	write("insecureTls", strconv.FormatBool(f.InsecureTLS))
	write("noFollowRedirects", strconv.FormatBool(f.NoFollowRedirects))
	write("clientCertPath", f.ClientCertPath, "clientKeyPath", f.ClientKeyPath, "clientKeyPassRef", string(f.ClientKeyPassRef))
	if strings.TrimSpace(f.ProxyURL) != "" {
		write("proxyUrl", f.ProxyURL)
	}
	if f.SSHHostID != "" {
		write("sshHost", f.SSHHostID)
	}
	headers := make([]Header, len(f.Headers))
	copy(headers, f.Headers)
	slices.SortFunc(headers, func(a, b Header) int {
		if c := stringCompare(a.Key, b.Key); c != 0 {
			return c
		}
		return stringCompare(a.Value, b.Value)
	})
	for _, hdr := range headers {
		secret := "0"
		if hdr.Secret {
			secret = "1"
		}
		write("header", hdr.Key, hdr.Value, secret)
	}
	sources := make([]SecretSource, len(f.SecretSources))
	copy(sources, f.SecretSources)
	slices.SortFunc(sources, func(a, b SecretSource) int {
		return stringCompare(string(a.Location)+bindingSep+a.Key+bindingSep+a.Name+bindingSep+string(a.Ref),
			string(b.Location)+bindingSep+b.Key+bindingSep+b.Name+bindingSep+string(b.Ref))
	})
	for _, s := range sources {
		write("secret", s.Key, string(s.Ref), string(s.Location), s.Name)
	}
	return hex.EncodeToString(h.Sum(nil))
}

func stringCompare(a, b string) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}
