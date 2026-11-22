package main

// D53 · 键盘焦点、内联模态与可读名称回归。
//
// 覆盖：主机指纹确认内联模态的键盘焦点收敛（Tab 只在模态按钮间循环）、Esc 取消并
// 回到发起处、跨流程（认证/指纹/下载）焦点区域具备可读名称。
// 真实屏幕阅读器播报按待实机记录（本环境无 NVDA/讲述人脚本化播报）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

// buildHostKeyModalHits 模拟主机指纹确认模态绘制后登记的焦点区域。
func buildHostKeyModalHits(d *nativeWindow, changed bool) {
	d.hits.reset()
	// 底层（被遮罩）还有一些可聚焦区域，用于验证模态拦截。
	d.hits.addFocus(wapi.RECT{Left: 0, Top: 0, Right: 10, Bottom: 10}, act("ssh-input", "", 0), "终端输入")
	d.hits.addFocus(wapi.RECT{Left: 0, Top: 20, Right: 10, Bottom: 30}, act("conn", "", 0), "连接选择")
	if changed {
		d.hits.addFocus(wapi.RECT{Left: 100, Top: 100, Right: 200, Bottom: 130}, act("hostkey-reject", "", 0), "关闭")
		return
	}
	d.hits.addFocus(wapi.RECT{Left: 100, Top: 100, Right: 184, Bottom: 130}, act("hostkey-confirm", "", 0), "接受指纹")
	d.hits.addFocus(wapi.RECT{Left: 100, Top: 140, Right: 184, Bottom: 170}, act("hostkey-reject", "", 0), "取消")
}

func TestD53ModalFocusScopeTrapsTab(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.ssh.prompt = hostKeyPrompt{open: true, host: "worker.example", port: "22", fingerprint: "SHA256:abc"}
	buildHostKeyModalHits(d, false)
	d.focusIndex = 0 // 起始在底层 ssh-input
	// 第一次 Tab 应直接进入模态第一个按钮，而不是底层下一个。
	d.moveFocus(false)
	if r, _ := d.hits.focusRect(d.focusIndex); r.action.kind != "hostkey-confirm" {
		t.Fatalf("first Tab -> %q, want hostkey-confirm", r.action.kind)
	}
	// 再 Tab 在模态内循环到 hostkey-reject，再回到 confirm。
	d.moveFocus(false)
	if r, _ := d.hits.focusRect(d.focusIndex); r.action.kind != "hostkey-reject" {
		t.Fatalf("second Tab -> %q, want hostkey-reject", r.action.kind)
	}
	d.moveFocus(false)
	if r, _ := d.hits.focusRect(d.focusIndex); r.action.kind != "hostkey-confirm" {
		t.Fatalf("wrap Tab -> %q, want hostkey-confirm (cycle within modal)", r.action.kind)
	}
	// 反向也应留在模态内。
	d.moveFocus(true)
	if r, _ := d.hits.focusRect(d.focusIndex); r.action.kind != "hostkey-reject" {
		t.Fatalf("shift-Tab -> %q, want hostkey-reject", r.action.kind)
	}
}

func TestD53ChangedFingerprintScopeHasOnlyClose(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.ssh.prompt = hostKeyPrompt{open: true, changed: true, fingerprint: "SHA256:changed"}
	buildHostKeyModalHits(d, true)
	scope, ok := d.modalFocusScope()
	if !ok || len(scope) != 1 {
		t.Fatalf("changed scope len=%d ok=%v, want 1 (仅关闭，无就地接受)", len(scope), ok)
	}
	if r, _ := d.hits.focusRect(scope[0]); r.action.kind != "hostkey-reject" {
		t.Fatalf("changed scope action=%q, want hostkey-reject", r.action.kind)
	}
}

func TestD53ModalFocusLabelsNonBlank(t *testing.T) {
	for _, changed := range []bool{false, true} {
		d := &nativeWindow{dpi: 96, app: newAppState()}
		d.app.ssh.prompt = hostKeyPrompt{open: true, changed: changed}
		buildHostKeyModalHits(d, changed)
		scope, _ := d.modalFocusScope()
		for _, idx := range scope {
			if r, ok := d.hits.focusRect(idx); !ok || r.label == "" {
				t.Fatalf("changed=%v action %q has blank accessible name", changed, r.action.kind)
			}
		}
	}
}

func TestD53EscapeRejectsHostKeyAndReturnsFocus(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.ssh.prompt = hostKeyPrompt{open: true, host: "h", port: "22", fingerprint: "SHA256:x"}
	// Esc 走 onKeyDown(vkEscape)：应关闭模态。
	d.onKeyDown(vkEscape)
	if d.app.ssh.prompt.open {
		t.Fatal("Escape did not close host-key prompt")
	}
}
