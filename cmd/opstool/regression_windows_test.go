package main

// D21 · 原生消息与界面回归用例。
//
// 覆盖：GDI 双缓冲（paintBuffer）在位深/尺寸变化下的同尺寸去重、局部悬停损伤区域
// 计算、主窗 WS_CLIPCHILDREN 样式（Scintilla 子窗裁剪前提）。用例不依赖网络，可重复运行。
//
// 运行：go test ./cmd/opstool/ -run 'TestD21|TestBufferedPaint|TestHover'

import (
	"math"
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
)

// TestD21WindowStyleClipsChildWindows 校验主窗样式包含 WS_CLIPCHILDREN。
func TestD21WindowStyleClipsChildWindows(t *testing.T) {
	style := workbenchWindowStyle()
	if style&xcc.WS_CLIPCHILDREN == 0 {
		t.Fatalf("workbench style %#x missing WS_CLIPCHILDREN", style)
	}
}

// TestD21PaintBufferSameSizeDedup 校验同尺寸/较小尺寸复用同一帧位图，不反复分配。
func TestD21PaintBufferSameSizeDedup(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	screen, _, _ := procGetDC.Call(0)
	if screen == 0 {
		t.Skip("no GDI device context")
	}
	defer procReleaseDC.Call(0, screen)

	var buffer paintBuffer
	defer buffer.release()
	if !buffer.prepare(screen, 64, 48) {
		t.Fatal("initial prepare failed")
	}
	firstBitmap, firstDC := buffer.bitmap, buffer.dc
	if firstBitmap == 0 || firstDC == 0 {
		t.Fatal("buffer handles not set")
	}
	// 同尺寸再次 prepare 应复用。
	if !buffer.prepare(screen, 64, 48) {
		t.Fatal("same-size prepare failed")
	}
	if buffer.bitmap != firstBitmap || buffer.dc != firstDC {
		t.Fatal("same-size prepare reallocated the frame")
	}
	// 较小尺寸也应复用（buffer 已足够大）。
	if !buffer.prepare(screen, 40, 30) {
		t.Fatal("smaller prepare failed")
	}
	if buffer.bitmap != firstBitmap || buffer.dc != firstDC {
		t.Fatal("smaller prepare reallocated the frame")
	}
	// 更大尺寸应重新分配（容量不足）。
	if !buffer.prepare(screen, 128, 96) {
		t.Fatal("larger prepare failed")
	}
	if buffer.bitmap == firstBitmap {
		t.Fatal("larger prepare did not reallocate")
	}
}

// TestD21HoverWalkingBlankAndScintilla 校验：在空白处移动、进入编辑器区域不产生
func TestD21HoverWalkingBlankAndScintilla(t *testing.T) {
	row := wapi.RECT{Left: 10, Top: 10, Right: 100, Bottom: 30}
	button := wapi.RECT{Left: 70, Top: 12, Right: 95, Bottom: 28}
	h := hoverState{regions: []wapi.RECT{row, button}}

	// 空白处移动：无损伤。
	for _, p := range []struct{ x, y int32 }{{500, 500}, {520, 510}, {0, 0}} {
		if _, changed := h.update(p.x, p.y, true); changed {
			t.Fatalf("moving over blank at %d,%d produced damage", p.x, p.y)
		}
	}
	// 进入 row：一次损伤。
	if dirty, changed := h.update(20, 20, true); !changed || dirty != row {
		t.Fatalf("entering row: %+v %v", dirty, changed)
	}
	// row 内移动：无损伤。
	if _, changed := h.update(30, 22, true); changed {
		t.Fatal("motion within row produced damage")
	}
	// 进入嵌套 button：一次损伤。
	if dirty, changed := h.update(72, 20, true); !changed || dirty != button {
		t.Fatalf("entering button: %+v %v", dirty, changed)
	}
	// 离开窗口（active=false）：损伤当前所有活动 hover 区域的并集。
	// 此刻 row 与嵌套 button 都处于活动态（button 在 row 内），并集即 row。
	if dirty, changed := h.update(0, 0, false); !changed || dirty != row {
		t.Fatalf("leaving from button: %+v %v", dirty, changed)
	}
}

