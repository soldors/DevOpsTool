package httpsvc

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"

	"opstool/internal/core"
	"opstool/internal/core/apicfg"
)

func encodeGB18030Test(t *testing.T, s string) []byte {
	t.Helper()
	raw, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(s))
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestDecodeResponsePreviewGB18030(t *testing.T) {
	const secret = "gb-secret-7788"
	const want = "订单查询成功 中文正文"
	cases := []struct {
		name        string
		contentType string
		body        string
	}{
		{"content-type-gbk", "text/xml; charset=GBK", `<?xml version="1.0"?><root>` + want + ` ` + secret + `</root>`},
		{"xml-decl-gb2312", "text/xml", `<?xml version="1.0" encoding="GB2312"?><root>` + want + ` ` + secret + `</root>`},
		{"undeclared-gb18030", "text/plain", want + " " + secret},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			raw := encodeGB18030Test(t, tc.body)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				_, _ = w.Write(raw)
			}))
			defer srv.Close()
			_, svc := fixture(t)
			f := frozen("GET", srv.URL)
			f.AuthStyle = apicfg.AuthBearer
			_, resp, err := svc.Send(context.Background(), f, core.Secrets{"password": secret}, 0)
			if err != nil {
				t.Fatal(err)
			}
			if resp.BodyCharset != "GB18030" {
				t.Fatalf("BodyCharset = %q, want GB18030", resp.BodyCharset)
			}
			if !strings.Contains(resp.BodyPreview, want) || !strings.Contains(resp.BodyPreview, "订单查询成功") {
				t.Fatalf("decoded body missing readable Chinese: %q", resp.BodyPreview)
			}
			if strings.Contains(resp.BodyPreview, secret) {
				t.Fatalf("decoded body leaked secret: %q", resp.BodyPreview)
			}
			// Sanity: the source really was non-UTF-8.
			if tc.name != "utf8" && utf8ValidForTest(raw) {
				t.Fatal("test input unexpectedly valid UTF-8")
			}
		})
	}
}

func utf8ValidForTest(b []byte) bool {
	return strings.ToValidUTF8(string(b), "") == string(b)
}

func TestDecodeResponsePreviewUTF8Unchanged(t *testing.T) {
	const body = "普通 UTF-8 中文响应"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	_, svc := fixture(t)
	_, resp, err := svc.Send(context.Background(), frozen("GET", srv.URL), core.Secrets{}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if resp.BodyPreview != body {
		t.Fatalf("UTF-8 preview changed: %q", resp.BodyPreview)
	}
	if resp.BodyCharset != "" && resp.BodyCharset != "UTF-8" {
		t.Fatalf("UTF-8 BodyCharset = %q", resp.BodyCharset)
	}
}
