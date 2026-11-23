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

func TestV705SelectionAfterFindClose(t *testing.T) {
	// 有用户选区：恢复。
	if sel, ok := selectionAfterFindClose(true, [2]int{5, 12}); !ok || sel != [2]int{5, 12} {
		t.Fatalf("should restore user sel: %v %v", sel, ok)
	}
	// 无用户选区：不恢复。
	if _, ok := selectionAfterFindClose(false, [2]int{5, 12}); ok {
		t.Fatal("should not restore when no user sel")
	}
	// 退化空选区：不恢复。
	if _, ok := selectionAfterFindClose(true, [2]int{5, 5}); ok {
		t.Fatal("empty saved sel should not restore")
	}
}

func TestV705RunIgnoresFindHighlight(t *testing.T) {
	// 查找高亮 (findSel) 存在但无用户选区 → 不作为执行片段。
	if _, _, ok := runUsesUserSelection(true, [2]int{10, 20}, [2]int{0, 0}); ok {
		t.Fatal("find highlight must not be treated as user selection")
	}
	// 有用户选区 → 用之。
	s, e, ok := runUsesUserSelection(true, [2]int{10, 20}, [2]int{30, 42})
	if !ok || s != 30 || e != 42 {
		t.Fatalf("user sel %d-%d ok=%v", s, e, ok)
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
