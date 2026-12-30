package main

// ui_v33_shell_focus_windows_test.go · v33 D33-01 会话恢复（D3601–D3605）
import (
	"runtime"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/editor"
)

func v33win(t *testing.T) (*nativeWindow, uintptr) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	app := newAppState()
	d := &nativeWindow{app: app, dpi: 96, painter: newNativePainter(96, app.theme), hwnd: 0}
	d.paintHover = &d.windowHover
	d.app.module = moduleSQL
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	// Paint layout for focus assertions in memory, independent of desktop windows.
	buffer, _, ok := newIconBitmap(0, 1280)
	if !ok {
		t.Skip("no memory DIB")
	}
	t.Cleanup(buffer.release)
	return d, buffer.dc
}

func v33focusKind(d *nativeWindow) string {
	if r, ok := d.hits.focusRect(d.focusIndex); ok {
		return r.action.kind
	}
	return ""
}

// v33addPane 给会话挂一个真实 Scintilla 面板（若可用）。
func v33addPane(t *testing.T, d *nativeWindow, s *session, text string) *editor.Pane {
	t.Helper()
	lib, err := editor.Load()
	if err != nil {
		return nil
	}
	parent := v22CreateParent(t)
	pane, err := lib.NewPane(parent, "", 96, false, func(editor.Shortcut) bool { return false })
	if err != nil {
		return nil
	}
	pane.SetText(text)
	// Scintilla 在高负载下偶发延迟应用文档内容：有界重试直到文本真正生效，
	// 避免后续断言基于空文档产生与功能无关的偶发失败。
	deadline := time.Now().Add(time.Second)
	for pane.GetText() != text && time.Now().Before(deadline) {
		pane.SetText(text)
		time.Sleep(2 * time.Millisecond)
	}
	if d.panes == nil {
		d.panes = map[int]*editor.Pane{}
	}
	d.panes[s.id] = pane
	return pane
}

// D3601: 编辑器活动标签按稳定会话身份恢复（含修前对照）。
func TestV33SessionStableFocusRestore(t *testing.T) {
	d, dc := v33win(t)
	s2 := &session{id: 9002, name: "B", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	if len(d.app.sessions) < 2 {
		t.Fatalf("need two sessions")
	}
	s1 := d.app.sessions[0]
	s1.assetID = "orders-prod"
	// 结果网格的现行焦点单元是虚拟滚动的行（grid-row），不再有整体 result-grid 容器。
	s1.result = &resultSnapshot{status: statusDone, runID: "v33",
		columns: []column{{key: "c", label: "值"}},
		rows:    []cellRow{{"c": "值00"}, {"c": "值01"}}}

	// 会话 A：焦点停在结果网格行
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 120, 24), act("sql-obj-search", "", 0), "搜索")
	d.hits.addFocus(wapi.RECT{Left: d.layout.results.Left + 4, Top: d.layout.results.Top + 4,
		Right: d.layout.results.Left + 84, Bottom: d.layout.results.Top + 24}, act("grid-row", "", 0), "结果")
	d.keyboardFocus = true
	d.focusIndex = 1
	d.paintFrame(dc, d.layout.client, false) // 记录 A 的焦点（grid-row）
	if got := v33focusKind(d); got == "" {
		t.Fatalf("no focus after first paint")
	}
	memo := d.focusMemory[d.currentFocusView()]
	if memo.kind != "grid-row" {
		t.Fatalf("memo=%q want grid-row", memo.kind)
	}

	// 切到会话 B 并绘制一次，再切回 A
	d.activateSession(1)
	d.paintFrame(dc, d.layout.client, false)
	d.activateSession(0)
	d.paintFrame(dc, d.layout.client, false)

	// 修后：焦点回到 A 的结果网格行（稳定会话身份）
	if got := v33focusKind(d); got != "grid-row" {
		t.Fatalf("after tab switch back focus=%q want grid-row", got)
	}

	// 修前对照：清空记忆模拟旧行为，焦点落到首个命中项（搜索框）
	clear(d.focusMemory)
	d.focusIndex = 0
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got == "grid-row" {
		t.Fatalf("pre-fix control unexpectedly kept grid focus")
	}
}

