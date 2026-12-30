package main

// zz_ssh_p2_split_broadcast_test.go · P2-1 分屏与多会话广播回归。

import (
	"fmt"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func sshP2Hosts() []sshHost {
	return []sshHost{
		{id: "h1", name: "worker-a", host: "10.0.0.1", port: "22", user: "ops", env: envTest},
		{id: "h2", name: "worker-b", host: "10.0.0.2", port: "22", user: "ops", env: envTest},
		{id: "hprod", name: "prod-a", host: "10.0.0.9", port: "22", user: "root", env: envProd},
	}
}

func sshP2Window(t *testing.T, hosts []sshHost) *nativeWindow {
	t.Helper()
	d := nightPaintWindow()
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	t.Cleanup(d.stopSSHCursorBlink)
	t.Cleanup(d.releaseSSHPreferenceFont)
	d.app.module = moduleSSH
	nightResetSSH(d)
	d.app.ssh.hosts = hosts
	d.app.ssh.hostSel = 0
	return d
}

func sshP2Session(t *testing.T, d *nativeWindow, hostID string) *sshSession {
	t.Helper()
	d.newSSHSession(hostID)
	sess := d.app.ssh.activeSession()
	if sess == nil {
		t.Fatalf("newSSHSession(%q) did not activate a session", hostID)
	}
	sess.status = sshConnected
	return sess
}

func sshP2SetSplit(d *nativeWindow, mode string, panes ...*sshSession) {
	s := &d.app.ssh
	s.splitMode = mode
	s.splitPanes = s.splitPanes[:0]
	for _, p := range panes {
		s.splitPanes = append(s.splitPanes, p.id)
	}
	s.splitFocus = 0
	s.splitRatio, s.splitRatioY = 0, 0
	s.splitPaneRects = [4]wapi.RECT{}
	d.sshActivateFocusPane()
}

func sshP2FindItem(t *testing.T, items []toolPopupItem, value string) (int, toolPopupItem) {
	t.Helper()
	for i, it := range items {
		if it.value == value {
			return i, it
		}
	}
	t.Fatalf("menu item %q missing", value)
	return -1, toolPopupItem{}
}

func TestSSHP2SplitLayoutRects(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s := &d.app.ssh
	s.sessions = []*sshSession{{id: 1}, {id: 2}, {id: 3}, {id: 4}}
	area := wapi.RECT{Left: 10, Top: 20, Right: 1010, Bottom: 620}

	// 左右分屏：两块等高、中间 1px 分割线。
	s.splitMode, s.splitPanes, s.splitFocus = sshSplitRight, []int{1, 2}, 0
	s.splitRatio, s.splitRatioY = 0, 0
	rects := d.sshSplitRects(area)
	if len(rects) != 2 {
		t.Fatalf("right split rects=%d want 2", len(rects))
	}
	if rects[0].Left != area.Left || rects[0].Top != area.Top || rects[0].Bottom != area.Bottom ||
		rects[1].Right != area.Right || rects[1].Top != area.Top || rects[1].Bottom != area.Bottom {
		t.Fatalf("right split geometry=%+v / %+v", rects[0], rects[1])
	}
	if rects[0].Right+1 != rects[1].Left {
		t.Fatalf("right split divider gap: p0.Right=%d p1.Left=%d", rects[0].Right, rects[1].Left)
	}
	if rects[0].Right-rects[0].Left < 450 || rects[1].Right-rects[1].Left < 450 {
		t.Fatalf("right split panes too narrow: %+v / %+v", rects[0], rects[1])
	}
	divs := d.sshSplitDividers(area)
	if len(divs) != 1 || !divs[0].vertical || divs[0].action != sshSplitResizeX || divs[0].pos != rects[0].Right {
		t.Fatalf("right split dividers=%+v", divs)
	}

	// 上下分屏：两块等宽，上下排列。
	s.splitMode = sshSplitDown
	rects = d.sshSplitRects(area)
	if len(rects) != 2 {
		t.Fatalf("down split rects=%d want 2", len(rects))
	}
	if rects[0].Top != area.Top || rects[1].Bottom != area.Bottom || rects[0].Left != area.Left ||
		rects[1].Right != area.Right || rects[0].Bottom+1 != rects[1].Top {
		t.Fatalf("down split geometry=%+v / %+v", rects[0], rects[1])
	}
	divs = d.sshSplitDividers(area)
	if len(divs) != 1 || divs[0].vertical || divs[0].action != sshSplitResizeY || divs[0].pos != rects[0].Bottom {
		t.Fatalf("down split dividers=%+v", divs)
	}

	// 4 窗格 2×2 网格：互不重叠且覆盖整个区域。
	s.splitMode = sshSplitRight
	s.splitPanes = []int{1, 2, 3, 4}
	rects = d.sshSplitRects(area)
	if len(rects) != 4 {
		t.Fatalf("grid rects=%d want 4", len(rects))
	}
	for i := 0; i < len(rects); i++ {
		if blockedRect(rects[i]) {
			t.Fatalf("grid pane %d empty: %+v", i, rects[i])
		}
		for j := i + 1; j < len(rects); j++ {
			a, b := rects[i], rects[j]
			if a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom {
				t.Fatalf("grid panes %d/%d overlap: %+v / %+v", i, j, a, b)
			}
		}
	}
	if rects[0].Left != area.Left || rects[3].Right != area.Right ||
		rects[0].Top != area.Top || rects[3].Bottom != area.Bottom {
		t.Fatalf("grid does not cover the area: %+v", rects)
	}
	if len(d.sshSplitDividers(area)) != 2 {
		t.Fatalf("grid dividers=%d want 2", len(d.sshSplitDividers(area)))
	}

	// 比例拖动：上/左窗格宽度随 splitRatio 变化。
	s.splitPanes = []int{1, 2}
	s.splitMode = sshSplitRight
	s.splitRatio = 0.3
	rects = d.sshSplitRects(area)
	want := int32(float64(area.Right-area.Left) * 0.3)
	if got := rects[0].Right - rects[0].Left; got < want-1 || got > want+1 {
		t.Fatalf("ratio split width=%d want ~%d", got, want)
	}
}

func TestSSHP2SplitFocusAndKeyboardRouting(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s1 := sshP2Session(t, d, "h1")
	s2 := sshP2Session(t, d, "h2")
	s := &d.app.ssh
	sshP2SetSplit(d, sshSplitRight, s1, s2)
	d.layout.workArea = v5WorkArea(1200, 800)

	if !d.sshFocusPane(0) || s.active != 0 || s.termFocus != s1.id {
		t.Fatalf("focus pane 0 failed: active=%d termFocus=%d", s.active, s.termFocus)
	}
	var calls []string
	prevHook := sshTestWriteSessionHook
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		calls = append(calls, fmt.Sprintf("%d:%s", id, string(data)))
		return true
	}
	t.Cleanup(func() { sshTestWriteSessionHook = prevHook })

	if !d.sshWriteTermBytes([]byte("a")) {
		t.Fatal("write to pane 0 failed")
	}
	if !d.sshFocusPane(1) || s.active != 1 || s.termFocus != s2.id {
		t.Fatalf("focus pane 1 failed: active=%d termFocus=%d", s.active, s.termFocus)
	}
	if !d.sshWriteTermBytes([]byte("b")) {
		t.Fatal("write to pane 1 failed")
	}
	if len(calls) != 2 || calls[0] != fmt.Sprintf("%d:a", s1.id) || calls[1] != fmt.Sprintf("%d:b", s2.id) {
		t.Fatalf("keyboard routing calls=%v", calls)
	}
	// 方向键切换：从右窗格向左回到 pane 0，再向右回到 pane 1。
	if !d.sshMoveSplitFocus(vkLeft) || s.splitFocus != 0 || s.active != 0 {
		t.Fatalf("move focus left failed: focus=%d active=%d", s.splitFocus, s.active)
	}
	if !d.sshMoveSplitFocus(vkRight) || s.splitFocus != 1 || s.active != 1 {
		t.Fatalf("move focus right failed: focus=%d active=%d", s.splitFocus, s.active)
	}
	// 终端命中携带窗格下标：分发到 pane 0 即把 active/焦点切回 pane 0。
	d.dispatch(act("ssh-term-focus", "", 0))
	if s.splitFocus != 0 || s.active != 0 || s.termFocus != s1.id {
		t.Fatalf("ssh-term-focus pane 0 dispatch: focus=%d active=%d termFocus=%d", s.splitFocus, s.active, s.termFocus)
	}
	// 非焦点/未连接窗格被点击时仍切换 active，但终端不接收键盘。
	s1.status = sshDisconnected
	if !d.sshFocusPane(0) {
		t.Fatal("focus disconnected pane failed")
	}
	if s.termFocus != 0 || d.sshTermFocused() {
		t.Fatalf("disconnected pane must not hold keyboard focus: termFocus=%d", s.termFocus)
	}
	d.dispatch(act("ssh-pane-focus", "", 1))
	if s.splitFocus != 1 || s.active != 1 {
		t.Fatalf("ssh-pane-focus dispatch: focus=%d active=%d", s.splitFocus, s.active)
	}
}

