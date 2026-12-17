package main

// ssh_split_windows.go · P2-1 SSH 终端分屏（2–4 窗格）。
//
// 轻量布局：sshState.splitMode + splitPanes/splitFocus + 两个比例。
// 2 窗格支持左右（right）与上下（down）；3 窗格为「主窗格 + 另一列/行再分」；
// 4 窗格为 2×2 网格。每个窗格独立持有会话、网格、PTY 行列与矩形；键盘/IME
// 始终路由到焦点窗格，点击窗格或 Ctrl+Alt+方向键切换焦点。

import (
	"github.com/twgh/xcgui/wapi"
)

const (
	sshSplitRight    = "right"
	sshSplitDown     = "down"
	sshSplitMaxPanes = 4
	sshSplitMinRatio = 0.15
	sshSplitMaxRatio = 0.85
	sshSplitResizeX  = "ssh-split-x-resize"
	sshSplitResizeY  = "ssh-split-y-resize"
	sshSplitDragX    = "ssh-split-x"
	sshSplitDragY    = "ssh-split-y"
)

// sshSplitDivider 描述一条可拖动分割线（命中区 + 绘制位置）。
type sshSplitDivider struct {
	action   string // hit action
	dragKind string // explorerResizeKind
	hit      wapi.RECT
	pos      int32
	from, to int32
	vertical bool
	axis     int // 0=x 比例，1=y 比例
	label    string
}

func (s *sshState) splitActive() bool {
	return s.splitMode != "" && len(s.splitPanes) >= 2
}

func (s *sshState) splitFocusSafe() int {
	if len(s.splitPanes) == 0 {
		return -1
	}
	if s.splitFocus < 0 || s.splitFocus >= len(s.splitPanes) {
		return 0
	}
	return s.splitFocus
}

func (s *sshState) splitPaneIndexOfSession(id int) int {
	for i, pid := range s.splitPanes {
		if pid == id {
			return i
		}
	}
	return -1
}

// clearSplit 仅折叠分屏布局，不关闭、不断开任何会话。
func (s *sshState) clearSplit() {
	s.splitMode = ""
	s.splitPanes = nil
	s.splitFocus = -1
	s.splitRatio, s.splitRatioY = 0, 0
	s.splitPaneRects = [4]wapi.RECT{}
	s.splitMetrics = [4]sshTermMetrics{}
	s.splitViews = [4]wapi.RECT{}
	s.paintPaneTag = 0
}

// sshSessionIndexByID 返回会话在 sessions 切片中的下标（-1 不存在）。
func (d *nativeWindow) sshSessionIndexByID(id int) int {
	for i, sess := range d.app.ssh.sessions {
		if sess.id == id {
			return i
		}
	}
	return -1
}

// sshFocusedPaneSession 返回焦点窗格的会话；单窗时退化为当前激活会话。
func (d *nativeWindow) sshFocusedPaneSession() *sshSession {
	s := &d.app.ssh
	if s.splitActive() {
		idx := s.splitFocusSafe()
		if idx >= 0 && idx < len(s.splitPanes) {
			if sess := d.sshSessionByID(s.splitPanes[idx]); sess != nil {
				return sess
			}
		}
	}
	return s.activeSession()
}

// sshSplitCurrentPaneSessions 返回当前可见窗格的会话（单窗为激活会话）。
func (d *nativeWindow) sshSplitCurrentPaneSessions() []*sshSession {
	s := &d.app.ssh
	if s.splitActive() {
		out := make([]*sshSession, 0, len(s.splitPanes))
		seen := map[int]bool{}
		for _, id := range s.splitPanes {
			if seen[id] {
				continue
			}
			if sess := d.sshSessionByID(id); sess != nil {
				out = append(out, sess)
				seen[id] = true
			}
		}
		if len(out) > 0 {
			return out
		}
	}
	if sess := s.activeSession(); sess != nil {
		return []*sshSession{sess}
	}
	return nil
}

// sshSessionVisibleInPanes 报告会话是否位于可见窗格（单窗为激活会话）。
func (d *nativeWindow) sshSessionVisibleInPanes(sess *sshSession) bool {
	s := &d.app.ssh
	if sess == nil {
		return false
	}
	if s.splitActive() {
		return s.splitPaneIndexOfSession(sess.id) >= 0
	}
	return s.activeSession() == sess
}