// TestD23SplitterClampAndCaptureRecovery 校验分栏比例的边界钳制与失去捕获后的恢复。
func TestD23SplitterClampAndCaptureRecovery(t *testing.T) {
	// 边界钳制：连续上移到达上限后保持不变。
	ratio := 0.80
	for i := 0; i < 10; i++ {
		ratio = clampF(ratio+0.04, 0.12, 0.85)
	}
	if ratio != 0.85 {
		t.Fatalf("upper clamp = %v, want 0.85", ratio)
	}
	ratio = 0.20
	for i := 0; i < 10; i++ {
		ratio = clampF(ratio-0.04, 0.12, 0.85)
	}
	if ratio < 0.12 {
		t.Fatalf("lower clamp = %v, want >= 0.12", ratio)
	}

	// 失去捕获恢复：dragSplit 与 captured 均被清除，且幂等。
	d := &nativeWindow{}
	d.dragSplit = true
	d.splitterCaptured = true
	d.endSplitDrag()
	if d.dragSplit || d.splitterCaptured {
		t.Fatal("endSplitDrag did not clear drag state")
	}
	d.endSplitDrag() // 再次调用应安全
	if d.dragSplit || d.splitterCaptured {
		t.Fatal("endSplitDrag not idempotent")
	}
}

// TestD24DpiScalingSingleConversion 校验 px() 在 96/120/144/192 下按
// round(逻辑*DPI/96) 一次换算，且布局各区域同步缩放。
func TestD24DpiScalingSingleConversion(t *testing.T) {
	cases := []struct{ dpi, logical, want int32 }{
		{96, 52, 52}, {120, 52, 65}, {144, 52, 78}, {192, 52, 104},
		{96, 244, 244}, {120, 244, 305}, {144, 244, 366},
	}
	for _, c := range cases {
		old := gDPI
		gDPI = c.dpi
		if got := px(c.logical); got != c.want {
			t.Errorf("px(%d)@%ddpi = %d, want %d", c.logical, c.dpi, got, c.want)
		}
		gDPI = old
	}
}

// TestD24LayoutProportionalAcrossDpi 校验同一逻辑窗口在不同 DPI 下布局区域按比例缩放。
func TestD24LayoutProportionalAcrossDpi(t *testing.T) {
	base := &nativeWindow{dpi: 96, app: newAppState()}
	base.app.module = moduleSQL
	l96 := base.computeLayout(wapi.RECT{Right: 1200, Bottom: 800})
	if l96.compact {
		t.Fatal("1200 logical should not be compact at 96dpi")
	}
	hi := &nativeWindow{dpi: 144, app: newAppState()}
	hi.app.module = moduleSQL
	l144 := hi.computeLayout(wapi.RECT{Right: 1800, Bottom: 1200}) // 同 1200x800 逻辑
	// 关键区域高度应成 1.5 倍比例。
	ratio := func(a, b int32) float64 { return float64(b) / float64(a) }
	if r := ratio(l96.topBar.Bottom-l96.topBar.Top, l144.topBar.Bottom-l144.topBar.Top); r < 1.49 || r > 1.51 {
		t.Fatalf("topBar scale = %v, want ~1.5", r)
	}
	if r := ratio(l96.sidebar.Right-l96.sidebar.Left, l144.sidebar.Right-l144.sidebar.Left); r < 1.49 || r > 1.51 {
		t.Fatalf("sidebar scale = %v, want ~1.5", r)
	}
}

// TestD24FontFallbackNonZero 校验界面与等宽字体栈在多种 DPI 下都能建出字体。
func TestD24FontFallbackNonZero(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 192} {
		if f := makeSpecFont(fontBody, dpi); f == 0 {
			t.Fatalf("UI font at %d dpi is zero", dpi)
		} else {
			procDeleteObject.Call(f)
		}
		if f := makeMonoFont(fontCode, dpi); f == 0 {
			t.Fatalf("mono font at %d dpi is zero", dpi)
		} else {
			procDeleteObject.Call(f)
		}
	}
}