func TestSSHP2SplitResizePerPaneAndUnsplit(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s1 := sshP2Session(t, d, "h1")
	s2 := sshP2Session(t, d, "h2")
	s := &d.app.ssh
	sshP2SetSplit(d, sshSplitRight, s1, s2)
	d.layout.workArea = v5WorkArea(1200, 800)

	type resizeCall struct{ id, cols, rows int }
	var calls []resizeCall
	prevResize := sshTestResizeHook
	sshTestResizeHook = func(id, cols, rows int) {
		calls = append(calls, resizeCall{id, cols, rows})
	}
	t.Cleanup(func() { sshTestResizeHook = prevResize })

	d.paintSSH(0, d.layout.workArea)
	if len(calls) != 2 {
		t.Fatalf("first split paint resize calls=%v want 2", calls)
	}
	seen := map[int]resizeCall{}
	for _, c := range calls {
		seen[c.id] = c
	}
	for _, sess := range []*sshSession{s1, s2} {
		c, ok := seen[sess.id]
		if !ok {
			t.Fatalf("pane session %d did not receive Resize", sess.id)
		}
		if c.cols != sess.cols || c.rows != sess.rows || c.cols <= 0 || c.rows <= 0 {
			t.Fatalf("pane session %d resize mismatch: call=%+v sess=%dx%d", sess.id, c, sess.cols, sess.rows)
		}
	}
	if s1.cols >= 80 || s2.cols >= 80 {
		t.Fatalf("panes should be narrower than initial 80 cols: %d / %d", s1.cols, s2.cols)
	}
	oldCols := s1.cols
	oldRows := s1.rows

	// 窗口变窄：两窗格都必须重算并再次 Resize。
	calls = nil
	d.layout.workArea = v5WorkArea(900, 800)
	d.hits.reset()
	d.paintSSH(0, d.layout.workArea)
	if len(calls) != 2 {
		t.Fatalf("narrow split paint resize calls=%v want 2", calls)
	}
	if s1.cols >= oldCols {
		t.Fatalf("narrow window did not shrink pane cols: %d -> %d", oldCols, s1.cols)
	}
	if s2.cols <= 0 || s2.rows <= 0 || s1.rows != oldRows {
		t.Fatalf("unexpected resized geometry s1=%dx%d s2=%dx%d", s1.cols, s1.rows, s2.cols, s2.rows)
	}
	paneCols := s1.cols

	// 取消分屏（不断开会话）：恢复单窗，焦点会话列数变大，会话数/连接态不变。
	calls = nil
	d.sshUnsplit()
	if s.splitMode != "" || len(s.splitPanes) != 0 {
		t.Fatalf("unsplit left split state: mode=%q panes=%v", s.splitMode, s.splitPanes)
	}
	if len(s.sessions) != 2 || s1.status != sshConnected || s2.status != sshConnected {
		t.Fatalf("unsplit must not close/disconnect sessions: n=%d statuses=%v/%v", len(s.sessions), s1.status, s2.status)
	}
	d.hits.reset()
	d.paintSSH(0, d.layout.workArea)
	if len(calls) != 1 || calls[0].id != s1.id {
		t.Fatalf("unsplit paint resize calls=%v want active only", calls)
	}
	if s1.cols <= paneCols || s1.cols <= 0 || s1.rows <= 0 {
		t.Fatalf("unsplit terminal did not expand: cols %d -> %d", paneCols, s1.cols)
	}
}

