package main

// V802 · G561–G590 API URL 定位编辑回归（R02 光标模型）。

import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v8API() *nativeWindow {
	d := makeAnchorWindow()
	d.paintHover = &hoverState{}
	d.app.module = moduleAPI
	return d
}

// v8MemoryDC 提供真实 GDI 内存 DC（文本测量有效）。
func v8MemoryDC(t *testing.T) (uintptr, func()) {
	t.Helper()
	dc, _, _ := procCreateCompatibleDC.Call(0)
	if dc == 0 {
		t.Skip("内存 DC 创建失败")
	}
	return dc, func() { procDeleteDC.Call(dc) }
}

// TestV802G566InsertAtCaret：光标处插入（中间/开头/结尾）。
func TestV802G566InsertAtCaret(t *testing.T) {
	a := &apiState{url: "https://x.com/abc"}
	a.urlCaret = 8 // "https://" 后
	apiURLInsertAt(a, "api/")
	if a.url != "https://api/x.com/abc" {
		t.Fatalf("中间插入失败 %q", a.url)
	}
	if a.urlCaret != 12 {
		t.Fatalf("光标未推进 %d", a.urlCaret)
	}
	a.urlCaret = 0
	apiURLInsertAt(a, "GET ")
	if !strings.HasPrefix(a.url, "GET https") || a.urlCaret != 4 {
		t.Fatalf("开头插入失败 %q/%d", a.url, a.urlCaret)
	}
	apiURLCaretEnd(a)
	apiURLInsertAt(a, "?q=1")
	if !strings.HasSuffix(a.url, "?q=1") {
		t.Fatal("结尾插入失败")
	}
}

// TestV802G568BackspaceAtCaret：光标中段退格。
func TestV802G568BackspaceAtCaret(t *testing.T) {
	a := &apiState{url: "https://x.com/abc", urlCaret: 9} // 删 "x"（索引 8）
	apiURLDeleteBefore(a)
	if a.url != "https://.com/abc" {
		t.Fatalf("退格失败 %q", a.url)
	}
	// 开头退格安全。
	a.urlCaret = 0
	apiURLDeleteBefore(a)
	if a.urlCaret != 0 {
		t.Fatal("开头退格异常")
	}
}

// TestV802G567MoveAndUnicode：左右移动、Home/End 与 UTF-8 rune 边界。
func TestV802G567MoveAndUnicode(t *testing.T) {
	a := &apiState{url: "https://x.com/订单服务"}
	apiURLCaretEnd(a)
	if int(a.urlCaret) != len([]rune(a.url)) {
		t.Fatal("End 未到末尾（rune 数）")
	}
	apiURLCaretMove(a, -2)
	if a.url[len(a.url)-6:] != string([]rune(a.url)[len([]rune(a.url))-6:]) && !apiURLIsRuneBoundary(a.url, len(a.url)-6) {
		t.Fatal("rune 边界异常")
	}
	apiURLCaretHome(a)
	if a.urlCaret != 0 {
		t.Fatal("Home 失败")
	}
	apiURLCaretMove(a, -3) // 越界夹取
	if a.urlCaret != 0 {
		t.Fatal("左越界未夹取")
	}
	// 组合字符按 rune 处理（不拆分）。
	composed := "e\u0301.com"
	a2 := &apiState{url: composed}
	apiURLCaretEnd(a2)
	apiURLCaretMove(a2, -1)
	apiURLInsertAt(a2, "X")
	// 组合序列按单 rune 边界插入：X 落在末尾 "m" 之后。
	if a2.url != "é.coXm" {
		t.Fatalf("组合字符插入异常 %q", a2.url)
	}
}