// sshShouldAutoFocusOnConnect 报告连接完成时是否应自动聚焦该会话的终端：
// 单窗沿用原语义（激活会话）；分屏只允许焦点窗格，后台窗格连上不得抢键盘。
func (d *nativeWindow) sshShouldAutoFocusOnConnect(sess *sshSession) bool {
	if sess == nil {
		return false
	}
	if d.app.ssh.splitActive() {
		return d.sshFocusedPaneSession() == sess
	}
	return d.app.ssh.activeSession() == sess
}

func sshSplitRatios(s *sshState) (rx, ry float64) {
	rx, ry = s.splitRatio, s.splitRatioY
	if rx <= 0 {
		rx = 0.5
	}
	if ry <= 0 {
		ry = 0.5
	}
	return clampF(rx, sshSplitMinRatio, sshSplitMaxRatio), clampF(ry, sshSplitMinRatio, sshSplitMaxRatio)
}

func sshSplitAxis(area wapi.RECT, rx, ry float64) (x, y int32) {
	w, h := area.Right-area.Left, area.Bottom-area.Top
	x = area.Left + int32(float64(w)*rx+0.5)
	y = area.Top + int32(float64(h)*ry+0.5)
	if x <= area.Left {
		x = area.Left + 1
	}
	if x >= area.Right {
		x = area.Right - 1
	}
	if y <= area.Top {
		y = area.Top + 1
	}
	if y >= area.Bottom {
		y = area.Bottom - 1
	}
	return x, y
}

func sshSplitPaneBox(l, t, r, b int32) wapi.RECT {
	if r < l {
		r = l
	}
	if b < t {
		b = t
	}
	return wapi.RECT{Left: l, Top: t, Right: r, Bottom: b}
}

// sshSplitRectsFor 计算 n 个窗格的物理矩形；中间留 1 物理像素分割线。
func sshSplitRectsFor(area wapi.RECT, mode string, n int, rx, ry float64) []wapi.RECT {
	if n <= 1 || area.Right <= area.Left || area.Bottom <= area.Top {
		return []wapi.RECT{area}
	}
	if n > sshSplitMaxPanes {
		n = sshSplitMaxPanes
	}
	x, y := sshSplitAxis(area, rx, ry)
	L, T, R, B := area.Left, area.Top, area.Right, area.Bottom
	switch {
	case n == 2 && mode == sshSplitDown:
		return []wapi.RECT{
			sshSplitPaneBox(L, T, R, y),
			sshSplitPaneBox(L, y+1, R, B),
		}
	case n == 2:
		return []wapi.RECT{
			sshSplitPaneBox(L, T, x, B),
			sshSplitPaneBox(x+1, T, R, B),
		}
	case n == 3 && mode == sshSplitDown:
		return []wapi.RECT{
			sshSplitPaneBox(L, T, R, y),
			sshSplitPaneBox(L, y+1, x, B),
			sshSplitPaneBox(x+1, y+1, R, B),
		}
	case n == 3:
		return []wapi.RECT{
			sshSplitPaneBox(L, T, x, B),
			sshSplitPaneBox(x+1, T, R, y),
			sshSplitPaneBox(x+1, y+1, R, B),
		}
	default: // 4 窗格：2×2 网格
		return []wapi.RECT{
			sshSplitPaneBox(L, T, x, y),
			sshSplitPaneBox(x+1, T, R, y),
			sshSplitPaneBox(L, y+1, x, B),
			sshSplitPaneBox(x+1, y+1, R, B),
		}
	}
}

// sshSplitRects 按当前分屏状态返回窗格矩形；单窗返回整个区域。
func (d *nativeWindow) sshSplitRects(area wapi.RECT) []wapi.RECT {
	s := &d.app.ssh
	if !s.splitActive() {
		return []wapi.RECT{area}
	}
	rx, ry := sshSplitRatios(s)
	return sshSplitRectsFor(area, s.splitMode, min(len(s.splitPanes), sshSplitMaxPanes), rx, ry)
}

func sshDividerHit(d *nativeWindow, pos, from, to int32, vertical bool) wapi.RECT {
	return d.ideDividerHitRect(pos, from, to, vertical)
}

