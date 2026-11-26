package main

// ui_v33_sql_regen_windows_test.go · v33 D33-03 结果换代（D3711–D3715）
import (
	"strconv"
	"testing"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func v33regenWin(t *testing.T) (*nativeWindow, *session, uintptr) {
	t.Helper()
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme)}
	d.paintHover = &d.windowHover
	d.panes = map[int]*editor.Pane{}
	d.app.module = moduleSQL
	s := d.app.currentSession()
	s.assetID = "orders-prod"
	s.view.resultTab = 0
	res := &resultSnapshot{status: statusDone, runID: "R1",
		columns: []column{{key: "id", label: "ID", typ: colNumber}}}
	res.rows = make([]cellRow, 5)
	res.nulls = make([]map[string]bool, 5)
	for i := 0; i < 5; i++ {
		res.rows[i] = cellRow{"id": strconv.Itoa(i)}
		res.nulls[i] = map[string]bool{}
	}
	s.result = res
	s.view.selected = 1
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	dc := acquireDC(0)
	if dc == 0 {
		t.Skip("no screen dc")
	}
	return d, s, dc
}

// D3711: 旧行点击（旧快照）不得操作新结果。
func TestV33StaleRowClick(t *testing.T) {
	d, s, dc := v33regenWin(t)
	defer freeDC(0, dc)
	old := s.result
	// 换代
	s.result = &resultSnapshot{status: statusDone, runID: "R2", columns: old.columns,
		rows: []cellRow{{"id": "9"}}, nulls: []map[string]bool{{}}}
	d.app.inspector = false
	h := act("row", "", 1)
	h.resultRow = resultRowHit{snapshot: old, sessionID: s.id, sourceIndex: 1}
	d.dispatch(h)
	if d.app.inspector {
		t.Fatalf("stale row click opened detail")
	}
}

// D3712: 正在复制时切会话，旧动作不得写入剪贴板。
func TestV33CopyThenSwitchSession(t *testing.T) {
	d, s, dc := v33regenWin(t)
	defer freeDC(0, dc)
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	writes := 0
	clipboardWriter = func(owner uintptr, text string) bool { writes++; return true }
	oldSnap := s.result
	s2 := &session{id: 9602, name: "B", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	d.app.active = 1
	h := act("result-copy-row", "", 0)
	h.resultRow = resultRowHit{snapshot: oldSnap, sessionID: s.id, sourceIndex: 1}
	d.dispatch(h)
	if writes != 0 {
		t.Fatalf("stale copy wrote %d times", writes)
	}
}

// D3713: 详情打开后窗口失焦（keyboardFocus=false）重绘不误操作新记录。
func TestV33DetailFocusLossRepaint(t *testing.T) {
	d, s, dc := v33regenWin(t)
	defer freeDC(0, dc)
	s.object, s.objectAsset = "orders", "orders-prod"
	d.app.inspector = true
	d.keyboardFocus = false
	d.paintFrame(dc, d.layout.client, false)
	if !d.app.inspector {
		t.Fatalf("inspector closed by focus loss")
	}
	// 重新获得焦点后仍可用
	d.keyboardFocus = true
	d.paintFrame(dc, d.layout.client, false)
	if !d.app.inspector {
		t.Fatalf("inspector lost after refocus")
	}
}

// D3714: 数据刷新前插后按源行身份仍可定位。
func TestV33RefreshPrependIdentity(t *testing.T) {
	d, s, dc := v33regenWin(t)
	defer freeDC(0, dc)
	sel := visibleRowOrder(s.result, s.view)[s.view.selected]
	// 前插一行
	s.result.rows = append([]cellRow{{"id": "new"}}, s.result.rows...)
	s.result.nulls = append([]map[string]bool{{}}, s.result.nulls...)
	d.updateResultOrder(s, s.view)
	ord := visibleRowOrder(s.result, s.view)
	// 原源行索引整体 +1
	found := -1
	for i, v := range ord {
		if v == sel+1 {
			found = i
			break
		}
	}
	if found < 0 {
		t.Fatalf("prepended source row %d not found", sel+1)
	}
	if s.view.selected >= len(ord) {
		t.Fatalf("selection out of range after prepend")
	}
}

// D3715: 选中行消失（过滤）后安全收敛。
func TestV33SelectedRowDisappears(t *testing.T) {
	d, s, dc := v33regenWin(t)
	defer freeDC(0, dc)
	s.view.selected = 4 // 源行 4
	s.view.filter = "id=0"
	d.updateResultOrder(s, s.view)
	ord := visibleRowOrder(s.result, s.view)
	d.onResultRowKey(vkDown)
	if s.view.selected != -1 && s.view.selected >= len(ord) {
		t.Fatalf("selection not converged: %d visible=%d", s.view.selected, len(ord))
	}
}