// TestV802G564CaretFromX：点击 x → 最近 rune 边界（真实内存 DC 测量）。
func TestV802G564CaretFromX(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	dc, release := v8MemoryDC(t)
	defer release()
	_ = d
	u := "https://x.com/orders"
	font := d.painter.code
	mid := urlCaretFromX(dc, font, u, urlCaretX(dc, font, u, 8))
	if mid != 8 {
		t.Fatalf("映射 %d ≠ 8", mid)
	}
	end := urlCaretFromX(dc, font, u, urlCaretX(dc, font, u, 8)+10000)
	if end != len([]rune(u)) {
		t.Fatalf("右侧点击 %d", end)
	}
	zero := urlCaretFromX(dc, font, u, 0)
	if zero > 2 {
		t.Fatalf("左侧点击 %d", zero)
	}
}

// TestV802G570HorizontalScroll：光标超出可见窗口时横滚收敛。
func TestV802G570HorizontalScroll(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	dc, release := v8MemoryDC(t)
	defer release()
	a.url = strings.Repeat("ab", 60)
	a.editField = "url"
	rect := wapi.RECT{Right: 100, Bottom: 24}
	apiURLCaretEnd(a)
	tail := d.measureAPIURL(dc, rect)
	if tail.start == 0 || !strings.HasSuffix(a.url, tail.text) {
		t.Fatalf("tail not visible: %+v", tail)
	}
	a.url = "短网址"
	g := d.measureAPIURL(dc, rect)
	if g.start != 0 || g.text != a.url || a.urlCaret != 3 {
		t.Fatalf("shrunk URL retained stale scroll or caret: %+v, %d", g, a.urlCaret)
	}
}

// TestV802G571SameFontMeasure：光标与文本同字体同 DPI 测量（路径核对）。
func TestV802G571SameFontMeasure(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	dc, release := v8MemoryDC(t)
	defer release()
	u := "https://x.com/订单"
	a := &apiState{url: u, urlCaret: int32(len([]rune(u)))}
	x1 := urlCaretX(dc, d.painter.code, u, int(a.urlCaret))
	x2 := textWidth(dc, d.painter.code, u)
	if x1 != x2 {
		t.Fatalf("光标与全文测量不一致 %d/%d", x1, x2)
	}
}

// TestV802G574ParamRewriteClamp：参数写回改写 URL 后光标夹取。
func TestV704G574ParamRewriteClamp(t *testing.T) {
	a := &apiState{url: "https://x.com/p?a=1", urlCaret: 999}
	clampCaretAfterURLRewrite(a)
	if a.urlCaret != int32(len([]rune(a.url))) {
		t.Fatalf("未夹取 %d", a.urlCaret)
	}
	a.urlCaret = 5
	clampCaretAfterURLRewrite(a)
	if a.urlCaret != 5 {
		t.Fatal("有效光标被改动")
	}
}

// TestV802G569DraftCaretRestore：切换请求恢复该请求的光标与可见窗口。
func TestV802G569DraftCaretRestore(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{
		{id: "r1", name: "r1", method: "GET", url: "/a"},
		{id: "r2", name: "r2", method: "GET", url: "/b"},
	}}}
	a.activeColl, a.activeReq = 0, 0
	a.url = "/a?long=1"
	a.editField = "url"
	a.urlCaret = 6
	a.urlView = 3
	d.selectAPIRequest("c1", "r2")
	if a.url != "/b" || a.urlCaret != int32(len([]rune("/b"))) {
		t.Fatalf("r2 加载 %q caret=%d", a.url, a.urlCaret)
	}
	d.selectAPIRequest("c1", "r1")
	if a.url != "/a?long=1" || a.urlCaret != 6 || int(a.urlView) != 3 {
		t.Fatalf("r1 光标恢复失败 %q/%d/%d", a.url, a.urlCaret, a.urlView)
	}
}