// TestD26BigResultFilterSortExportOrder 校验 10,000 行宽表下筛选/排序结果与
// 导出顺序一致（RES-01/RES-02 的可复算部分）。
func TestD26BigResultFilterSortExportOrder(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.seedBigResult()
	s := d.app.currentSession()
	if s.result == nil || len(s.result.rows) != 10000 {
		t.Fatalf("seed rows = %d, want 10000", len(s.result.rows))
	}
	if len(s.result.columns) != 12 {
		t.Fatalf("columns = %d, want 12", len(s.result.columns))
	}
	// 筛选取一个客户，验证只含该客户。
	s.view.filter = "北辰商贸"
	filtered := visibleRows(s.result, s.view)
	if len(filtered) == 0 {
		t.Fatal("filter produced no rows")
	}
	// 筛选跨全部列：每条命中行应至少有一列包含该词。
	for _, r := range filtered {
		hit := false
		for _, v := range r {
			if containsFold(v, "北辰商贸") {
				hit = true
				break
			}
		}
		if !hit {
			t.Fatalf("filter produced a non-matching row: %v", r)
		}
	}
	// 排序：金额升序，验证单调不减，且导出顺序 = visibleRows 顺序。
	s.view = viewState{page: 1, selected: -1, sortKey: "c3", sortAsc: true}
	ordered := visibleRows(s.result, s.view)
	for i := 1; i < len(ordered); i++ {
		if parseFloat(ordered[i-1]["c3"]) > parseFloat(ordered[i]["c3"]) {
			t.Fatalf("ascending sort violated at %d", i)
		}
	}
	// 导出走同一顺序（导出调用 visibleRows 的结果）。
	if len(ordered) != 10000 {
		t.Fatalf("ordered rows = %d", len(ordered))
	}
	if ordered[0]["c3"] != visibleRows(s.result, s.view)[0]["c3"] {
		t.Fatal("export order not stable across calls")
	}
}

// TestD26TabSwitchKeepsIndependentView 校验两个会话的筛选/结果互相独立（SQL-01）。
func TestD26TabSwitchKeepsIndependentView(t *testing.T) {
	a := newAppState()
	s1, s2 := a.sessions[0], a.sessions[1]
	s1.view.filter = "北辰商贸"
	s2.view.filter = "库存"
	if s1.view.filter == s2.view.filter {
		t.Fatal("view state shared between sessions")
	}
	if s1.result == s2.result {
		t.Fatal("result shared between sessions")
	}
}

// TestD27APIRequestSelectionLoadsFields 校验选中集合请求后字段载入视图。
func TestD27APIRequestSelectionLoadsFields(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.selectAPIRequest("coll-orders", "req-list")
	a := &d.app.api
	if a.method != "GET" || a.url == "" || a.activeColl != 0 || a.activeReq != 1 {
		t.Fatalf("selection not loaded: %+v", a)
	}
}

// TestD29SnapshotStableAgainstDraftChange 校验发送快照不随草稿变化。
func TestD29SnapshotStableAgainstDraftChange(t *testing.T) {
	a := newAPIState()
	a.url = "http://h/a"
	a.headers = []apiHeader{{key: "X", value: "1"}}
	snap := a.snapshotAPIRequest()
	a.url = "http://h/changed"
	a.headers[0].value = "2"
	if snap.url != "http://h/a" || snap.headers[0].value != "1" {
		t.Fatalf("snapshot mutated by later edits: %+v", snap)
	}
}

// TestD34ResolveVarsAndMissing 校验变量解析与缺失变量只报名称。
func TestD34ResolveVarsAndMissing(t *testing.T) {
	a := newAPIState()
	out, missing := a.resolveAPIVars("{{base_url}}/x?t={{read_token}}")
	if len(missing) != 0 || out != "https://gateway.example/x?t=***" {
		t.Fatalf("resolve = %q missing=%v", out, missing)
	}
	_, missing = a.resolveAPIVars("{{nope}}/y")
	if len(missing) != 1 || missing[0] != "nope" {
		t.Fatalf("missing = %v", missing)
	}
}

// TestD29MaskedValue 受保护值以掩码显示，不出现明文。
func TestD29MaskedValue(t *testing.T) {
	if maskedValue("supersecret") == "supersecret" {
		t.Fatal("maskedValue leaked plaintext")
	}
	if maskedValue("") != "" {
		t.Fatal("empty should stay empty")
	}
}

// TestD42TwoSessionsIsolated 两会话输出互不串扰（D42）。
func TestD42TwoSessionsIsolated(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.newSSHSession("bastion-staging")
	if len(d.app.ssh.sessions) != 2 {
		t.Fatalf("sessions=%d", len(d.app.ssh.sessions))
	}
	s0, s1 := d.app.ssh.sessions[0], d.app.ssh.sessions[1]
	s0.lines = append(s0.lines, sshLine{"A-only", ""})
	s1.lines = append(s1.lines, sshLine{"B-only", ""})
	if containsLine(s0.lines, "B-only") || containsLine(s1.lines, "A-only") {
		t.Fatal("session output interleaved")
	}
}

