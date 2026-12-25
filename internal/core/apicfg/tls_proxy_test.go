package apicfg

import (
	"strings"
	"testing"

	"opstool/internal/core"
)

func TestProxyURLAndInsecureTLSFreeze(t *testing.T) {
	env := &Environment{ID: "e", Name: "test", Variables: []Variable{
		{Key: "proxy_host", Value: "127.0.0.1:7890"},
	}}
	req := Request{
		ID: "r1", Name: "proxy", Method: MethodPost, URL: "https://example.test/soap",
		BodyType: "xml", Body: "<a/>",
		ProxyURL: "socks5://{{proxy_host}}", InsecureTLS: true,
	}
	f, err := FreezeRequest(req, env)
	if err != nil {
		t.Fatal(err)
	}
	if !f.InsecureTLS || f.ProxyURL != "socks5://127.0.0.1:7890" {
		t.Fatalf("freeze lost network options: %+v", f)
	}
	if ce := ValidateFrozen(f); ce != nil {
		t.Fatalf("valid proxy rejected: %v", ce)
	}
	// 绑定指纹必须包含网络选项，避免重试对比把代理/TLS 变化当成同一请求。
	b1 := f.Binding()
	f2 := f
	f2.ProxyURL = "http://127.0.0.1:8080"
	if f2.Binding() == b1 {
		t.Fatal("proxy change must invalidate retry binding")
	}
	f3 := f
	f3.InsecureTLS = false
	if f3.Binding() == b1 {
		t.Fatal("insecureTLS change must invalidate retry binding")
	}
}

func TestProxySecretSourceLocation(t *testing.T) {
	env := &Environment{ID: "e", Name: "test", Variables: []Variable{
		{Key: "proxy_host", Value: "secret-proxy-host", Secret: true, CredentialRef: "cred://api/proxy"},
	}}
	req := Request{ID: "r", Name: "p", Method: MethodGet, URL: "https://example.test", ProxyURL: "http://{{proxy_host}}:7890"}
	f, err := FreezeRequest(req, env)
	if err != nil {
		t.Fatal(err)
	}
	if ce := ValidateFrozen(f); ce != nil {
		t.Fatalf("unexpected validation error: %v", ce)
	}
	found := false
	for _, s := range f.SecretSources {
		if s.Key == "proxy_host" && s.Location == LocProxy && s.Ref == "cred://api/proxy" {
			found = true
		}
	}
	if !found {
		t.Fatalf("proxy protected variable source not recorded: %+v", f.SecretSources)
	}
	refs := SecretVariableRefs(env)
	if len(refs) != 1 || refs[0].CredentialRef != "cred://api/proxy" {
		t.Fatalf("protected var ref missing: %+v", refs)
	}
}

func TestValidateProxyAddressAndFrozen(t *testing.T) {
	cases := []struct {
		proxy string
		want  string
	}{
		{"", ""},
		{"http://127.0.0.1:7890", ""},
		{"https://proxy.test:8443", ""},
		{"socks5://127.0.0.1:1080", ""},
		{"socks5h://127.0.0.1:1080", ""},
		{"ftp://127.0.0.1:21", "代理仅支持"},
		{"http://", "缺少主机"},
		{"http://user:pass@127.0.0.1:7890", "不得内嵌用户名或密码"},
		{"http://127.0.0.1:7890\r\nX-Evil: 1", "控制字符"},
		{"not-a-url", "代理仅支持"},
	}
	for _, tc := range cases {
		got := ValidateProxyAddress(tc.proxy)
		if tc.want == "" && got != "" {
			t.Fatalf("ValidateProxyAddress(%q) = %q, want empty", tc.proxy, got)
		}
		if tc.want != "" && !strings.Contains(got, tc.want) {
			t.Fatalf("ValidateProxyAddress(%q) = %q, want containing %q", tc.proxy, got, tc.want)
		}
	}
	f := FrozenRequest{URL: "https://example.test", ProxyURL: "http://127.0.0.1:7890", SSHHostID: "ssh-1"}
	if ce := ValidateFrozen(f); ce == nil || !strings.Contains(ce.Message, "不可同时启用") {
		t.Fatalf("proxy + ssh must be rejected: %v", ce)
	}
}

func TestProxyUnresolvedVariableIsBlocked(t *testing.T) {
	req := Request{ID: "r", Name: "p", Method: MethodGet, URL: "https://example.test", ProxyURL: "http://{{missing_proxy}}:7890"}
	if _, err := FreezeRequest(req, &Environment{ID: "e", Name: "env"}); err == nil {
		t.Fatal("unresolved proxy variable must fail freeze")
	}
	// 受保护变量未绑定引用同样不得静默放行。
	req.ProxyURL = "http://{{secret}}:7890"
	env := &Environment{ID: "e", Name: "env", Variables: []Variable{{Key: "secret", Value: "x", Secret: true}}}
	_, err := FreezeRequestSecrets(req, env, core.Secrets{})
	if err == nil {
		t.Fatal("secret variable without credential ref must fail freeze")
	}
}
