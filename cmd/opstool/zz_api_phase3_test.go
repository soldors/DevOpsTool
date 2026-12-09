package main

// zz_api_phase3_test.go · 阶段三：cURL 导入、请求体类型编码、断言评估。

import (
	"strings"
	"testing"
)

func TestParseCurlBasic(t *testing.T) {
	d, err := parseCurlCommand(`curl -X POST 'https://api.example.com/v1' -H 'Content-Type: application/json' -H 'X-Token: abc' -d '{"a":1}'`)
	if err != nil {
		t.Fatal(err)
	}
	if d.Method != "POST" || d.URL != "https://api.example.com/v1" {
		t.Fatalf("parse=%+v", d)
	}
	if len(d.Headers) != 2 || d.Body != `{"a":1}` || d.BodyType != apiBodyJSON {
		t.Fatalf("headers/body=%+v type=%s", d.Headers, d.BodyType)
	}
}

func TestParseCurlFormAndImplicitPost(t *testing.T) {
	d, err := parseCurlCommand(`curl https://h/x -d 'a=1&b=2'`)
	if err != nil {
		t.Fatal(err)
	}
	if d.Method != "POST" || d.BodyType != apiBodyUrlencoded {
		t.Fatalf("implicit POST/form: %+v type=%s", d.Method, d.BodyType)
	}
}

func TestParseCurlRejectsUnsupported(t *testing.T) {
	cases := []string{
		`curl -u user:pass https://h/x`,
		`curl --cert c.pem https://h/x`,
		`curl -o out.txt https://h/x`,
		`curl 'https://h/x' -H "unterminated`,
	}
	for _, c := range cases {
		if _, err := parseCurlCommand(c); err == nil {
			t.Fatalf("expected error for %q", c)
		}
	}
	// 缺 URL
	if _, err := parseCurlCommand(`curl -X GET`); err == nil {
		t.Fatal("expected missing-url error")
	}
}

func TestAPIBodyPrepare(t *testing.T) {
	// JSON 未设 Content-Type → 注入
	ct, body := prepareAPIBody(apiBodyJSON, `{"a":1}`, nil)
	if ct != "application/json" || body != `{"a":1}` {
		t.Fatalf("json ct=%q body=%q", ct, body)
	}
	// 用户已设 Content-Type → 不覆盖
	ct, _ = prepareAPIBody(apiBodyJSON, `{}`, []apiHeader{{key: "Content-Type", value: "custom"}})
	if ct != "" {
		t.Fatalf("must not override user content-type, got %q", ct)
	}
	// urlencoded 编码
	ct, body = prepareAPIBody(apiBodyUrlencoded, "a=1\n\nb=2\r\n", nil)
	if ct != "application/x-www-form-urlencoded" || body != "a=1&b=2" {
		t.Fatalf("form ct=%q body=%q", ct, body)
	}
	// multipart 含 boundary
	ct, body = prepareAPIBody(apiBodyMultipart, "a=1\nb=2", nil)
	if !strings.HasPrefix(ct, "multipart/form-data; boundary=") {
		t.Fatalf("multipart ct=%q", ct)
	}
	if !strings.Contains(body, "Content-Disposition: form-data; name=\"a\"") || !strings.HasSuffix(body, "--\r\n") {
		t.Fatalf("multipart body=%q", body)
	}
	// none 清空正文
	ct, body = prepareAPIBody(apiBodyNone, "ignored", nil)
	if ct != "" || body != "" {
		t.Fatalf("none ct=%q body=%q", ct, body)
	}
}

func TestValidateAPIJSONBody(t *testing.T) {
	if err := validateAPIJSONBody(apiBodyJSON, `{"a":1}`); err != nil {
		t.Fatal(err)
	}
	if err := validateAPIJSONBody(apiBodyJSON, `{bad`); err == nil {
		t.Fatal("invalid json should be rejected")
	}
	// raw 不校验
	if err := validateAPIJSONBody(apiBodyRaw, `{bad`); err != nil {
		t.Fatal("raw body should not be json-validated")
	}
}

func TestEvaluateAPIAsserts(t *testing.T) {
	resp := &apiResponse{code: 200, body: `{"data":{"id":7,"name":"x"},"list":[{"v":"a"}]}`,
		headers: []apiHeader{{key: "Content-Type", value: "application/json"}}}
	asserts := []apiAssert{
		{Kind: apiAssertStatus, Op: "=", Value: "200"},
		{Kind: apiAssertStatus, Op: "=", Value: "500"},
		{Kind: apiAssertHeader, Key: "Content-Type", Op: "contains", Value: "json"},
		{Kind: apiAssertJSON, Key: "data.id", Op: "=", Value: "7"},
		{Kind: apiAssertJSON, Key: "list[0].v", Op: "=", Value: "a"},
		{Kind: apiAssertJSON, Key: "data.missing", Op: "exists"},
	}
	res := evaluateAPIAsserts(asserts, resp)
	if len(res) != 6 {
		t.Fatalf("results=%d", len(res))
	}
	wantPass := []bool{true, false, true, true, true, false}
	for i, w := range wantPass {
		if res[i].Pass != w {
			t.Fatalf("assert %d pass=%v want %v (%s)", i, res[i].Pass, w, res[i].Reason)
		}
	}
}

func TestEvaluateAPIAssertsTruncatedAndNonJSON(t *testing.T) {
	// 截断：JSON 断言明确提示受影响
	resp := &apiResponse{code: 200, body: `{"a":1}`, truncate: true}
	res := evaluateAPIAsserts([]apiAssert{{Kind: apiAssertJSON, Key: "a", Op: "=", Value: "1"}}, resp)
	if res[0].Pass || !strings.Contains(res[0].Reason, "截断") {
		t.Fatalf("truncated json assert=%+v", res[0])
	}
	// 非 JSON
	resp2 := &apiResponse{code: 200, body: "not json"}
	res2r := evaluateAPIAsserts([]apiAssert{{Kind: apiAssertJSON, Key: "a", Op: "=", Value: "1"}}, resp2)
	if res2r[0].Pass || !strings.Contains(res2r[0].Reason, "不是有效 JSON") {
		t.Fatalf("non-json assert=%+v", res2r[0])
	}
}

func TestAPIAssertSummary(t *testing.T) {
	resp := &apiResponse{assertResults: []apiAssertResult{{Pass: true}, {Pass: true}, {Pass: false}}}
	if s := apiAssertSummary(resp); s != "断言 2/3 通过" {
		t.Fatalf("summary=%q", s)
	}
	if s := apiAssertSummary(&apiResponse{}); s != "" {
		t.Fatalf("empty summary=%q", s)
	}
}

func TestEncodeDecodeAsserts(t *testing.T) {
	in := []apiAssert{{Kind: apiAssertJSON, Key: "a.b", Op: "=", Value: "1|2"}}
	enc := encodeAPIAsserts(in)
	dec := decodeAPIAsserts(enc)
	if len(dec) != 1 || dec[0].Key != "a.b" || dec[0].Value != "1|2" {
		t.Fatalf("roundtrip=%+v", dec)
	}
}