func TestSSHP2SplitContextMenuRenameAndActions(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s0 := sshP2Session(t, d, "h1")
	items := d.sshSessionTabItems()
	wantTitles := map[string]string{
		"duplicate":    "复制会话",
		"rename":       "重命名标签",
		"split-right":  "向右分屏",
		"split-down":   "向下分屏",
		"close":        "关闭当前标签",
		"close-others": "关闭其他标签",
		"close-right":  "关闭右侧标签",
		"close-all":    "关闭全部标签",
	}
	for value, title := range wantTitles {
		_, it := sshP2FindItem(t, items, value)
		if it.title != title {
			t.Fatalf("menu item %s title=%q want %q", value, it.title, title)
		}
	}
	idx, renameItem := sshP2FindItem(t, items, "rename")
	if renameItem.disabled {
		t.Fatal("rename item disabled")
	}
	if _, it := sshP2FindItem(t, items, "close-right"); !it.disabled {
		t.Fatal("close-right should be disabled on the last tab")
	}

	// 重命名：仅改标题，不改 hostID/主机配置；空名拒绝。
	oldHost := s0.hostID
	var prompted int
	prevPrompt := sshTabRenamePromptHook
	sshTabRenamePromptHook = func(dd *nativeWindow, index int) bool {
		prompted++
		return dd.sshRenameSession(dd.app.ssh.sessions[index].id, "生产网关-新")
	}
	t.Cleanup(func() { sshTabRenamePromptHook = prevPrompt })
	d.sshTabCtx = 0
	d.toolPopup = toolPopup{open: true, kind: "ssh-sess-ctx", items: d.sshSessionTabItems()}
	d.toolPopupChoose(idx)
	if prompted != 1 || s0.title != "生产网关-新" {
		t.Fatalf("rename via menu failed: prompted=%d title=%q", prompted, s0.title)
	}
	if s0.hostID != oldHost || d.sshHostByID(s0.hostID) == nil {
		t.Fatalf("rename changed host binding: %q -> %q", oldHost, s0.hostID)
	}
	if d.sshRenameSession(s0.id, "   ") {
		t.Fatal("blank rename must be rejected")
	}
	if s0.title != "生产网关-新" {
		t.Fatalf("blank rename changed title to %q", s0.title)
	}
	if d.sshRenameSession(9999, "x") {
		t.Fatal("rename of missing session must fail")
	}

	// 向右分屏：新建同主机独立会话并进入 2 窗格。
	sessionsBefore := len(d.app.ssh.sessions)
	d.toolPopup = toolPopup{open: true, kind: "ssh-sess-ctx", items: d.sshSessionTabItems()}
	splitIdx, _ := sshP2FindItem(t, d.toolPopup.items, "split-right")
	d.toolPopupChoose(splitIdx)
	s := &d.app.ssh
	if len(s.sessions) != sessionsBefore+1 {
		t.Fatalf("split-right sessions=%d want %d", len(s.sessions), sessionsBefore+1)
	}
	if s.splitMode != sshSplitRight || len(s.splitPanes) != 2 {
		t.Fatalf("split-right mode=%q panes=%v", s.splitMode, s.splitPanes)
	}
	if s.splitPanes[0] == s.splitPanes[1] || s.splitPanes[0] != s0.id {
		t.Fatalf("split panes duplicate or wrong: %v (s0=%d)", s.splitPanes, s0.id)
	}
	newSess := s.sessions[len(s.sessions)-1]
	if newSess.hostID != oldHost {
		t.Fatalf("sibling session host=%q want %q", newSess.hostID, oldHost)
	}
	if s.splitPanes[1] != newSess.id || s.splitFocus != 1 || s.active != len(s.sessions)-1 {
		t.Fatalf("split focus wrong: panes=%v focus=%d active=%d", s.splitPanes, s.splitFocus, s.active)
	}
	if d.app.ssh.prompt.open {
		d.rejectHostKey()
	}

	// 分屏后菜单出现「取消分屏」；执行只折叠布局，不关闭/断开任何会话。
	if _, it := sshP2FindItem(t, d.sshSessionTabItems(), "unsplit"); it.title != "取消分屏" {
		t.Fatalf("unsplit menu item title=%q", it.title)
	}
	nBefore := len(s.sessions)
	statusBefore := []sshSessionStatus{s0.status, newSess.status}
	d.toolPopup = toolPopup{open: true, kind: "ssh-sess-ctx", items: d.sshSessionTabItems()}
	unsplitIdx, _ := sshP2FindItem(t, d.toolPopup.items, "unsplit")
	d.toolPopupChoose(unsplitIdx)
	if s.splitMode != "" || len(s.sessions) != nBefore {
		t.Fatalf("unsplit action: mode=%q sessions=%d/%d", s.splitMode, len(s.sessions), nBefore)
	}
	if s0.status != statusBefore[0] || newSess.status != statusBefore[1] {
		t.Fatalf("unsplit action changed connection state: %v/%v", s0.status, newSess.status)
	}

	// 向下分屏（重新分屏，mode=down）。
	d.sshTabCtx = 0
	d.toolPopup = toolPopup{open: true, kind: "ssh-sess-ctx", items: d.sshSessionTabItems()}
	downIdx, _ := sshP2FindItem(t, d.toolPopup.items, "split-down")
	d.toolPopupChoose(downIdx)
	if s.splitMode != sshSplitDown || len(s.splitPanes) != 2 {
		t.Fatalf("split-down mode=%q panes=%v", s.splitMode, s.splitPanes)
	}
	if s.splitPanes[0] == s.splitPanes[1] {
		t.Fatalf("split-down duplicated session: %v", s.splitPanes)
	}
	// 分屏后 tab 菜单的「关闭右侧标签」在非末位标签可用。
	d.sshTabCtx = 0
	if _, it := sshP2FindItem(t, d.sshSessionTabItems(), "close-right"); it.disabled {
		t.Fatal("close-right should be enabled when tabs exist to the right")
	}
}