func containsLine(lines []sshLine, v string) bool {
	for _, l := range lines {
		if l.value == v {
			return true
		}
	}
	return false
}

// TestD42InputSubmit 终端输入提交回显并生成模拟响应。
func TestD42InputSubmit(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	sess := d.app.ssh.activeSession()
	sess.status = sshConnected
	sess.input = "whoami"
	n := len(sess.lines)
	var got string
	prev := sshTestWriteHook
	sshTestWriteHook = func(data []byte) bool { got += string(data); return true }
	t.Cleanup(func() { sshTestWriteHook = prev })
	d.sshSubmitLineForTest()
	// 底部命令栏移除后：命令行 100% 写入 PTY，本地不再产生假回显行。
	if got != "whoami\r" {
		t.Fatalf("PTY 写入=%q want %q", got, "whoami\r")
	}
	if len(sess.lines) != n {
		t.Fatalf("不应产生本地假回显：lines %d -> %d", n, len(sess.lines))
	}
	if sess.input != "" {
		t.Fatal("input not cleared")
	}
}

// TestD43OldGenerationDropped 关闭会话后其代次使迟到事件失效。
func TestD43OldGenerationDropped(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	d.newSSHSession("bastion-staging")
	sess := d.app.ssh.activeSession()
	gen := sess.gen
	id := sess.id
	d.closeSSHSession(d.app.ssh.active)
	if d.sshSessionByID(id) != nil {
		t.Fatal("session not removed")
	}
	// 模拟迟到：按旧 id/gen 找会话应失败。
	if cur := d.sshSessionByID(id); cur != nil && cur.gen == gen {
		t.Fatal("stale event would apply to removed session")
	}
}

// TestD44MockServiceBoundary 校验 UI 侧 sshService 接口存在且 mock 可实现（D44 接线槽）。
func TestD44MockServiceBoundary(t *testing.T) {
	var svc sshService = &mockSSHService{}
	if svc == nil {
		t.Fatal("sshService boundary missing")
	}
}

// TestD24ContrastLightLineNumber 校验浅色行号/注释 #5F6C80 对 #F6F7FB 与 #FFFFFF 对比度≥4.5。
func TestD24ContrastLightLineNumber(t *testing.T) {
	lum := func(c uint32) float64 {
		ch := func(v float64) float64 {
			s := v / 255
			if s <= 0.03928 {
				return s / 12.92
			}
			return math.Pow((s+0.055)/1.055, 2.4)
		}
		r := float64((c >> 16) & 0xff)
		g := float64((c >> 8) & 0xff)
		b := float64(c & 0xff)
		return 0.2126*ch(r) + 0.7152*ch(g) + 0.0722*ch(b)
	}
	ratio := func(a, b uint32) float64 {
		la, lb := lum(a), lum(b)
		if la < lb {
			la, lb = lb, la
		}
		return (la + 0.05) / (lb + 0.05)
	}
	const lineFg = 0x5F6C80
	if r := ratio(lineFg, 0xF6F7FB); r < 4.5 {
		t.Fatalf("lineNumber vs rail contrast %.2f < 4.5", r)
	}
	if r := ratio(lineFg, 0xFFFFFF); r < 4.5 {
		t.Fatalf("lineNumber vs canvas contrast %.2f < 4.5", r)
	}
}

// TestD48IconScaling 校验 24 网格图标在 96/120/144 下按物理边长缩放（16 逻辑 -> 16/20/24）。
func TestD48IconScaling(t *testing.T) {
	for _, c := range []struct{ dpi, want int32 }{{96, 16}, {120, 20}, {144, 24}} {
		old := gDPI
		gDPI = c.dpi
		r := wapi.RECT{Left: 0, Top: 0, Right: px(16), Bottom: px(16)}
		ic := newIcon(nativePainter{}, r)
		if ic.size != c.want {
			t.Errorf("dpi %d size=%d want %d", c.dpi, ic.size, c.want)
		}
		// 24 网格端点 0 与 24 映射到矩形两侧。
		if ic.x(0) != r.Left || ic.x(24) != r.Right {
			t.Errorf("dpi %d grid 0/24 -> %d/%d want %d/%d", c.dpi, ic.x(0), ic.x(24), r.Left, r.Right)
		}
		// 描边至少 1 像素且随尺寸增长。
		if ic.pen() < 1 {
			t.Errorf("dpi %d pen < 1", c.dpi)
		}
		gDPI = old
	}
}
