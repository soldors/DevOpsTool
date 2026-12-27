package apicfg

import (
	"net/url"
	"strings"
	"testing"
)

func FuzzRedactURLForHistory(f *testing.F) {
	f.Add("simple", "value")
	f.Add(`p@ss:word/含汉字`, `q=1&x="two"`)
	f.Add(`pa\ss`, `%zz`)
	f.Add("\x00pass", "abc\x00def")
	f.Add("", "")

	f.Fuzz(func(t *testing.T, pass, qval string) {
		if len(pass) > 32<<10 {
			pass = pass[:32<<10]
		}
		if len(qval) > 32<<10 {
			qval = qval[:32<<10]
		}
		// 1. 标准可解析 URL：独特包裹标记置于值位，输出中不得残留标记前缀。
		pwWrap := "ZxPw9_" + pass + "_9wPxZ"
		qWrap := "QvAl8_" + qval + "_8lAvQ"
		u := &url.URL{Scheme: "https", User: url.UserPassword("alice", pwWrap), Host: "example.com", Path: "/v1/api"}
		raw1 := u.String() + "?tok=" + url.QueryEscape(qWrap) + "#access-token-secret"
		out1 := RedactURLForHistory(raw1)
		if strings.Contains(out1, "access-token-secret") || strings.Contains(out1, "#") || strings.Contains(out1, "QvAl8_") || strings.Contains(out1, "ZxPw9_") {
			t.Fatalf("secret leaked in standard history URL: %q", out1)
		}
		if pu, err := url.Parse(out1); err != nil || pu.User != nil {
			t.Fatalf("userinfo survived redaction: err=%v user=%v out=%q", err, pu.User, out1)
		}

		// 2. 畸形端口退化路径：仅当 pass 不含 authority 终止符 /?# 时验证整段密码被剥离；
		// 含这些字符时由上方 url.UserPassword 转义路径负责覆盖。
		if !strings.ContainsAny(pass, "/?#") {
			raw2 := "http://alice:" + pwWrap + "@example.com:badport/v1?tok=" + qWrap + "#secretFragment"
			out2 := RedactURLForHistory(raw2)
			if strings.Contains(out2, "#secretFragment") || strings.Contains(out2, "secretFragment") ||
				strings.Contains(out2, "QvAl8_") || strings.Contains(out2, "ZxPw9_") {
				t.Fatalf("marker secret leaked on fallback path: out=%q", out2)
			}
			if pu, perr := url.Parse(out2); perr == nil {
				if pu.User != nil {
					t.Fatalf("userinfo survived fallback redaction: out=%q", out2)
				}
				for _, vals := range pu.Query() {
					for _, v := range vals {
						if v != "" && v != "…" {
							t.Fatalf("unredacted query value %q in %q", v, out2)
						}
					}
				}
			}
		}
	})
}

func TestRedactURLForHistoryFallbackAtAndFragmentLeak(t *testing.T) {
	cases := []string{
		"http://user:pa@ssword@example.com:badport/x?secret=hunter99#fragSecret",
		"http://user:pass@example.com:badport/p%zz?a=1#fragSecret",
		"user:pa@ssword@example.com:badport/x?secret=hunter99#fragSecret",
		"http://user:pass@example.com:99999999/x?a=1#fragSecret",
	}
	for _, raw := range cases {
		got := RedactURLForHistory(raw)
		for _, leak := range []string{"pass", "ssword", "hunter99", "fragSecret"} {
			if strings.Contains(got, leak) {
				t.Fatalf("RedactURLForHistory(%q)=%q leaked %q", raw, got, leak)
			}
		}
	}
}