func TestSSHP2SplitClosePrunesPanesWithoutDisconnect(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s0 := sshP2Session(t, d, "h1")
	s1 := sshP2Session(t, d, "h2")
	s2 := sshP2Session(t, d, "h1")
	s := &d.app.ssh
	sshP2SetSplit(d, sshSplitRight, s0, s1, s2)
	if len(s.splitPanes) != 3 {
		t.Fatalf("setup panes=%v", s.splitPanes)
	}
	// 关闭一个非焦点窗格的会话：仍余 2 窗格，分屏保留、其他会话保持连接。
	d.closeSSHSession(1)
	if len(s.sessions) != 2 || s0.status != sshConnected || s2.status != sshConnected {
		t.Fatalf("closing one pane affected other sessions: n=%d statuses=%v/%v", len(s.sessions), s0.status, s2.status)
	}
	if !s.splitActive() || len(s.splitPanes) != 2 || s.splitPanes[0] != s0.id || s.splitPanes[1] != s2.id {
		t.Fatalf("3->2 pane prune wrong: mode=%q panes=%v", s.splitMode, s.splitPanes)
	}
	// 再关闭一个窗格会话：不足 2 窗格自动回到单窗，剩余会话不断开。
	d.closeSSHSession(1)
	if len(s.sessions) != 1 || s0.status != sshConnected {
		t.Fatalf("closing last non-focus pane disconnected survivor: n=%d status=%v", len(s.sessions), s0.status)
	}
	if s.splitMode != "" || len(s.splitPanes) != 0 || s.active != 0 {
		t.Fatalf("split not collapsed after closing down to 1 pane: mode=%q panes=%v active=%d", s.splitMode, s.splitPanes, s.active)
	}
}

