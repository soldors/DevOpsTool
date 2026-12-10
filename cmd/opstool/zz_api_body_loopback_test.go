package main

// zz_api_body_loopback_test.go · 阶段三：经真实回环校验实际发出的 Content-Type 与请求体。

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAPIBodyContentTypeReachesLoopback(t *testing.T) {
	type capture struct {
		ct   string
		body string
	}
	cases := []struct {
		name    string
		kind    apiBodyKind
		body    string
		ctHas   string
		bodyHas string
	}{
		{"json", apiBodyJSON, `{"hello":"world"}`, "application/json", `{"hello":"world"}`},
		{"raw", apiBodyRaw, "raw payload", "", "raw payload"},
		{"form", apiBodyUrlencoded, "a=1\nb=2", "application/x-www-form-urlencoded", "a=1&b=2"},
	}
	for _, tc := range cases {
		got := make(chan capture, 1)
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			b, _ := io.ReadAll(r.Body)
			got <- capture{ct: r.Header.Get("Content-Type"), body: string(b)}
			w.WriteHeader(200)
		}))
		snap := apiSendSnapshot{method: "POST", url: srv.URL, body: tc.body, bodyType: tc.kind}
		req := snap.request()
		httpReq, err := http.NewRequest("POST", req.URL, strings.NewReader(req.Body))
		if err != nil {
			t.Fatal(err)
		}
		for _, h := range req.Headers {
			httpReq.Header.Add(h.Key, h.Value)
		}
		resp, err := http.DefaultClient.Do(httpReq)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		c := <-got
		srv.Close()
		if tc.ctHas != "" && !strings.Contains(c.ct, tc.ctHas) {
			t.Fatalf("%s: content-type=%q want contains %q", tc.name, c.ct, tc.ctHas)
		}
		if !strings.Contains(c.body, tc.bodyHas) {
			t.Fatalf("%s: body=%q want contains %q", tc.name, c.body, tc.bodyHas)
		}
	}
}

func TestAPIMultipartReachesLoopback(t *testing.T) {
	got := make(chan string, 1)
	gotCT := make(chan string, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotCT <- r.Header.Get("Content-Type")
		got <- string(b)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	snap := apiSendSnapshot{method: "POST", url: srv.URL, body: "field=value", bodyType: apiBodyMultipart}
	req := snap.request()
	httpReq, _ := http.NewRequest("POST", req.URL, strings.NewReader(req.Body))
	for _, h := range req.Headers {
		httpReq.Header.Add(h.Key, h.Value)
	}
	resp, err := http.DefaultClient.Do(httpReq)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	ct, body := <-gotCT, <-got
	if !strings.HasPrefix(ct, "multipart/form-data; boundary=") {
		t.Fatalf("multipart ct=%q", ct)
	}
	if !strings.Contains(body, `name="field"`) || !strings.Contains(body, "value") {
		t.Fatalf("multipart body=%q", body)
	}
}

func TestAPIBodyTypePersistRoundTrip(t *testing.T) {
	// 旧数据（无 bodyType）兼容为 json；新数据保留类型。
	spec := apiRequestSpec{id: "r", name: "n", method: "POST", url: "u", body: "x", bodyType: apiBodyUrlencoded}
	cfg := apiConfigFromSpec("c", spec)
	if cfg.BodyType != "urlencoded" {
		t.Fatalf("bodyType not persisted: %q", cfg.BodyType)
	}
	back := apiSpecFromConfig(cfg)
	if normalizeAPIBodyKind(back.bodyType) != apiBodyUrlencoded {
		t.Fatalf("bodyType not restored: %q", back.bodyType)
	}
	// 旧配置空 bodyType → 视为 json
	oldCfg := apiRequestSpec{id: "r2", name: "n", method: "POST", url: "u", body: "y"}
	if normalizeAPIBodyKind(oldCfg.bodyType) != apiBodyJSON {
		t.Fatal("legacy empty bodyType must be json")
	}
}