// D3602: 查找匹配状态按会话身份隔离，切回后查找仍指向原会话文档。
func TestV33FindStatePerSession(t *testing.T) {
	d, _ := v33win(t)
	s2 := &session{id: 9003, name: "B", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	s1 := d.app.sessions[0]
	s1.assetID = "orders-prod"
	s2.assetID = "orders-prod"
	lib, err := editor.Load()
	if err != nil {
		t.Skip("editor unavailable")
	}
	_ = lib
	p1 := v33addPane(t, d, s1, "SELECT alpha FROM t; SELECT alpha FROM u;")
	p2 := v33addPane(t, d, s2, "SELECT beta FROM v;")
	if p1 == nil || p2 == nil {
		t.Skip("panes unavailable")
	}
	defer p1.Destroy()
	defer p2.Destroy()

	// A 中开启查找并定位第一个匹配
	d.activateSession(0)
	d.find.open = true
	d.find.query = "alpha"
	d.find.document = p1.GetText()
	d.find.originalText = p1.GetText()
	d.find.matches = findMatches(p1.GetText(), "alpha")
	d.find.current = 0
	d.find.pane = p1
	if len(d.find.matches) != 2 {
		t.Fatalf("matches=%d want 2", len(d.find.matches))
	}
	// 切到 B：查找关闭且高亮不串（沿用 v32 语义）
	d.activateSession(1)
	if d.find.open {
		t.Fatalf("find not closed on tab switch")
	}
	// 切回 A：查找状态归属仍为 A 的文档（可重开且命中数按 A 计算）
	d.activateSession(0)
	if d.find.pane != nil && d.find.pane != p1 {
		t.Fatalf("find pane belongs to wrong session")
	}
	if got := len(findMatches(p1.GetText(), "alpha")); got != 2 {
		t.Fatalf("A matches=%d want 2", got)
	}
	if got := len(findMatches(p2.GetText(), "alpha")); got != 0 {
		t.Fatalf("B matches=%d want 0", got)
	}
}

// D3603: 窗口重排后焦点按原动作重新定位（1280 → 900 紧凑）。
func TestV33ReflowKeepsFocus(t *testing.T) {
	d, dc := v33win(t)
	d.app.currentSession().assetID = "orders-prod"
	d.keyboardFocus = true
	d.hits.reset()
	d.hits.addFocus(box(0, 0, 120, 24), act("sql-obj-search", "", 0), "搜索")
	d.hits.addFocus(wapi.RECT{Left: 600, Top: 120, Right: 700, Bottom: 144}, act("run", "", 0), "执行查询")
	d.focusIndex = 1
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "run" {
		t.Fatalf("initial focus=%q want run", got)
	}
	// 重排到 900 宽（compact）：执行按钮仍在
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 900, Bottom: 600})
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "run" {
		t.Fatalf("after reflow focus=%q want run", got)
	}
	// 再回到 1280：仍应保持
	d.layout = d.computeLayout(wapi.RECT{Left: 0, Top: 0, Right: 1280, Bottom: 800})
	d.paintFrame(dc, d.layout.client, false)
	if got := v33focusKind(d); got != "run" {
		t.Fatalf("after restore focus=%q want run", got)
	}
}

// D3604: 反向选区按会话身份保持（切标签往返）。
func TestV33ReverseSelectionPerSession(t *testing.T) {
	d, _ := v33win(t)
	s2 := &session{id: 9004, name: "B", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	s1 := d.app.sessions[0]
	s1.assetID = "orders-prod"
	p1 := v33addPane(t, d, s1, "abcdef")
	p2 := v33addPane(t, d, s2, "abcdef")
	if p1 == nil || p2 == nil {
		t.Skip("panes unavailable")
	}
	defer p1.Destroy()
	defer p2.Destroy()
	d.activateSession(0)
	p1.SetSelection(5, 2) // 反向
	p2.SetSelection(1, 4)
	a, c := p1.SelectionEndpoints()
	if a != 5 || c != 2 {
		t.Fatalf("pane1 selection=%d,%d", a, c)
	}
	d.activateSession(1)
	d.activateSession(0)
	a2, c2 := p1.SelectionEndpoints()
	if a2 != 5 || c2 != 2 {
		t.Fatalf("reverse selection lost across tabs: %d,%d", a2, c2)
	}
}

// D3605: 每会话首可见行按会话身份保持。
func TestV33FirstVisiblePerSession(t *testing.T) {
	d, _ := v33win(t)
	s2 := &session{id: 9005, name: "B", assetID: "orders-prod", view: defaultView()}
	d.app.sessions = append(d.app.sessions, s2)
	s1 := d.app.sessions[0]
	s1.assetID = "orders-prod"
	p1 := v33addPane(t, d, s1, "l0\nl1\nl2\nl3\nl4\nl5")
	p2 := v33addPane(t, d, s2, "x0\nx1\nx2\nx3")
	if p1 == nil || p2 == nil {
		t.Skip("panes unavailable")
	}
	defer p1.Destroy()
	defer p2.Destroy()
	d.activateSession(0)
	p1.SetFirstVisibleLine(3)
	p2.SetFirstVisibleLine(1)
	d.activateSession(1)
	d.activateSession(0)
	if got := p1.FirstVisibleLine(); got != 3 {
		t.Fatalf("session A first visible=%d want 3", got)
	}
	if got := p2.FirstVisibleLine(); got != 1 {
		t.Fatalf("session B first visible=%d want 1", got)
	}
}

func TestV33MissingRowDoesNotMoveFocusToAnotherRow(t *testing.T) {
	app := newAppState()
	d := &nativeWindow{app: app}
	// Use the rendered actions directly to simulate an asynchronous page replacement.
	old := act2("catalog-item", "asset", "old")
	newRow := act2("catalog-item", "asset", "new")
	d.hits.addFocus(box(10, 10, 60, 18), old, "old")
	d.keyboardFocus, d.focusIndex = true, 0
	target := d.focusTargetForPaint()

	d.hits.reset()
	d.hits.addFocus(box(10, 10, 60, 18), newRow, "new")
	d.restorePaintedFocus(target)
	if d.focusIndex != -1 {
		t.Fatalf("deleted row focus moved to an unrelated row: %d", d.focusIndex)
	}
}