func TestSSHP2SplitPaintHitsAndFocus(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s1 := sshP2Session(t, d, "h1")
	s2 := sshP2Session(t, d, "h2")
	s := &d.app.ssh
	sshP2SetSplit(d, sshSplitRight, s1, s2)
	d.layout.workArea = v5WorkArea(1280, 800)
	d.hits.reset()
	d.paintSSH(0, d.layout.workArea)
	hits := nightHits(d)
	if len(hits["ssh-pane-focus"]) != 2 || len(hits["ssh-term-focus"]) != 2 {
		t.Fatalf("split hits: pane-focus=%d term-focus=%d", len(hits["ssh-pane-focus"]), len(hits["ssh-term-focus"]))
	}
	if len(hits["ssh-split-x-resize"]) != 1 {
		t.Fatalf("split divider hit missing: %v", hits["ssh-split-x-resize"])
	}
	paneIdx := map[int]bool{}
	for _, h := range d.hits.regions {
		if h.action.kind == "ssh-term-focus" {
			paneIdx[h.action.n] = true
		}
	}
	if !paneIdx[0] || !paneIdx[1] {
		t.Fatalf("terminal hits missing pane index: %v", paneIdx)
	}
	if blockedRect(s.splitPaneRects[0]) || blockedRect(s.splitPaneRects[1]) ||
		s.splitPaneRects[0].Right >= s.splitPaneRects[1].Left {
		t.Fatalf("painted pane rects invalid: %+v / %+v", s.splitPaneRects[0], s.splitPaneRects[1])
	}
	if s.splitMetrics[0].cols <= 0 || s.splitMetrics[1].cols <= 0 {
		t.Fatalf("per-pane metrics missing: %+v / %+v", s.splitMetrics[0], s.splitMetrics[1])
	}
	// 点击窗格聚焦：焦点窗格的 accent 边框与 active/termFocus 同步。
	d.dispatch(act("ssh-pane-focus", "", 1))
	if s.splitFocus != 1 || s.active != 1 || s.termFocus != s2.id {
		t.Fatalf("pane click focus: focus=%d active=%d termFocus=%d", s.splitFocus, s.active, s.termFocus)
	}
	d.hits.reset()
	d.paintSSH(0, d.layout.workArea)
	if s.termCaret.Right <= s.termCaret.Left || s.termCaret.Top < s.splitPaneRects[1].Top ||
		s.termCaret.Bottom > s.splitPaneRects[1].Bottom {
		t.Fatalf("focused pane caret outside pane: caret=%+v pane=%+v", s.termCaret, s.splitPaneRects[1])
	}
	// 非焦点窗格的 SFTP 标记不得把终端视口缩成空白条：只有焦点窗格保留抽屉。
	s1.sftpOpen, s2.sftpOpen = true, true
	v0 := d.sshPaneViewport(s.splitPaneRects[0], s1, 0) // pane 0 非焦点
	v1 := d.sshPaneViewport(s.splitPaneRects[1], s2, 1) // pane 1 焦点
	if v0.Right != s.splitPaneRects[0].Right {
		t.Fatalf("non-focused pane reserved SFTP width: %+v vs %+v", v0, s.splitPaneRects[0])
	}
	if v1.Right >= s.splitPaneRects[1].Right {
		t.Fatalf("focused pane did not reserve SFTP drawer: %+v vs %+v", v1, s.splitPaneRects[1])
	}
}

func TestSSHP2BroadcastTargetsCountsAndToggle(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s0 := sshP2Session(t, d, "h1")
	s1 := sshP2Session(t, d, "h2")
	s2 := sshP2Session(t, d, "hprod")
	s := &d.app.ssh
	// 未分屏：默认目标为当前窗格（激活会话）的已连接会话。
	d.toggleSSHBroadcast()
	if !s.broadcastOn || s.broadcastLiveKeys {
		t.Fatalf("broadcast toggle on: on=%v liveKeys=%v", s.broadcastOn, s.broadcastLiveKeys)
	}
	if sel, avail, prod := d.sshBroadcastCounts(); sel != 1 || avail != 3 || prod != 1 {
		t.Fatalf("initial target counts=%d/%d prod=%d want 1/3 prod=1", sel, avail, prod)
	}
	if !s.broadcastTargets[s2.id] || s.broadcastTargets[s0.id] {
		t.Fatalf("default target should be active session %d: %v", s2.id, s.broadcastTargets)
	}
	// 快捷按钮：当前分屏 / 全部已连接 / 清空。
	sshP2SetSplit(d, sshSplitRight, s0, s1)
	d.sshBroadcastSelectPanes()
	if sel, _, _ := d.sshBroadcastCounts(); sel != 2 {
		t.Fatalf("select panes targets=%d want 2", sel)
	}
	d.sshBroadcastSelectAllConnected()
	if sel, _, prod := d.sshBroadcastCounts(); sel != 3 || prod != 1 {
		t.Fatalf("select all targets=%d prod=%d", sel, prod)
	}
	d.sshBroadcastClearTargets()
	if sel, _, _ := d.sshBroadcastCounts(); sel != 0 {
		t.Fatalf("clear targets=%d want 0", sel)
	}
	// 目标浮层：逐项切换且保持打开。
	d.app.ssh.broadcastTargetsAnchor = box(20, 20, 120, 30)
	d.dispatch(act("ssh-broadcast-targets", "", 0))
	if !d.toolPopup.open || d.toolPopup.kind != "ssh-broadcast-targets" {
		t.Fatalf("target popup not opened: open=%v kind=%q", d.toolPopup.open, d.toolPopup.kind)
	}
	if len(d.toolPopup.items) != 3 {
		t.Fatalf("target popup items=%d want 3", len(d.toolPopup.items))
	}
	pickIdx := -1
	for i, it := range d.toolPopup.items {
		if it.value == itoa(s0.id) {
			pickIdx = i
		}
	}
	if pickIdx < 0 {
		t.Fatal("session missing from target popup")
	}
	d.toolPopupChoose(pickIdx)
	if !d.toolPopup.open || !s.broadcastTargets[s0.id] {
		t.Fatalf("popup choose did not toggle/keep open: open=%v targets=%v", d.toolPopup.open, s.broadcastTargets)
	}
	if !d.toolPopup.items[pickIdx].checked {
		t.Fatal("popup checked state not refreshed")
	}
	// 关闭广播：重置实时按键并隐藏状态。
	d.toggleSSHBroadcastLiveKeys()
	if !s.broadcastLiveKeys {
		t.Fatal("live keys toggle on failed")
	}
	d.toggleSSHBroadcast()
	if s.broadcastOn || s.broadcastLiveKeys {
		t.Fatalf("broadcast toggle off: on=%v liveKeys=%v", s.broadcastOn, s.broadcastLiveKeys)
	}
}