// sshSplitDividersFor 返回 n 窗格布局的分割线描述。
func sshSplitDividersFor(area wapi.RECT, mode string, n int, rx, ry float64, hit func(pos, from, to int32, vertical bool) wapi.RECT) []sshSplitDivider {
	if n <= 1 || area.Right <= area.Left || area.Bottom <= area.Top {
		return nil
	}
	if n > sshSplitMaxPanes {
		n = sshSplitMaxPanes
	}
	x, y := sshSplitAxis(area, rx, ry)
	L, T, R, B := area.Left, area.Top, area.Right, area.Bottom
	divX := func(from, to int32) sshSplitDivider {
		return sshSplitDivider{action: sshSplitResizeX, dragKind: sshSplitDragX, hit: hit(x, from, to, true),
			pos: x, from: from, to: to, vertical: true, axis: 0, label: "拖动调整左右分屏比例"}
	}
	divY := func(from, to int32) sshSplitDivider {
		return sshSplitDivider{action: sshSplitResizeY, dragKind: sshSplitDragY, hit: hit(y, from, to, false),
			pos: y, from: from, to: to, vertical: false, axis: 1, label: "拖动调整上下分屏比例"}
	}
	switch {
	case n == 2 && mode == sshSplitDown:
		return []sshSplitDivider{divY(L, R)}
	case n == 2:
		return []sshSplitDivider{divX(T, B)}
	case n == 3 && mode == sshSplitDown:
		return []sshSplitDivider{divY(L, R), divX(y+1, B)}
	case n == 3:
		return []sshSplitDivider{divX(T, B), divY(x+1, R)}
	default:
		return []sshSplitDivider{divX(T, B), divY(L, R)}
	}
}

func (d *nativeWindow) sshSplitDividers(area wapi.RECT) []sshSplitDivider {
	s := &d.app.ssh
	if !s.splitActive() {
		return nil
	}
	rx, ry := sshSplitRatios(s)
	return sshSplitDividersFor(area, s.splitMode, min(len(s.splitPanes), sshSplitMaxPanes), rx, ry,
		func(pos, from, to int32, vertical bool) wapi.RECT {
			return sshDividerHit(d, pos, from, to, vertical)
		})
}

// sshPaneViewport 返回窗格内终端正文视口；分屏时仅焦点窗格保留 SFTP 抽屉。
func (d *nativeWindow) sshPaneViewport(paneRect wapi.RECT, sess *sshSession, pane int) wapi.RECT {
	s := &d.app.ssh
	if s.splitActive() && pane >= 0 && pane != s.splitFocusSafe() {
		return paneRect
	}
	return d.sshTerminalViewport(paneRect, sess)
}

// sshSplitPaneAt 返回坐标所在窗格下标（无命中为 -1）。
func (d *nativeWindow) sshSplitPaneAt(x, y int32) int {
	s := &d.app.ssh
	if !s.splitActive() {
		return -1
	}
	n := min(len(s.splitPanes), sshSplitMaxPanes)
	for i := 0; i < n; i++ {
		r := s.splitPaneRects[i]
		if blockedRect(r) {
			continue
		}
		if inside(r, x, y) {
			return i
		}
	}
	// 尚未绘制（无缓存矩形）时按当前布局即时计算。
	rects := d.sshSplitRects(d.sshTerminalRectForPanel())
	for i := 0; i < n && i < len(rects); i++ {
		if inside(rects[i], x, y) {
			return i
		}
	}
	return -1
}

// sshActivateFocusPane 把 active 指针同步到焦点窗格会话。
func (d *nativeWindow) sshActivateFocusPane() bool {
	s := &d.app.ssh
	if !s.splitActive() {
		return false
	}
	idx := s.splitFocusSafe()
	if idx < 0 || idx >= len(s.splitPanes) {
		return false
	}
	si := d.sshSessionIndexByID(s.splitPanes[idx])
	if si < 0 {
		return false
	}
	s.active = si
	return true
}

