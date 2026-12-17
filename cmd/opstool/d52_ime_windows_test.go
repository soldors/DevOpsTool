package main

// D52 · IME 组合态与文本输入路径测试。
//
// 覆盖纯逻辑 imeCompose（组合更新/提交/取消）与 applyTextToFocus/applyBackspaceToFocus
// 在 API 字段上的行为；真实输入法组合按待实机记录。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestD52ImeComposeUpdate(t *testing.T) {
	comp, committed := imeCompose("", "zhong", "update")
	if comp != "zhong" || committed != "" {
		t.Fatalf("update: comp=%q committed=%q", comp, committed)
	}
	comp, committed = imeCompose("zhong", "zhongwen", "update")
	if comp != "zhongwen" || committed != "" {
		t.Fatalf("update2: comp=%q committed=%q", comp, committed)
	}
}

func TestD52ImeComposeCommit(t *testing.T) {
	comp, committed := imeCompose("", "中文", "commit")
	if comp != "" || committed != "中文" {
		t.Fatalf("commit: comp=%q committed=%q", comp, committed)
	}
	// result 为空时回退当前临时串。
	comp, committed = imeCompose("中文", "", "commit")
	if comp != "" || committed != "中文" {
		t.Fatalf("commit fallback: comp=%q committed=%q", comp, committed)
	}
}

func TestD52ImeComposeCancel(t *testing.T) {
	comp, committed := imeCompose("zhong", "", "cancel")
	if comp != "" || committed != "" {
		t.Fatalf("cancel must not write: comp=%q committed=%q", comp, committed)
	}
}

// TestD52ApplyTextToFocusApiUrl 校验提交文本经统一路径写入 API URL 字段。
func TestD52ApplyTextToFocusApiUrl(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.module = moduleAPI
	d.app.api.editField = "url"
	d.app.api.url = ""
	// 模拟焦点落在 api-url 区域。
	d.hits.reset()
	d.hits.addFocus(wapi.RECT{Left: 0, Top: 0, Right: 10, Bottom: 10}, act("api-url", "", 0), "URL")
	d.focusIndex = 0
	if !d.applyTextToFocus("中文路径") {
		t.Fatal("applyTextToFocus returned false for api-url")
	}
	if d.app.api.url != "中文路径" {
		t.Fatalf("api.url=%q want 中文路径", d.app.api.url)
	}
}

// TestD52BackspaceDeletesRune 校验退格按 rune 删除，不破坏多字节中文。
func TestD52BackspaceDeletesRune(t *testing.T) {
	if got := trimLastRune("中文路径"); got != "中文路" {
		t.Fatalf("trimLastRune=%q want 中文路", got)
	}
}