func TestSSHP2BroadcastMultiSessionFailureIsolation(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s0 := sshP2Session(t, d, "h1")
	s1 := sshP2Session(t, d, "h2")
	s2 := sshP2Session(t, d, "h1") // 本用例只使用测试环境主机
	s := &d.app.ssh
	s.broadcastOn = true
	s.broadcastTargets = map[int]bool{s0.id: true, s1.id: true, s2.id: true}
	s.broadcastDraft = "echo hi"
	prevHook := sshTestWriteSessionHook
	var calls []string
	failID := s1.id
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		calls = append(calls, fmt.Sprintf("%d:%s", id, string(data)))
		return id != failID
	}
	t.Cleanup(func() { sshTestWriteSessionHook = prevHook })

	ok, fail := d.sshBroadcastSend(false)
	if ok != 2 || fail != 1 {
		t.Fatalf("partial broadcast result=%d/%d want 2/1", ok, fail)
	}
	if len(calls) != 3 {
		t.Fatalf("broadcast did not visit every target: %v", calls)
	}
	want := map[string]bool{
		fmt.Sprintf("%d:echo hi", s0.id): true,
		fmt.Sprintf("%d:echo hi", s1.id): true,
		fmt.Sprintf("%d:echo hi", s2.id): true,
	}
	for _, c := range calls {
		if !want[c] {
			t.Fatalf("unexpected write %q", c)
		}
	}
	if !strings.Contains(d.app.toast, "成功 2") || !strings.Contains(d.app.toast, "失败 1") {
		t.Fatalf("summary toast=%q", d.app.toast)
	}
	if s.broadcastDraft != "echo hi" {
		t.Fatalf("partial failure must keep draft, got %q", s.broadcastDraft)
	}
	// 单目标失败后其他会话状态保持。
	if s0.status != sshConnected || s1.status != sshConnected || s2.status != sshConnected {
		t.Fatal("broadcast failure changed session state")
	}

	// 全部成功：汇总成功 3/失败 0，并清空草稿。
	calls = nil
	failID = -1
	ok, fail = d.sshBroadcastSend(false)
	if ok != 3 || fail != 0 {
		t.Fatalf("full broadcast result=%d/%d want 3/0", ok, fail)
	}
	if !strings.Contains(d.app.toast, "成功 3") || !strings.Contains(d.app.toast, "失败 0") {
		t.Fatalf("full toast=%q", d.app.toast)
	}
	if s.broadcastDraft != "" {
		t.Fatalf("successful broadcast draft=%q want empty", s.broadcastDraft)
	}
	// 发送并执行追加回车。
	s.broadcastDraft = "pwd"
	calls = nil
	ok, fail = d.sshBroadcastSend(true)
	if ok != 3 || fail != 0 {
		t.Fatalf("execute broadcast result=%d/%d", ok, fail)
	}
	for _, c := range calls {
		if !strings.HasSuffix(c, ":pwd\r") {
			t.Fatalf("execute broadcast data=%q want pwd\\r", c)
		}
	}
	// 无目标时不写入任何会话。
	d.sshBroadcastClearTargets()
	calls = nil
	ok, fail = d.sshBroadcastSend(false)
	if ok != 0 || fail != 0 || len(calls) != 0 {
		t.Fatalf("broadcast without targets: %d/%d calls=%v", ok, fail, calls)
	}
}