// sshFocusPane 切换焦点窗格（同时同步 active 与键盘/IME 焦点）。
func (d *nativeWindow) sshFocusPane(idx int) bool {
	s := &d.app.ssh
	if !s.splitActive() || idx < 0 || idx >= len(s.splitPanes) {
		return false
	}
	sess := d.sshSessionByID(s.splitPanes[idx])
	if sess == nil {
		return false
	}
	s.splitFocus = idx
	if si := d.sshSessionIndexByID(sess.id); si >= 0 {
		s.active = si
	}
	if sess.status == sshConnected {
		d.sshTermFocusViewport(sess)
	} else {
		d.cancelInputComposition()
		d.stopSSHCursorBlink()
		if s.termFocus != 0 {
			s.termFocus = 0
		}
		d.textTargetKind = ""
		d.invalidate()
	}
	return true
}

// sshFocusTerminalPaneByHit 处理终端命中：分屏时聚焦对应窗格，单窗沿用 active。
func (d *nativeWindow) sshFocusTerminalPaneByHit(pane int) {
	s := &d.app.ssh
	if s.splitActive() && pane >= 0 && pane < len(s.splitPanes) {
		d.sshFocusPane(pane)
		return
	}
	d.sshTermFocusViewport(s.activeSession())
}

func sshSplitOverlapY(a, b wapi.RECT) bool { return a.Top < b.Bottom && b.Top < a.Bottom }
func sshSplitOverlapX(a, b wapi.RECT) bool { return a.Left < b.Right && b.Left < a.Right }

// sshMoveSplitFocus 按方向在窗格间移动焦点（Ctrl+Alt+方向键）。
func (d *nativeWindow) sshMoveSplitFocus(vk uintptr) bool {
	s := &d.app.ssh
	if !s.splitActive() {
		return false
	}
	n := min(len(s.splitPanes), sshSplitMaxPanes)
	cur := s.splitFocusSafe()
	if cur < 0 || cur >= n {
		return false
	}
	rects := make([]wapi.RECT, n)
	ready := true
	for i := 0; i < n; i++ {
		rects[i] = s.splitPaneRects[i]
		if blockedRect(rects[i]) {
			ready = false
		}
	}
	if !ready {
		computed := d.sshSplitRects(d.sshTerminalRectForPanel())
		if len(computed) < n {
			return false
		}
		rects = computed[:n]
	}
	cr := rects[cur]
	ccx, ccy := (cr.Left+cr.Right)/2, (cr.Top+cr.Bottom)/2
	best, bestD := -1, int32(0)
	for i, r := range rects {
		if i == cur || blockedRect(r) {
			continue
		}
		cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
		ok, dist := false, int32(0)
		switch vk {
		case vkLeft:
			if cx < ccx && sshSplitOverlapY(cr, r) {
				ok, dist = true, ccx-cx
			}
		case vkRight:
			if cx > ccx && sshSplitOverlapY(cr, r) {
				ok, dist = true, cx-ccx
			}
		case vkUp:
			if cy < ccy && sshSplitOverlapX(cr, r) {
				ok, dist = true, ccy-cy
			}
		case vkDown:
			if cy > ccy && sshSplitOverlapX(cr, r) {
				ok, dist = true, cy-ccy
			}
		default:
			return false
		}
		if ok && (best < 0 || dist < bestD) {
			best, bestD = i, dist
		}
	}
	if best < 0 {
		// 该方向无相邻窗格：按顺序循环（保证任何布局下快捷键都有效）。
		switch vk {
		case vkLeft, vkUp:
			best = (cur - 1 + n) % n
		case vkRight, vkDown:
			best = (cur + 1) % n
		default:
			return false
		}
		if best == cur {
			return false
		}
	}
	return d.sshFocusPane(best)
}

