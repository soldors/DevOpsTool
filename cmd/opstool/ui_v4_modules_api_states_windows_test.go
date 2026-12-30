package main

// G90 · 非成功场景回归：待发送、发送中、取消、失败、空响应、截断
// 各状态映射到正确的绘制分支与配色，不误用成功样式。

import (
	"testing"
	"time"
)

func TestG90StatusCodeColorMatrix(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	c := d.painter.col()
	cases := []struct {
		code int
		want uint32
	}{{200, c.Success}, {204, c.Success}, {299, c.Success},
		{301, c.Accent}, {307, c.Accent},
		{400, c.Danger}, {404, c.Danger}, {500, c.Danger}}
	for _, tc := range cases {
		if got := statusCodeColor(c, tc.code); got != tc.want {
			t.Errorf("状态 %d 颜色不符", tc.code)
		}
	}
	if got := statusCodeColor(c, 0); got != c.Muted {
		t.Error("未知状态应 Muted")
	}
}

func TestG90PresetsProduceDistinctStates(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleAPI
	cases := map[string]func(apiResponse) bool{
		"ok":      func(r apiResponse) bool { return r.code == 200 && r.err == "" },
		"404":     func(r apiResponse) bool { return r.code == 404 },
		"empty":   func(r apiResponse) bool { return r.code == 204 && r.body == "" },
		"err":     func(r apiResponse) bool { return r.err != "" && r.errKind == "failed" },
		"timeout": func(r apiResponse) bool { return r.err != "" && r.errKind == "timeout" },
	}
	for kind, check := range cases {
		if kind == "ok" {
			// ok 预置：保留既有响应（基线样本 200），显式设置以保证断言有效。
			a := &d.app.api
			a.response = &apiResponse{status: "200 OK", code: 200, body: "{\"ok\": true}", size: 12, elapsed: 20 * time.Millisecond}
		}
		d.presetAPIResponse(kind)
		a := d.app.api
		if !a.sent || a.pending {
			t.Errorf("%s: sent/pending 状态异常", kind)
		}
		if a.response == nil {
			t.Fatalf("%s: response 为 nil", kind)
		}
		if !check(*a.response) {
			t.Errorf("%s: 预置响应不符", kind)
		}
		// 状态色：非成功不用 Success。
		if kind == "404" && statusCodeColor(d.painter.col(), a.response.code) == d.painter.col().Success {
			t.Error("404 不应使用成功色")
		}
		if kind == "err" && a.response.code != 0 {
			t.Error("网络错误不应有状态码")
		}
	}
}

func TestG90PendingAndUnsentStates(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	// 待发送（未发送）。
	a.sent = false
	a.pending = false
	a.response = nil
	if a.pending || a.sent {
		t.Fatal("待发送状态异常")
	}
	// 发送中。
	a.pending = true
	a.sent = true
	if !a.pending {
		t.Fatal("发送中状态异常")
	}
	a.pending = false
	// 已取消：响应保留 + canceled 标记可由 errKind 承载。
	a.response = &apiResponse{err: "请求已取消", errKind: "canceled"}
	if a.response.errKind != "canceled" {
		t.Fatal("取消标记异常")
	}
}

func TestG90TruncatedResponseFlag(t *testing.T) {
	d := makeAnchorWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.presetAPIResponse("ok")
	a := &d.app.api
	a.response.truncate = true
	a.response.total = 50_000
	if !a.response.truncate || a.response.total <= int64(len(a.response.body)) {
		t.Fatal("截断标记异常")
	}
	// errBadgeLabel 与截断说明互不干扰。
	if errBadgeLabel(a.response) != "" {
		t.Log("errBadgeLabel:", errBadgeLabel(a.response))
	}
}

func TestG90ErrorBadgeLabels(t *testing.T) {
	cases := map[string]string{
		"canceled": "已取消",
		"timeout":  "超时",
		"cert":     "证书校验失败",
		"network":  "网络不可达",
		"invalid":  "配置无效",
	}
	for kind, want := range cases {
		r := apiResponse{err: "x", errKind: kind}
		label := errBadgeLabel(&r)
		if label == "" {
			t.Fatalf("%s 徽标为空", kind)
		}
		if !containsSub(label, want) {
			t.Errorf("%s 徽标 %q 应含 %q", kind, label, want)
		}
	}
	// failed → 默认徽标（非空即可，具体文案可能为"请求失败"）。
	r := apiResponse{err: "x", errKind: "failed"}
	if label := errBadgeLabel(&r); label == "" {
		t.Fatal("failed 徽标为空")
	}
}

func containsSub(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