func TestSSHP2BroadcastProdConfirmCancelAndAccept(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	sTest := sshP2Session(t, d, "h1")
	sProd := sshP2Session(t, d, "hprod")
	sTest.title, sProd.title = "测试机", "生产机"
	s := &d.app.ssh
	s.broadcastOn = true
	s.broadcastTargets = map[int]bool{sTest.id: true, sProd.id: true}
	prevWrite := sshTestWriteSessionHook
	var writes []string
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		writes = append(writes, fmt.Sprintf("%d:%s", id, string(data)))
		return true
	}
	t.Cleanup(func() { sshTestWriteSessionHook = prevWrite })
	prevConfirm := sshBroadcastConfirmHook
	t.Cleanup(func() { sshBroadcastConfirmHook = prevConfirm })

	// 普通命令（无回车、非多行）即使含生产目标也不弹确认。
	confirmCalls := 0
	sshBroadcastConfirmHook = func(dd *nativeWindow, title, message, okLabel string, onOK func()) bool {
		confirmCalls++
		return false
	}
	s.broadcastDraft = "uptime"
	ok, fail := d.sshBroadcastSend(false)
	if confirmCalls != 0 || ok != 2 || fail != 0 {
		t.Fatalf("plain broadcast should not confirm: confirm=%d ok=%d fail=%d", confirmCalls, ok, fail)
	}
	if len(writes) != 2 {
		t.Fatalf("plain broadcast writes=%v", writes)
	}

	// 发送并执行（追加 \r）到生产目标：弹确认；取消不写入任何会话。
	writes = nil
	s.broadcastDraft = "rm -rf /tmp/demo"
	var gotTitle, gotMessage string
	sshBroadcastConfirmHook = func(dd *nativeWindow, title, message, okLabel string, onOK func()) bool {
		confirmCalls++
		gotTitle, gotMessage = title, message
		return false
	}
	ok, fail = d.sshBroadcastSend(true)
	if confirmCalls != 1 || ok != 0 || fail != 0 {
		t.Fatalf("prod confirm cancel: confirm=%d ok=%d fail=%d", confirmCalls, ok, fail)
	}
	if len(writes) != 0 {
		t.Fatalf("cancel must send nothing, writes=%v", writes)
	}
	if s.broadcastDraft != "rm -rf /tmp/demo" {
		t.Fatalf("cancel changed draft: %q", s.broadcastDraft)
	}
	for _, want := range []string{"确认广播到生产环境", "测试机", "生产机", "prod-a", "10.0.0.9", "rm -rf /tmp/demo"} {
		if !strings.Contains(gotTitle+gotMessage, want) {
			t.Fatalf("confirm text missing %q: title=%q message=%q", want, gotTitle, gotMessage)
		}
	}
	// 确认后写入全部目标，并完成草稿清理。
	sshBroadcastConfirmHook = func(dd *nativeWindow, title, message, okLabel string, onOK func()) bool {
		confirmCalls++
		onOK()
		return true
	}
	ok, fail = d.sshBroadcastSend(true)
	if confirmCalls != 2 || ok != 2 || fail != 0 {
		t.Fatalf("prod confirm accept: confirm=%d ok=%d fail=%d", confirmCalls, ok, fail)
	}
	if len(writes) != 2 ||
		writes[0] != fmt.Sprintf("%d:rm -rf /tmp/demo\r", sTest.id) ||
		writes[1] != fmt.Sprintf("%d:rm -rf /tmp/demo\r", sProd.id) {
		t.Fatalf("accepted prod writes=%v", writes)
	}
	if s.broadcastDraft != "" {
		t.Fatalf("accepted prod broadcast draft=%q", s.broadcastDraft)
	}

	// 多行内容（即使不追加回车）也需要确认。
	writes = nil
	s.broadcastDraft = "echo one\necho two"
	sshBroadcastConfirmHook = func(dd *nativeWindow, title, message, okLabel string, onOK func()) bool {
		confirmCalls++
		return false
	}
	ok, fail = d.sshBroadcastSend(false)
	if confirmCalls != 3 || ok != 0 || fail != 0 || len(writes) != 0 {
		t.Fatalf("multiline prod confirm: confirm=%d ok=%d fail=%d writes=%v", confirmCalls, ok, fail, writes)
	}
}

func TestSSHP2BroadcastProdConfirmModalDefaultsCancel(t *testing.T) {
	d := nightPaintWindow()
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.theme = newTheme(false)
	d.painter.release()
	d.painter = newNativePainter(d.dpi, d.app.theme)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.hwnd = newFilterHostWindow(t)
	d.instance = wapi.GetModuleHandleW("")
	d.paintHover = &hoverState{}
	d.app.module = moduleSSH
	nightResetSSH(d)
	d.app.ssh.hosts = sshP2Hosts()
	t.Cleanup(func() {
		d.closeConfirm()
		d.closeModal()
		d.closeToolPopup()
	})
	sTest := sshP2Session(t, d, "h1")
	sProd := sshP2Session(t, d, "hprod")
	sTest.title, sProd.title = "测试机", "生产机"
	s := &d.app.ssh
	s.broadcastOn = true
	s.broadcastTargets = map[int]bool{sTest.id: true, sProd.id: true}
	s.broadcastDraft = "uptime"
	prevWrite := sshTestWriteSessionHook
	var writes []string
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		writes = append(writes, fmt.Sprintf("%d:%s", id, string(data)))
		return true
	}
	t.Cleanup(func() { sshTestWriteSessionHook = prevWrite })
	prevConfirm := sshBroadcastConfirmHook
	sshBroadcastConfirmHook = nil
	t.Cleanup(func() { sshBroadcastConfirmHook = prevConfirm })

	ok, fail := d.sshBroadcastSend(true)
	if ok != 0 || fail != 0 {
		t.Fatalf("caller must not write while confirmation is open: %d/%d", ok, fail)
	}
	if !d.confirm.open || d.confirm.kind != confirmDefaultCancel || d.confirm.keyboardOK {
		t.Fatalf("prod confirm modal not default-cancel: open=%v kind=%d keyboardOK=%v", d.confirm.open, d.confirm.kind, d.confirm.keyboardOK)
	}
	if len(writes) != 0 {
		t.Fatalf("sends happened before confirmation: %v", writes)
	}
	for _, want := range []string{"测试机", "生产机", "prod-a", "uptime", "\\r"} {
		if !strings.Contains(d.confirm.message, want) {
			t.Fatalf("confirm message missing %q: %q", want, d.confirm.message)
		}
	}
	if !strings.Contains(d.confirm.title, "生产") {
		t.Fatalf("confirm title=%q", d.confirm.title)
	}
	// 取消：不发送任何会话，草稿保留。
	d.closeConfirm()
	if d.confirm.open || len(writes) != 0 || s.broadcastDraft != "uptime" {
		t.Fatalf("cancel after modal: open=%v writes=%v draft=%q", d.confirm.open, writes, s.broadcastDraft)
	}
	// 再次发送并确认（走同一弹窗的确认回调）：两目标都写入并清空草稿。
	ok, fail = d.sshBroadcastSend(true)
	if ok != 0 || fail != 0 || !d.confirm.open {
		t.Fatalf("second prod confirm did not open: open=%v %d/%d", d.confirm.open, ok, fail)
	}
	d.confirmAccepted()
	if len(writes) != 2 || s.broadcastDraft != "" {
		t.Fatalf("confirmed modal writes=%v draft=%q", writes, s.broadcastDraft)
	}
	if !strings.HasSuffix(writes[0], "uptime\r") || !strings.HasSuffix(writes[1], "uptime\r") {
		t.Fatalf("confirmed modal data=%v", writes)
	}
}

