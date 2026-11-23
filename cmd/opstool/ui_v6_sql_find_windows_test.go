package main

// V605 · 编辑器轻量查找回归：纯匹配、环绕步进、处理器（无真实 Scintilla 回退到会话草稿）。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestV605FindMatchesBasic(t *testing.T) {
	if got := findMatches("abcABCabc", "abc"); len(got) != 3 || got[0] != 0 || got[1] != 3 || got[2] != 6 {
		t.Fatalf("case-insensitive matches=%v", got)
	}
	if got := findMatches("aaa", "aa"); len(got) != 1 || got[0] != 0 {
		t.Fatalf("non-overlap matches=%v want [0]", got)
	}
	if findMatches("abc", "") != nil {
		t.Fatal("empty query should be nil")
	}
	if findMatches("abc", "zzz") != nil {
		t.Fatal("no match should be nil")
	}
}

func TestV605FindMatchesCNAndNewline(t *testing.T) {
	txt := "-- 核验近 7 天订单状态\nSELECT * FROM orders\n-- 订单明细"
	got := findMatches(txt, "订单")
	if len(got) != 2 {
		t.Fatalf("CN matches=%v want 2", got)
	}
	// 换行邻接：查询跨行不匹配（子串语义按字节）。
	if got := findMatches("SELECT\nFROM", "SELECT\nFROM"); len(got) != 1 {
		t.Fatalf("newline literal=%v", got)
	}
}

func TestV605FindStepWrap(t *testing.T) {
	if findStep(3, 2, true) != 0 {
		t.Fatal("forward wrap")
	}
	if findStep(3, 0, false) != 2 {
		t.Fatal("backward wrap")
	}
	if findStep(0, 0, true) != -1 {
		t.Fatal("empty -> -1")
	}
	if findStep(3, -1, true) != 0 || findStep(3, -1, false) != 2 {
		t.Fatal("from -1")
	}
}

func TestV605FindHandlerOnDraft(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.text = "SELECT a FROM t; SELECT b FROM t; SELECT c FROM t;"
	d.sqlFindOpen()
	d.sqlFindAppend("select")
	if len(d.find.matches) != 3 {
		t.Fatalf("matches=%d want 3", len(d.find.matches))
	}
	if d.find.current != 0 {
		t.Fatalf("current=%d want 0", d.find.current)
	}
	if d.sqlFindStatus() != "1/3" {
		t.Fatalf("status=%q want 1/3", d.sqlFindStatus())
	}
	if !d.sqlFindNext() || d.find.current != 1 {
		t.Fatalf("next current=%d", d.find.current)
	}
	if d.sqlFindStatus() != "2/3" {
		t.Fatalf("status=%q", d.sqlFindStatus())
	}
	d.sqlFindNext()
	d.sqlFindNext() // 环绕回到 0
	if d.find.current != 0 {
		t.Fatalf("wrap current=%d want 0", d.find.current)
	}
	if !d.sqlFindPrev() || d.find.current != 2 {
		t.Fatalf("prev wrap current=%d want 2", d.find.current)
	}
}

func TestV605FindNoMatchAndBackspace(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.currentSession().text = "hello world"
	d.sqlFindOpen()
	d.sqlFindAppend("zzz")
	if d.find.current != -1 || d.sqlFindStatus() != "无匹配" {
		t.Fatalf("no match state current=%d status=%q", d.find.current, d.sqlFindStatus())
	}
	if d.sqlFindNext() {
		t.Fatal("next should be false on no match")
	}
	d.sqlFindBackspace()
	if d.find.query != "zz" {
		t.Fatalf("backspace query=%q", d.find.query)
	}
	// 修正为可匹配
	d.sqlFindAppend("")
	d.find.query = "world"
	d.sqlFindRefresh()
	if d.find.current != 0 || d.sqlFindStatus() != "1/1" {
		t.Fatalf("recovered status=%q", d.sqlFindStatus())
	}
}

func TestV605FindOpenClose(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	if d.find.open {
		t.Fatal("should start closed")
	}
	d.sqlFindOpen()
	if !d.find.open {
		t.Fatal("open failed")
	}
	d.sqlFindClose()
	if d.find.open || d.find.current != -1 {
		t.Fatal("close failed")
	}
}

// TestV605FindBarRendersHits 内存 DC 绘制编辑器帧，断言查找条登记输入/上/下/关闭命中。
func TestV605FindBarRendersHits(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.painter = newNativePainter(d.dpi, d.app.theme)
	d.paintHover = &d.windowHover
	defer d.painter.release()
	dc, _, _ := getDC.Call(0)
	if dc == 0 { t.Skip("no DC") }
	defer releaseDC.Call(0, dc)
	d.app.currentSession().text = "SELECT 1; SELECT 2;"
	d.find = findState{open: true, query: "select"}
	d.find.matches = findMatches(d.app.currentSession().text, d.find.query)
	d.hits.reset()
	l := layout{editor: wapi.RECT{Left: 268, Top: 150, Right: d.px(1440), Bottom: d.px(500)}}
	d.paintEditorFrame(dc, l)
	want := map[string]bool{"sql-find-input": false, "sql-find-prev": false, "sql-find-next": false, "sql-find-close": false}
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok {
			if _, exists := want[r.action.kind]; exists { want[r.action.kind] = true }
		}
	}
	for k, v := range want { if !v { t.Fatalf("find bar hit %q not registered", k) } }
}

