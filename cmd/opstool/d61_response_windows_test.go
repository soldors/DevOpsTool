package main

// D61 · 受保护响应：状态/网络/证书/超时/取消区分、stale 不覆盖、脱敏审计。
//
// 通过直接构造 core.Error 调 onLiveAPIResult 验证 errKind 映射与 stale 丢弃；
// 审计脱敏由基线 audit/recordAPIRequest 覆盖（测试见 D31/D36）。

import (
	"testing"

	"opstool/internal/core"
)

func TestD61ErrorKindMapping(t *testing.T) {
	cases := []struct {
		kind core.ErrorKind
		want string
	}{
		{core.ErrCanceled, "canceled"},
		{core.ErrTimeout, "timeout"},
		{core.ErrTLS, "cert"},
		{core.ErrAddress, "network"},
		{core.ErrInvalid, "invalid"},
		{core.ErrInternal, "failed"},
	}
	for _, c := range cases {
		d := &nativeWindow{dpi: 96, app: newAppState()}
		d.app.api.activeSendID = 1
		d.app.api.sendViewID = 0
		d.app.api.viewID = 0
		d.onLiveAPIResult(1, nil, core.NewError(c.kind, "http.send", "msg", nil))
		if d.app.api.response == nil {
			t.Fatalf("%s: no response", c.kind)
		}
		if d.app.api.response.errKind != c.want {
			t.Errorf("%s -> errKind %q want %q", c.kind, d.app.api.response.errKind, c.want)
		}
	}
}

func TestD61StaleResponseDropped(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	// 当前活动请求为 2，迟到的 1 的结果不得覆盖。
	d.app.api.activeSendID = 2
	d.app.api.response = nil
	d.onLiveAPIResult(1, nil, core.NewError(core.ErrTimeout, "http.send", "late", nil))
	if d.app.api.response != nil {
		t.Fatal("stale (sendID=1) response overwrote current view")
	}
}

func TestD61ViewSwitchInvalidatesResponse(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.api.response = nil
	d.app.api.activeSendID = 1
	d.app.api.sendViewID = 5
	d.app.api.viewID = 6 // 期间切换了草稿
	d.onLiveAPIResult(1, nil, nil)
	// 视图已变，不应写入新响应。
	if d.app.api.response != nil {
		t.Fatal("response applied across view switch (should be invalidated)")
	}
}

func TestD61ErrBadgeLabels(t *testing.T) {
	labels := map[string]string{
		"canceled": "已取消", "timeout": "超时", "cert": "证书校验失败",
		"network": "网络不可达", "invalid": "配置无效", "failed": "请求失败",
	}
	for kind, want := range labels {
		if got := errBadgeLabel(&apiResponse{errKind: kind}); got != want {
			t.Errorf("errBadgeLabel(%q)=%q want %q", kind, got, want)
		}
	}
}
