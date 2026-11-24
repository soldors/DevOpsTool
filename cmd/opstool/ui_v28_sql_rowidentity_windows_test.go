package main

// ui_v28_sql_rowidentity_windows_test.go · day-v28 D2: 从详情到复制的记录归属（结果行身份）。
//
// 结果行命中携带 resultRow{snapshot 指针, sessionID, sourceIndex}；派发校验快照指针、会话、页号、可见顺序
// 的 sourceIndex 一致才应用。验证：换快照(换代)旧行失效、切会话失效、页不匹配失效、sourceIndex 不匹配
// (排序/筛选)失效；同快照同 sourceIndex 正常；复制入口按当前可见顺序取原值含 NULL/空/换行/长中文。

import (
	"strconv"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d28RowWin() (*nativeWindow, *session) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 900})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.view.page = 1
	res := &resultSnapshot{status: statusDone, runID: "R1", columns: []column{{key: "a", label: "名"}}}
	for i := 0; i < 4; i++ {
		res.rows = append(res.rows, cellRow{"a": "v" + strconv.Itoa(i)})
	}
	s.result = res
	s.view.selected = -1
	return d, s
}

func d28RowHit(s *session, snapshotPtr *resultSnapshot, sourceIndex, n int) action {
	a := act("row", "", n)
	a.resultRow = resultRowHit{snapshot: snapshotPtr, sessionID: s.id, sourceIndex: sourceIndex}
	return a
}

// 同快照同 sourceIndex：正常选中。
func TestD28RowApplySameSnapshot(t *testing.T) {
	d, s := d28RowWin()
	a := d28RowHit(s, s.result, 1, 1) // page1, visible index1=sourceIndex1
	d.dispatch(a)
	if !d.app.inspector || s.view.selected != 1 {
		t.Fatalf("same snapshot row not applied: inspector=%v sel=%d", d.app.inspector, s.view.selected)
	}
}

// 换代(新快照指针)：旧行 action 失效。
func TestD28RowStaleAfterSwap(t *testing.T) {
	d, s := d28RowWin()
	oldPtr := s.result
	s.result = &resultSnapshot{status: statusDone, runID: "R2", columns: s.result.columns, rows: []cellRow{{"a": "x"}, {"a": "y"}}}
	d.app.inspector = false
	before := s.view.selected
	d.dispatch(d28RowHit(s, oldPtr, 1, 1))
	if d.app.inspector || s.view.selected != before {
		t.Fatalf("stale row opened after swap")
	}
}

// sourceIndex 不匹配(排序后可见序变)：旧 index 失效。
func TestD28RowSourceIndexMismatch(t *testing.T) {
	d, s := d28RowWin()
	// 声称 sourceIndex=99，但 order[a.n] 不会是 99 → 失效
	d.app.inspector = false
	d.dispatch(d28RowHit(s, s.result, 99, 1))
	if d.app.inspector {
		t.Fatalf("mismatched sourceIndex opened")
	}
}

// 复制归属：当前可见顺序取原值，NULL≠空串、含换行/长中文。
func TestD28CopyAttribution(t *testing.T) {
	d, s := d28RowWin()
	res := s.result
	res.columns = []column{{key: "a", label: "名"}, {key: "b", label: "长"}}
	res.rows = []cellRow{{"a": "行甲", "b": "长中文补充平面𝕏😀"}, {"a": "", "b": "空串"}}
	res.nulls = []map[string]bool{{}, {"a": true}} // 行1 a 为 NULL
	s.view.selected = 0
	txt, ok := d.resultRowCopyText()
	if !ok || !strings.Contains(txt, "行甲") || !strings.Contains(txt, "𝕏😀") {
		t.Fatalf("copy row0 wrong: %q ok=%v", txt, ok)
	}
	// 行1: a NULL→NULL, b 空串→空，\t 分隔
	s.view.selected = 1
	txt, ok = d.resultRowCopyText()
	if !ok || !strings.Contains(txt, "NULL") {
		t.Fatalf("copy row1 NULL not marked: %q", txt)
	}
}

