package main

// V705 · Scintilla 查找选区/键盘/IME 回归。

import "testing"

func TestV705FindMatchesUTF8ByteRange(t *testing.T) {
	txt := "-- 订单状态\nSELECT * FROM orders WHERE 状态 = '已支付'"
	ms := findMatches(txt, "状态")
	if len(ms) != 2 {
		t.Fatalf("matches=%d want 2", len(ms))
	}
	for _, m := range ms {
		if !utf8RangeValid(txt, m[0], m[1]) {
			t.Fatalf("range invalid: %v", m)
		}
		// 中文“状态”应占 6 字节（UTF-8）。
		if m[1]-m[0] != 6 {
			t.Fatalf("CN match len=%d want 6", m[1]-m[0])
		}
	}
	// 大小写不敏感（英文）。
	if ms := findMatches("Select SELECT select", "select"); len(ms) != 3 {
		t.Fatalf("ci matches=%d want 3", len(ms))
	}
}

func TestV705UTF8RangeRejectsSplitRune(t *testing.T) {
	if utf8RangeValid("中文", 1, 3) || utf8RangeValid("中文", 0, 4) || !utf8RangeValid("中文", 0, 3) {
		t.Fatal("invalid UTF-8 boundary classification")
	}
}

func TestV705FindDocChangeRefreshes(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	s := d.app.currentSession()
	s.text = "SELECT 1; SELECT 2;"
	d.sqlFindOpen()
	d.sqlFindAppend("select")
	if len(d.find.matches) != 2 {
		t.Fatalf("initial matches=%d", len(d.find.matches))
	}
	// 文档变化（模拟编辑后）→ sqlFindMove 检测到 document 不同并 refresh。
	s.text = "SELECT 1; SELECT 2; SELECT 3;"
	d.sqlFindNext()
	if len(d.find.matches) != 3 {
		t.Fatalf("after doc change matches=%d want 3", len(d.find.matches))
	}
}

func TestV705FindStatusStates(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.app.currentSession().text = "aa aa aa"
	d.sqlFindOpen()
	if d.sqlFindStatus() != "" {
		t.Fatalf("empty query status=%q", d.sqlFindStatus())
	}
	d.find.query = "aa"
	d.sqlFindRefresh()
	if d.sqlFindStatus() != "1/3" {
		t.Fatalf("status=%q want 1/3", d.sqlFindStatus())
	}
	d.find.query = "zzz"
	d.sqlFindRefresh()
	if d.sqlFindStatus() != "无匹配" {
		t.Fatalf("status=%q want 无匹配", d.sqlFindStatus())
	}
}