func TestSSHP2BroadcastPaintBarHits(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s0 := sshP2Session(t, d, "h1")
	s1 := sshP2Session(t, d, "hprod")
	s := &d.app.ssh
	s.broadcastOn = true
	s.broadcastTargets = map[int]bool{s0.id: true, s1.id: true}
	d.layout.workArea = v5WorkArea(1280, 800)
	d.hits.reset()
	d.paintSSH(0, d.layout.workArea)
	hits := nightHits(d)
	for _, kind := range []string{
		"ssh-more", "ssh-broadcast-targets", "ssh-broadcast-targets-panes",
		"ssh-broadcast-targets-all", "ssh-broadcast-targets-clear", "ssh-broadcast-compose",
		"ssh-broadcast-send", "ssh-broadcast-send-enter", "ssh-broadcast-livekeys",
	} {
		if len(hits[kind]) != 1 {
			t.Fatalf("broadcast bar hit %s count=%d want 1 (hits=%v)", kind, len(hits[kind]), hits)
		}
	}
	if blockedRect(s.broadcastComposeRect) || blockedRect(s.broadcastTargetsAnchor) {
		t.Fatalf("broadcast bar geometry missing: compose=%+v target=%+v", s.broadcastComposeRect, s.broadcastTargetsAnchor)
	}
	// 命令栏把终端整体下移 sshBroadcastBarHeight 逻辑像素，且贴齐主区宽度。
	r := d.sshTerminalRectForPanel()
	mainTop := s.broadcastComposeRect.Top // 仅用于确保 bar 在主区内
	if mainTop <= 0 || r.Top <= mainTop || s.broadcastComposeRect.Right > r.Right {
		t.Fatalf("broadcast bar/terminal geometry: compose=%+v term=%+v", s.broadcastComposeRect, r)
	}
	if sel, avail, prod := d.sshBroadcastCounts(); sel != 2 || avail != 2 || prod != 1 {
		t.Fatalf("counts=%d/%d prod=%d want 2/2 prod=1", sel, avail, prod)
	}
	// 关闭广播后命令栏命中消失，但顶栏广播开关仍存在。
	s.broadcastOn = false
	d.hits.reset()
	d.paintSSH(0, d.layout.workArea)
	hits = nightHits(d)
	if len(hits["ssh-broadcast-send"]) != 0 || len(hits["ssh-broadcast-compose"]) != 0 {
		t.Fatalf("bar hits remain after disable: %v", hits)
	}
	if len(hits["ssh-more"]) != 1 {
		t.Fatal("missing SSH overflow")
	}
	_, toggle := sshP2FindItem(t, d.toolPopupItems("ssh-more"), "ssh-broadcast-toggle")
	if toggle.checked || toggle.disabled {
		t.Fatal("broadcast toggle state after disable")
	}
}

func TestSSHP2BroadcastLiveKeyMirror(t *testing.T) {
	d := sshP2Window(t, sshP2Hosts())
	s0 := sshP2Session(t, d, "h1")
	s1 := sshP2Session(t, d, "h2")
	s := &d.app.ssh
	sshP2SetSplit(d, sshSplitRight, s0, s1)
	if !d.sshFocusPane(0) {
		t.Fatal("focus pane 0 failed")
	}
	s.broadcastOn = true
	s.broadcastTargets = map[int]bool{s0.id: true, s1.id: true}
	s.broadcastLiveKeys = false
	prevHook := sshTestWriteSessionHook
	var calls []string
	sshTestWriteSessionHook = func(id int, data []byte) bool {
		calls = append(calls, fmt.Sprintf("%d:%s", id, string(data)))
		return true
	}
	t.Cleanup(func() { sshTestWriteSessionHook = prevHook })
	if !d.sshWriteTermBytes([]byte("x")) {
		t.Fatal("write failed")
	}
	if len(calls) != 1 || calls[0] != fmt.Sprintf("%d:x", s0.id) {
		t.Fatalf("live keys off must not mirror: %v", calls)
	}
	calls = nil
	d.toggleSSHBroadcastLiveKeys()
	if !s.broadcastLiveKeys {
		t.Fatal("live keys did not turn on")
	}
	if !d.sshWriteTermBytes([]byte("y")) {
		t.Fatal("write failed")
	}
	if len(calls) != 2 || calls[0] != fmt.Sprintf("%d:y", s0.id) || calls[1] != fmt.Sprintf("%d:y", s1.id) {
		t.Fatalf("live keys mirror calls=%v", calls)
	}
}