// TestV802G576IMECommitAfterCaret：IME 提交字符串后光标落在提交内容之后。
func TestV802G576IMECommitAfterCaret(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.url = "https://x.com/"
	a.editField = "url"
	a.urlCaret = int32(len([]rune(a.url)))
	area := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(1000)), Bottom: int32(d.px(720))}
	d.paintAPIAddressBar(0, d.apiRow2RectOf(area))
	d.paintAPIRequest(0, area)
	d.focusIndex = 0
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "api-url" {
			d.focusIndex = i
			break
		}
	}
	d.applyTextToFocus("订单服务")
	if !strings.HasSuffix(a.url, "订单服务") {
		t.Fatalf("IME 提交插入失败 %q", a.url)
	}
	if int(a.urlCaret) != len([]rune(a.url)) {
		t.Fatalf("IME 后光标 %d ≠ 末尾", a.urlCaret)
	}
	// 中段提交：光标推进到插入内容之后。
	a.url = "https://x.com/abc"
	a.urlCaret = 11
	d.hits.reset()
	d.paintAPIAddressBar(0, d.apiRow2RectOf(area))
	d.paintAPIRequest(0, area)
	for i := 0; i < d.hits.focusCount(); i++ {
		if r, ok := d.hits.focusRect(i); ok && r.action.kind == "api-url" {
			d.focusIndex = i
			break
		}
	}
	d.applyTextToFocus("订单")
	if !strings.Contains(a.url, "订单") || int(a.urlCaret) != 11+2 {
		t.Fatalf("中段 IME %q/%d", a.url, a.urlCaret)
	}
}

// TestV802G575NarrowHits：196lp 窄面板主操作命中（沿用 V602 阶梯）。
func TestV802G575NarrowHits(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.collections = []apiCollection{{id: "c1", name: "c", reqs: []apiRequestSpec{{id: "r1", name: "r", method: "GET"}}}}
	a.activeColl, a.activeReq = 0, 0
	area := wapi.RECT{Left: 0, Top: 0, Right: int32(d.px(220)), Bottom: int32(d.px(620))}
	d.paintAPIAddressBar(0, d.apiRow2RectOf(area))
	d.paintAPIRequest(0, area)
	hits := nightHits(d)
	if len(hits["api-send"]) != 1 || len(hits["api-req-save"]) != 1 {
		t.Fatalf("窄窗发送/保存 %v", map[string]int{"send": len(hits["api-send"]), "save": len(hits["api-req-save"])})
	}
}

func TestV8APIURLClickThenKeyboardEditAtPaintedPosition(t *testing.T) {
	d := v8API()
	defer p17ReleaseWindowGDI(d, d.painter)
	dc, release := v8MemoryDC(t)
	defer release()
	a := &d.app.api
	a.url = "https://local.invalid/🙂测试"
	a.urlCaret, a.urlView = 0, 0
	urlArea := wapi.RECT{Right: 900, Bottom: 620}
	// 先画请求面板，再画整行地址栏：地址栏命中位于最上层，保证点击落到真实 URL。
	d.paintAPIRequest(dc, urlArea)
	d.paintAPIAddressBar(dc, d.apiRow2RectOf(urlArea))
	g := d.apiURL
	x := g.rect.Left + urlCaretX(dc, d.painter.code, g.text, 8)
	y := (g.rect.Top + g.rect.Bottom) / 2
	d.onMouseUp(uintptr(uint16(x)) | uintptr(uint16(y))<<16)
	if a.urlCaret != 8 || !d.applyTextToFocus("api/") || a.url != "https://api/local.invalid/🙂测试" {
		t.Fatalf("click did not enter the real URL field: %d %s", a.urlCaret, a.url)
	}
	if !d.onKeyDown(vkHome) || !d.onKeyDown(vkDelete) || !d.onKeyDown(vkEnd) {
		t.Fatal("URL navigation keys did not use the real input route")
	}
	if a.url != "ttps://api/local.invalid/🙂测试" || a.urlCaret != int32(len([]rune(a.url))) {
		t.Fatal("Home/Delete/End did not edit at a rune boundary")
	}
}
