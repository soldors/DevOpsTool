package httpsvc

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"

	"opstool/internal/core"
)

func FuzzResponseEncodingDecode(f *testing.F) {
	gbkBody, _ := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte("<?xml version='1.0'?><root>订单与中文</root>"))
	f.Add("text/xml; charset=GBK", gbkBody)
	f.Add("text/plain", gbkBody)
	f.Add("text/xml", []byte(`<?xml version="1.0" encoding="gb2312"?>`+string(gbkBody)))
	f.Add(`text/plain; charset="gbk`, []byte{0x81, 0x30, 0x81, 0x30, 0x81}) // 截断 4 字节 GB18030
	f.Add(`text/plain; charset="unterminated`, []byte("a\x00\xff\xfe中文"))   // NUL + 非法 UTF-8
	f.Add("application/octet-stream", append(make([]byte, 256), bytesRepeat(0xff, 256)...))

	f.Fuzz(func(t *testing.T, contentType string, raw []byte) {
		if len(raw) > 1<<20 {
			raw = raw[:1<<20]
		}
		if len(contentType) > 64<<10 {
			contentType = contentType[:64<<10]
		}
		_ = contentTypeCharset(contentType)
		_ = xmlDeclaredCharset(raw)
		text, charset := decodeResponsePreview(contentType, raw)
		if charset != "" && charset != "GB18030" {
			t.Fatalf("unexpected charset label %q", charset)
		}
		if len(text) > len(raw)*4+1024 {
			t.Fatalf("decoded preview size grew out of bounds: %d from %d", len(text), len(raw))
		}
		if charset == "GB18030" && !utf8.ValidString(text) {
			t.Fatal("GB18030 decoded preview is not valid UTF-8")
		}
		// 秘密脱敏链路：文本预览中若包含秘密值，经预览脱敏后不得残留。
		const secret = "gb-secret-7788"
		if strings.Contains(text, secret) {
			scrubbed := scrubAPIPreview(text, map[string]string{"password": secret})
			if strings.Contains(strings.ReplaceAll(scrubbed, core.Redact(), ""), secret) {
				t.Fatalf("secret leaked after charset decode + preview scrub")
			}
		}
	})
}

func bytesRepeat(b byte, n int) []byte { return []byte(strings.Repeat(string([]byte{b}), n)) }

func TestScrubAPIPreviewEscapedSecretsKeepJSONValid(t *testing.T) {
	secrets := map[string]string{"password": "pa\"ss\\word\n<end>"}
	val := secrets["password"]
	bodyBytes, err := json.Marshal(map[string]any{"name": "alice", "pwd": val, "note": "keep me"})
	if err != nil {
		t.Fatal(err)
	}
	out := scrubAPIPreview(string(bodyBytes), secrets)
	if !json.Valid([]byte(out)) {
		t.Fatalf("redacted preview is not valid JSON: %s", out)
	}
	innerEsc := string(mustJSONQuote(val))[1 : len(mustJSONQuote(val))-1]
	if strings.Contains(out, val) || strings.Contains(out, innerEsc) {
		t.Fatalf("escaped secret leaked in JSON preview: %s", out)
	}
	// 非 JSON 或替换后回退路径同样不泄露转义秘密。
	for _, body := range []string{
		`{"broken": "pa\"ss\`, // 非法 JSON
		`plain text with pa\"ss and pa"ss`,
	} {
		got := scrubAPIPreview(body, secrets)
		plain := strings.ReplaceAll(got, core.Redact(), "")
		if strings.Contains(plain, val) || strings.Contains(plain, innerEsc) {
			t.Fatalf("fallback leaked escaped secret: %s", got)
		}
	}
}

func mustJSONQuote(s string) []byte { b, _ := json.Marshal(s); return b }

func FuzzScrubAPIPreviewJSON(f *testing.F) {
	f.Add(`{"token":"abc","n":12}`, "abc")
	f.Add(`{"token":"pa\"ss","arr":[1,true,"x"]}`, `pa"ss`)
	f.Add(`{invalid`, "secret>=3")
	f.Add("", "")

	f.Fuzz(func(t *testing.T, body, secret string) {
		if len(body) > 1<<20 {
			body = body[:1<<20]
		}
		if len(secret) > 4096 {
			secret = secret[:4096]
		}
		out := scrubAPIPreview(body, map[string]string{"k": secret, "short": "ab"})
		// 去掉掩码本身（排除秘密恰好横跨掩码拼接的假阳性）后不得残留原秘密或其 JSON 转义形式。
		plain := strings.ReplaceAll(out, core.Redact(), "")
		if len(secret) >= 3 {
			if strings.Contains(plain, secret) {
				t.Fatalf("secret leaked in scrubbed preview: secret=%q", secret)
			}
			if inner := string(mustJSONQuote(secret))[1 : len(mustJSONQuote(secret))-1]; len(inner) >= 3 && strings.Contains(plain, inner) {
				t.Fatalf("json-escaped secret leaked in scrubbed preview")
			}
		}
	})
}
