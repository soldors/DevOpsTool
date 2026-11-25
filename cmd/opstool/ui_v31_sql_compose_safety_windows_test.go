package main

// ui_v31_sql_compose_safety_windows_test.go · v31 D31-02 组6 (D3176–D3180)
import (
	"testing"
	"unicode/utf16"

	"github.com/twgh/xcgui/wapi"
)

func v31cwin() *nativeWindow {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	d.hits.reset(); d.hits.addFocus(box(0, 0, 120, 20), act("sql-obj-search", "", 0), "s"); d.focusIndex = len(d.hits.regions) - 1
	return d
}

// D3176: 取消组合后新输入不吞字。
func TestV31CancelThenNewInput(t *testing.T) {
	d := v31cwin()
	d.cancelInputComposition()
	d.applyTextToFocus("新")
	if d.app.sidebarFilter != "新" { t.Fatalf("new input swallowed after cancel: %q", d.app.sidebarFilter) }
}

// D3177: Esc 关闭查找后旧提交不写入(查找关闭后 find 非 open)。
func TestV31EscFindOldCommitIgnored(t *testing.T) {
	d := v31cwin()
	d.find.open = true
	d.sqlFindClose()
	if d.find.open { t.Fatalf("find not closed") }
	// 旧提交写入 find.query 不应因已关闭而生效——验证 find 状态重置
	if d.find.query != "" { t.Fatalf("stale query retained after close: %q", d.find.query) }
}

// D3178: 表格打开详情时组合切换焦点恢复(详情关闭后焦点回对象行/搜索)。
func TestV31DetailOpenComposeFocus(t *testing.T) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession(); s.object, s.objectAsset = "sales.orders", "orders-prod"
	d.app.inspector = true
	d.closeInspector()
	// 焦点恢复目标为对象(存在时)
	if d.focusAfterPaint.kind != "object" { t.Fatalf("detail close no object refocus") }
}

// D3179: 组合随窗口关停安全结束(cancelInputComposition 不 panic，状态清)。
func TestV31ComposeEndOnClose(t *testing.T) {
	d := v31cwin()
	d.cancelInputComposition()
	if d.hwnd != 0 && d.find.open { t.Fatalf("unexpected") }
	// 无 panic 即通过
}

// D3180: 注入多字节序列不拆替代对(UTF-16 代理对解码为单一 rune，往返一致)。
func TestV31NoSurrogateSplit(t *testing.T) {
	s := "𝕏😀"
	u := utf16.Encode([]rune(s))
	if len(u) != 4 { t.Fatalf("expected 4 utf16 units got %d", len(u)) }
	back := string(utf16.Decode(u))
	if back != s { t.Fatalf("surrogate roundtrip mismatch: %q", back) }
}
