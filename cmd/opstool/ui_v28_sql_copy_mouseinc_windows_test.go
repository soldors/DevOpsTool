package main

// ui_v28_sql_copy_mouseinc_windows_test.go · day-v28 D2 增量: 复制按钮按下→释放间结果换代不误写。
//
// 按下复制按钮记录归属(会话/快照/源行)；释放前结果替换为新快照并重绘，释放时应失效无写入。
// 同一记录正常点击、Enter、Ctrl+C 分别复验可复制。

import (
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func d28IncCopyWin() (*nativeWindow, *session, *int, *string) {
	d := makeAnchorWindow()
	d.app.module = moduleSQL
	d.hwnd = 1
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "R1", columns: []column{{key: "a", label: "名"}}, rows: []cellRow{{"a": "ROW1"}}}
	s.view.selected = 0
	writes := 0
	last := ""
	clipboardWriter = func(owner uintptr, text string) bool { writes++; last = text; return true }
	return d, s, &writes, &last
}

func mkLP(x, y int32) uintptr { return uintptr(uint32(x)) | uintptr(uint32(y))<<16 }

func TestD28CopySwapBetweenPressRelease(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	d, s, writes, _ := d28IncCopyWin()
	copyR := box(100, 100, 80, 24)
	d.hits.reset()
	d.hits.add(copyR, act("result-copy-row", "", 0), "复制本行原值")
	lp := mkLP(copyR.Left+5, copyR.Top+5)
	d.onMouseDown(lp)
	s.result = &resultSnapshot{status: statusDone, runID: "R2", columns: s.result.columns, rows: []cellRow{{"a": "NEWROW"}}}
	s.view.selected = 0
	d.hits.reset()
	d.hits.add(copyR, act("result-copy-row", "", 0), "复制本行原值")
	d.onMouseUp(lp)
	if *writes != 0 {
		t.Fatalf("copy wrote during swapped result: writes=%d", *writes)
	}
}

func TestD28CopyNormalClickWrites(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	d, _, writes, last := d28IncCopyWin()
	copyR := box(100, 100, 80, 24)
	d.hits.reset()
	d.hits.add(copyR, act("result-copy-row", "", 0), "复制本行原值")
	lp := mkLP(copyR.Left+5, copyR.Top+5)
	d.onMouseDown(lp)
	d.onMouseUp(lp)
	if *writes != 1 || *last != "ROW1" {
		t.Fatalf("normal click copy wrong: writes=%d last=%q", *writes, *last)
	}
}

func TestD28CopyCtrlCAndEnter(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	d, _, writes, _ := d28IncCopyWin()
	if !d.copyResultRowShortcut() || *writes != 1 {
		t.Fatalf("ctrl+c copy failed writes=%d", *writes)
	}
	d.app.currentSession().view.selected = 0
	d.dispatch(act("result-copy-row", "", 0))
	if *writes != 2 {
		t.Fatalf("copy-btn dispatch copy failed writes=%d", *writes)
	}
}