// sshSplitFromSession 以某会话所属主机新建独立会话，并与当前窗格组成/扩展分屏。
func (d *nativeWindow) sshSplitFromSession(index int, mode string) bool {
	s := &d.app.ssh
	if mode != sshSplitRight && mode != sshSplitDown {
		return false
	}
	if index < 0 || index >= len(s.sessions) {
		return false
	}
	target := s.sessions[index]
	if target == nil || d.sshHostByID(target.hostID) == nil {
		return false
	}
	panes := make([]int, 0, sshSplitMaxPanes)
	seen := map[int]bool{}
	add := func(id int) {
		if id == 0 || seen[id] || d.sshSessionByID(id) == nil {
			return
		}
		seen[id] = true
		panes = append(panes, id)
	}
	wasSplit := s.splitActive()
	if wasSplit {
		for _, id := range s.splitPanes {
			add(id)
		}
	}
	fresh := true
	if wasSplit && seen[target.id] {
		fresh = false
	} else {
		panes = panes[:0]
		seen = map[int]bool{}
		panes = append(panes, target.id)
		seen[target.id] = true
	}
	if len(panes) >= sshSplitMaxPanes {
		d.setToast("最多支持 4 个分屏窗格")
		return false
	}
	oldMode, oldRx, oldRy := s.splitMode, s.splitRatio, s.splitRatioY
	d.sshOpenHostSession(target.hostID)
	newSess := s.activeSession()
	if newSess == nil || newSess.id == target.id {
		return false
	}
	add(newSess.id)
	if len(panes) < 2 {
		return false
	}
	if fresh {
		s.splitMode = mode
		s.splitRatio, s.splitRatioY = 0, 0
	} else if oldMode != "" {
		s.splitMode = oldMode
		s.splitRatio, s.splitRatioY = oldRx, oldRy
	} else {
		s.splitMode = mode
	}
	s.splitPanes = panes
	focus := len(panes) - 1
	for i, id := range panes {
		if id == newSess.id {
			focus = i
			break
		}
	}
	s.splitFocus = focus
	s.splitPaneRects = [4]wapi.RECT{}
	d.sshActivateFocusPane()
	d.sshFocusPane(focus)
	d.invalidate()
	return true
}

// sshPruneSplit 在会话增删后收紧窗格列表：去掉已关闭会话，<2 窗格则折叠分屏；
// 折叠只改变布局，不关闭、不断开会话。
func (d *nativeWindow) sshPruneSplit() {
	s := &d.app.ssh
	if s.splitMode == "" && len(s.splitPanes) == 0 {
		return
	}
	focusedID := 0
	if fi := s.splitFocusSafe(); fi >= 0 && fi < len(s.splitPanes) {
		focusedID = s.splitPanes[fi]
	}
	kept := make([]int, 0, sshSplitMaxPanes)
	seen := map[int]bool{}
	for _, id := range s.splitPanes {
		if seen[id] || d.sshSessionByID(id) == nil {
			continue
		}
		seen[id] = true
		kept = append(kept, id)
	}
	if len(kept) < 2 {
		s.clearSplit()
		return
	}
	s.splitPanes = kept
	focus := -1
	for i, id := range kept {
		if id == focusedID {
			focus = i
			break
		}
	}
	if focus < 0 {
		focus = min(max(0, s.splitFocus), len(kept)-1)
	}
	s.splitFocus = focus
	d.sshActivateFocusPane()
}

// sshUnsplit 返回单窗显示：只收起分屏布局，不断开任何会话。
func (d *nativeWindow) sshUnsplit() {
	s := &d.app.ssh
	if s.splitMode == "" && len(s.splitPanes) == 0 {
		return
	}
	s.clearSplit()
	d.invalidate()
}

// sshSyncSplitWithActive 在外部直接切换 active 后保持分屏焦点/单窗一致。
func (d *nativeWindow) sshSyncSplitWithActive() {
	s := &d.app.ssh
	if !s.splitActive() {
		return
	}
	if sess := s.activeSession(); sess != nil {
		if idx := s.splitPaneIndexOfSession(sess.id); idx >= 0 {
			s.splitFocus = idx
			return
		}
	}
	d.sshUnsplit()
}

// sshSplitDrag 处理分割线拖动：更新比例，下一帧重算各窗格矩形的行列数。
func (d *nativeWindow) sshSplitDrag(x, y int32) {
	s := &d.app.ssh
	if !s.splitActive() {
		return
	}
	term := d.sshTerminalRectForPanel()
	if blockedRect(term) {
		return
	}
	switch d.explorerResizeKind {
	case sshSplitDragX:
		if w := float64(term.Right - term.Left); w > 0 {
			s.splitRatio = clampF(float64(x-term.Left)/w, sshSplitMinRatio, sshSplitMaxRatio)
		}
	case sshSplitDragY:
		if h := float64(term.Bottom - term.Top); h > 0 {
			s.splitRatioY = clampF(float64(y-term.Top)/h, sshSplitMinRatio, sshSplitMaxRatio)
		}
	}
	d.invalidate()
}
