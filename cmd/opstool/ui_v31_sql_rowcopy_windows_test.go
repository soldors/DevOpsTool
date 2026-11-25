package main

// ui_v31_sql_rowcopy_windows_test.go · v31 D31-03 组3 (D3211–D3215)
import (
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func v31cp() (*nativeWindow, *session) {
	d := makeAnchorWindow(); d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	s := d.app.currentSession(); s.view.resultTab = 0
	s.result = &resultSnapshot{status: statusDone, runID: "r", columns: []column{{key: "a", label: "A"}, {key: "b", label: "B"}}}
	s.result.rows = []cellRow{{"a": "ORD-2026-0000000001", "b": ""}}
	s.result.nulls = []map[string]bool{{"b": true}}
	s.view.selected = 0
	return d, s
}

// D3211: NULL 与空串原值各自显示(cellOriginal 区分)。
func TestV31NullEmptyDisplay(t *testing.T) {
	_, s := v31cp()
	v, isn := cellOriginal(s.result, 0, "b")
	if !isn || v != "NULL" { t.Fatalf("NULL not shown: %q %v", v, isn) }
	// 空串(非NULL)
	s.result.nulls[0] = map[string]bool{}
	v2, isn2 := cellOriginal(s.result, 0, "b")
	if isn2 || v2 != "" { t.Fatalf("empty string wrong: %q %v", v2, isn2) }
}

// D3212: 长订单号与 CJK 文本复制不截断(rowOriginal 完整)。
func TestV31LongCopyNoTrunc(t *testing.T) {
	_, s := v31cp()
	s.result.rows[0]["b"] = "长中文𝕏😀"
	s.result.nulls[0] = map[string]bool{}
	txt := rowOriginal(s.result, 0, s.result.columns)
	if !strings.Contains(txt, "ORD-2026-0000000001") || !strings.Contains(txt, "𝕏😀") { t.Fatalf("copy truncated: %q", txt) }
}

// D3213: 按下复制后切会话：旧行动作失效(快照/session 不匹配)。
func TestV31PressThenSwitchInvalid(t *testing.T) {
	d, s := v31cp()
	old := s.result
	s2 := &session{id: s.id + 100, name: "b", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2); d.app.active = len(d.app.sessions) - 1
	d.app.inspector = false
	h := act("row", "", 0); h.resultRow = resultRowHit{snapshot: old, sessionID: s.id, sourceIndex: 0}
	d.dispatch(h)
	if d.app.inspector { t.Fatalf("old action after session switch opened") }
}

// D3214: 按下后结果换代：旧快照不写入(copyResultRowAction 读当前快照，非旧)。
func TestV31PressThenSwapNoWrite(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	d, s := v31cp()
	// 换代
	s.result = &resultSnapshot{status: statusDone, runID: "r2", columns: s.result.columns, rows: []cellRow{{"a": "NEW", "b": "x"}}}
	s.result.nulls = []map[string]bool{{}}
	writes := 0
	clipboardWriter = func(owner uintptr, text string) bool { writes++; if !strings.Contains(text, "NEW") { t.Fatalf("should write current NEW row, got %q", text) }; return true }
	// 复制走当前快照(应写 NEW，正确)；此验证不写成旧——即复制始终当前快照
	d.copyResultRowAction()
	if writes != 1 { t.Fatalf("expected 1 write got %d", writes) }
}

// D3215: 复制按钮聚焦 Enter 路径(dispatch result-copy-row 复制当前行)。
func TestV31CopyButtonEnter(t *testing.T) {
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	d, _ := v31cp()
	writes := 0
	clipboardWriter = func(owner uintptr, text string) bool { writes++; return true }
	d.hits.reset(); d.hits.addFocus(box(0, 0, 80, 24), act("result-copy-row", "", 0), "复制"); d.focusIndex = len(d.hits.regions) - 1
	d.dispatch(act("result-copy-row", "", 0))
	if writes != 1 { t.Fatalf("copy-btn dispatch writes=%d", writes) }
}

