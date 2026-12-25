package main

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/homemon"
	"sort"
	"strconv"
	"strings"
)

type homePage struct {
	showLocal                            bool
	mon                                  homemon.Manager
	ready, minimized, hidden             bool
	target                               string
	items                                []homeItem
	recent                               [5][]homeItem
	filter, pinOffset, pinLimit          int
	pinList, overview                    wapi.RECT
	anchors                              map[string]wapi.RECT
	list, side                           wapi.RECT
	offset, sideOffset, limit, sideLimit int
	progBar, sideBar, pinBar             SlimScrollBarCore
	plotHoverActive                      bool
	clickX                               int32
	hasClickX                            bool
	scrollDrag                           int // 0 none, 1 progBar, 2 sideBar, 3 pinBar
	scrollDragY                          int32
	scrollDragStart                      int
	plotRects                            [4]wapi.RECT
	host                                 string
}
type homeItem struct {
	name, id string
	detail   string
	kind     module
	at       time.Time
	apiID    uint64
	traceID  int
	history  bool
}

// homeAPIRecentTitle picks a recognizable title for unnamed API history rows:
// request name first, then "METHOD /path · host", and only last "METHOD 请求".
func homeAPIRecentTitle(method, rawURL, requestName string) string {
	if name := strings.TrimSpace(requestName); name != "" {
		return name
	}
	m := strings.ToUpper(strings.TrimSpace(method))
	if m == "" {
		m = "GET"
	}
	u := strings.TrimSpace(rawURL)
	if u == "" {
		return m + " 请求"
	}
	host, path := "", u
	if i := strings.Index(u, "://"); i >= 0 {
		rest := u[i+3:]
		if j := strings.IndexAny(rest, "/?#"); j >= 0 {
			host, path = rest[:j], rest[j:]
		} else {
			host, path = rest, ""
		}
	} else if j := strings.IndexByte(u, '/'); j > 0 && strings.Contains(u[:j], ".") {
		host, path = u[:j], u[j:]
	}
	if k := strings.IndexAny(path, "?#"); k >= 0 {
		path = path[:k]
	}
	if path == "/" {
		path = ""
	}
	title := m
	if path != "" {
		title += " " + path
	}
	if host != "" {
		if path != "" {
			title += " · " + host
		} else {
			title += " " + host
		}
	}
	if strings.TrimSpace(title) == m {
		title += " " + u
	}
	return truncateRunes(title, 46)
}

func (d *nativeWindow) enterHome() {
	h := &d.home
	d.refreshAssetsFromModules()
	if h.target != "" && d.app.assetFor(h.target) == nil {
		h.target = ""
		h.showLocal = false
		h.mon.Reset()
		h.host = ""
	}
	h.items = nil
	if d.emptyExplorer != nil {
		hist := d.emptyExplorer.explorer.hist
		for i := len(hist) - 1; i >= max(0, len(hist)-30); i-- {
			e := hist[i]
			if e.id != "" {
				name := firstNonEmpty(e.database, e.connName, "历史查询")
				summary := summarizeSQL(e.sql)
				detail := firstNonEmpty(strings.TrimSpace(e.label), summary)
				if detail == name && summary != "" {
					detail = summary
				}
				h.items = append(h.items, homeItem{name: name, detail: detail, id: e.id, kind: moduleSQL, at: e.at, history: true})
			}
		}
	}
	for _, s := range d.sqlSnippets(12) {
		h.items = append(h.items, homeItem{name: s.name + ".sql", id: s.path, kind: moduleSQL, at: s.modified})
	}
	for _, s := range d.app.ssh.sidebar.History {
		item := homeItem{name: s.Name, id: s.HostID, kind: moduleSSH, at: s.ConnectedAt}
		var addr string
		if host := d.sshHostByID(s.HostID); host != nil {
			addr = sshDisplayAddress(*host)
		}
		addr = firstNonEmpty(strings.TrimSpace(addr), strings.TrimSpace(s.Address))
		if addr != "" && addr != item.name {
			item.detail = addr
		}
		h.items = append(h.items, item)
	}
	requests := map[string]string{}
	for _, coll := range d.app.api.collections {
		for _, req := range coll.reqs {
			requests[req.id] = req.name
		}
	}
	for _, e := range d.app.api.history {
		h.items = append(h.items, homeItem{name: homeAPIRecentTitle(e.method, e.url, requests[e.reqID]), kind: moduleAPI, at: e.at, apiID: e.id})
	}
	h.items = append(h.items, d.homeTraces()...)
	sort.SliceStable(h.items, func(i, j int) bool { return h.items[i].at.After(h.items[j].at) })
	for i := range h.recent {
		h.recent[i] = homeRecentRows(h.items, i)
	}
	h.items = h.recent[h.filter]
	h.pinOffset = 0
	h.sideOffset = 0
	d.syncHome()
}

// Use the workbench's managed adapters. A new adapter per tick would leak
// idle Oracle/MySQL pools, and closing a shared pool would interrupt queries.
func (b *liveWorkbench) streamMonitorRows(ctx context.Context, t core.Target, q string, fn func([]string, []string) error) error {
	secrets, err := b.creds.Resolve(ctx, t.CredentialRef)
	if err != nil {
		return err
	}
	_, err = b.streamQueryDriver(ctx, t, secrets, q, fn)
	return err
}
func (d *nativeWindow) syncHome() {
	h := &d.home
	if !h.ready || h.hidden || h.minimized || h.mon.Paused || d.app.module != moduleHome {
		if h.mon.Running() {
			h.mon.Stop()
		}
		return
	}
	if h.mon.Running() {
		return
	}
	src := homemon.Local()
	if h.target != "" {
		if d.live == nil {
			return
		}
		rec, ok := d.live.assets.Get(core.AssetID(h.target))
		if !ok {
			return
		}
		src = homemon.Database(rec.Target(), d.live.streamMonitorRows)
		if h.showLocal {
			src = homemon.WithLocalCharts(src)
		}
	}
	h.mon.Start(src, d.postToUI, d.invalidate)
}
func (d *nativeWindow) homeMenu(key, title string, items []explorerMenuEntry, choose func(string)) {
	h := &d.home
	r := h.anchors[key]
	pt := wapi.POINT{X: r.Left, Y: r.Top}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	anchor := box(pt.X, pt.Y, r.Right-r.Left, r.Bottom-r.Top)
	menuAnchor := anchor
	menuX, menuY := anchor.Right-1, anchor.Bottom-1
	// 宽快捷卡下拉：菜单水平位置贴近用户实际点击的 X 坐标（钳制在卡片与可视工作区内），
	// 而不是固定贴死在卡片左边缘。
	if key == "ssh" || key == "trace" {
		clickClientX := d.windowHover.x
		if h.hasClickX {
			clickClientX = h.clickX
		}
		h.hasClickX = false
		if clickClientX <= r.Left || clickClientX >= r.Right {
			clickClientX = (r.Left + r.Right) / 2
		}
		cpt := wapi.POINT{X: clickClientX, Y: r.Bottom}
		if d.hwnd != 0 {
			wapi.ClientToScreen(d.hwnd, &cpt)
		}
		clickScreenX := cpt.X
		if d.hwnd == 0 {
			clickScreenX = anchor.Left + (clickClientX - r.Left)
		}
		cardW := anchor.Right - anchor.Left
		// 菜单弹出位置仍钳制在卡片左右边界内；宽度仍不小于卡片宽（alignLeft 按 anchor.Left 对齐）。
		maxLeft := max(anchor.Left, anchor.Right-d.px(40))
		leftTarget := max(anchor.Left, min(maxLeft, clickScreenX-d.px(24)))
		menuAnchor = box(leftTarget, anchor.Top, cardW, anchor.Bottom-anchor.Top)
		menuX = leftTarget
		menuY = anchor.Bottom + d.px(2)
	}
	var opts []menuPlacement
	if key == "ssh" || key == "trace" {
		opts = append(opts, menuPlacement{alignLeft: true})
	}
	d.openTitledContextMenuAt(title, items, menuX, menuY, func(v string) {
		if d.app.module == moduleHome {
			choose(v)
			d.invalidate()
		}
	}, &menuAnchor, opts...)
}
func (d *nativeWindow) homeSettings(next AppSettings) {
	if err := saveSettingsChanges(d.app.settings, next); err != nil {
		d.setToast("无法保存首页设置")
		return
	}
	d.app.settings = next
}
func (d *nativeWindow) homePins() []homeItem {
	var rows []homeItem
	for _, id := range strings.Split(d.app.settings.HomePins, "\n") {
		if a := d.app.assetFor(id); a != nil && id != "" {
			rows = append(rows, homeItem{name: a.name, id: id, kind: a.kind})
		}
	}
	return rows
}
func (d *nativeWindow) homeAction(a action) {
	if d.app.module != moduleHome {
		return
	}
	h := &d.home
	m := &h.mon
	switch a.a {
	case "quick":
		switch module(a.n) {
		case moduleSQL:
			d.switchModule(moduleSQL)
			d.newQueryTab()
		case moduleAPI:
			d.switchModule(moduleAPI)
			d.addAPIRequest()
		case moduleSSH:
			var opts []explorerMenuEntry
			for _, host := range d.app.ssh.hosts {
				label := host.name
				if addr := strings.TrimSpace(sshDisplayAddress(host)); addr != "" && addr != host.name {
					label = host.name + " · " + addr
				}
				opts = append(opts, explorerMenuEntry{kind: host.id, label: label})
			}
			if len(opts) == 0 {
				d.switchModule(moduleSSH)
				d.openSSHHostForm()
				return
			}
			d.homeMenu("ssh", "连接终端", opts, func(id string) { d.switchModule(moduleSSH); d.openSSHHostFromAssets(id) })
		case moduleTrace:
			var opts []explorerMenuEntry
			for _, t := range d.tracerTargets() {
				opts = append(opts, explorerMenuEntry{kind: t.assetID, label: t.name + " · " + t.engine.Label()})
			}
			if len(opts) == 0 {
				d.switchModule(moduleTrace)
				d.setToast("请先添加 SQL Server 或 Oracle 连接")
				return
			}
			d.homeMenu("trace", "选择目标并开始追踪", opts, func(id string) { d.switchModule(moduleTrace); d.tracerOpenTab(id, d.app.tracer.filter, true) })
		}
	case "pin":
		if d.app.assetFor(a.b) != nil {
			d.assetsOpen(a.b)
		}
	case "unpin":
		var ids []string
		for _, v := range d.homePins() {
			if v.id != a.b {
				ids = append(ids, v.id)
			}
		}
		s := d.app.settings
		s.HomePins = strings.Join(ids, "\n")
		d.homeSettings(s)
	case "overview":
		inv := &d.app.inventory
		inv.search, inv.env, inv.kind = "", "all", a.b
		inv.cardRow, inv.detailsOpen = 0, false
		d.switchModule(moduleAssets)
	case "filter":
		if a.n < 0 || a.n >= len(h.recent) {
			return
		}
		h.filter = a.n
		h.items = h.recent[a.n]
		h.sideOffset = 0
	case "item":
		if a.n < 0 || a.n >= len(h.items) {
			return
		}
		item := h.items[a.n]
		// 先校验目标仍存在，再切换模块；失效条目留在首页并提示原因，避免误跳或静默空跳。
		switch item.kind {
		case moduleTrace:
			if item.id != "" {
				if st, err := os.Stat(item.id); err != nil || st.IsDir() {
					d.setToast("追踪快照文件不存在")
					return
				}
				d.switchModule(item.kind)
				d.tracerOpenReplay(item.id)
				return
			}
			if !findTracerSessionIdx(d.app.tracer.sessions, item.traceID) {
				d.setToast("追踪会话已关闭")
				return
			}
			d.switchModule(moduleTrace)
			for i, s := range d.app.tracer.sessions {
				if s.id == item.traceID {
					d.tracerDispatch(action{kind: "tracer-tab", n: i})
					return
				}
			}
			return
		case moduleSQL:
			if !item.history {
				if st, err := os.Stat(item.id); err != nil || st.IsDir() {
					d.setToast("SQL 脚本文件不存在")
					return
				}
				d.switchModule(moduleSQL)
				d.openEmptySnippet(item.id)
				return
			}
			idx := -1
			if d.emptyExplorer != nil {
				for i, e := range d.emptyExplorer.explorer.hist {
					if e.id == item.id {
						idx = i
						break
					}
				}
			}
			if idx < 0 {
				d.setToast("该历史记录已删除")
				return
			}
			d.switchModule(moduleSQL)
			if d.emptyExplorer != nil {
				for i, e := range d.emptyExplorer.explorer.hist {
					if e.id == item.id {
						d.v4OpenHistory(d.emptyExplorer, i)
						return
					}
				}
			}
			return
		case moduleSSH:
			if d.sshHostByID(item.id) == nil {
				d.setToast("该 SSH 主机已删除")
				return
			}
			d.switchModule(moduleSSH)
			d.sshOpenRecent(item.id)
			return
		case moduleAPI:
			exists := false
			for _, e := range d.app.api.historyEntries() {
				if e.id == item.apiID {
					exists = true
					break
				}
			}
			if !exists {
				d.setToast("该 API 历史记录已删除")
				return
			}
			d.switchModule(moduleAPI)
			for i, e := range d.app.api.historyEntries() {
				if e.id == item.apiID {
					d.openAPIHistoryDraft(i)
					return
				}
			}
			return
		}
	case "charts":
		if m.Paused {
			d.setToast("请先恢复采集")
			return
		}
		h.showLocal = !h.showLocal
		m.Reset()
		d.syncHome()
	case "pause":
		m.Paused = !m.Paused
		d.syncHome()
	case "refresh":
		if m.Paused {
			d.setToast("请先恢复采集")
			return
		}
		m.Refresh()
	case "startup":
		var opts []explorerMenuEntry
		for i, k := range []string{"home", "sql", "api", "ssh", "trace", "audit", "assets"} {
			opts = append(opts, explorerMenuEntry{kind: k, label: topBarLabels[moduleOrder[i]], checked: firstNonEmpty(d.app.settings.Startup, "home") == k})
		}
		d.homeMenu(a.a, "默认启动页", opts, func(k string) { s := d.app.settings; s.Startup = k; d.homeSettings(s) })
	case "interval":
		var opts []explorerMenuEntry
		for _, n := range []int{5, 10, 15, 30, 60} {
			opts = append(opts, explorerMenuEntry{kind: strconv.Itoa(n), label: fmt.Sprintf("%d 秒", n), checked: m.Interval == time.Duration(n)*time.Second})
		}
		d.homeMenu(a.a, "刷新频率", opts, func(k string) {
			n, err := strconv.Atoi(k)
			if err == nil && n >= 5 {
				m.SetInterval(time.Duration(n) * time.Second)
			}
		})
	case "target", "manage":
		pins := d.homePins()
		var opts []explorerMenuEntry
		if a.a == "target" {
			opts = append(opts, explorerMenuEntry{kind: "local", label: "本机", checked: h.target == ""})
		}
		for _, v := range d.app.assets {
			checked := v.id == h.target
			if a.a == "target" {
				if v.kind != moduleSQL || d.live == nil {
					continue
				}
			} else {
				checked = false
				for _, p := range pins {
					if p.id == v.id {
						checked = true
					}
				}
			}
			opts = append(opts, explorerMenuEntry{kind: "id:" + v.id, label: v.name + " · " + v.driver, checked: checked})
		}
		if len(opts) == 0 {
			d.setToast("请先在资产页添加资产")
			return
		}
		d.homeMenu(a.a, condStr(a.a == "target", "监控目标", "勾选常用资产"), opts, func(k string) {
			id := strings.TrimPrefix(k, "id:")
			if k == "local" {
				id = ""
			}
			if a.a == "target" {
				if id != h.target {
					h.target = id
					h.showLocal = false
					h.host = ""
					h.offset = 0
					m.Reset()
					d.syncHome()
				}
				return
			}
			var ids []string
			found := false
			for _, p := range pins {
				if p.id == id {
					found = true
				} else {
					ids = append(ids, p.id)
				}
			}
			if !found {
				ids = append(ids, id)
			}
			s := d.app.settings
			s.HomePins = strings.Join(ids, "\n")
			d.homeSettings(s)
		})
	case "hosts":
		opts := []explorerMenuEntry{{kind: "all", label: "全部主机", checked: h.host == ""}}
		seen := map[string]bool{}
		for _, p := range h.latest().Programs {
			if !seen[p.Host] && p.Host != "" {
				seen[p.Host] = true
				opts = append(opts, explorerMenuEntry{kind: "h:" + p.Host, label: p.Host, checked: h.host == p.Host})
			}
		}
		d.homeMenu(a.a, "客户端主机", opts, func(k string) {
			h.host = strings.TrimPrefix(k, "h:")
			if k == "all" {
				h.host = ""
			}
			h.offset = 0
		})
	}
	d.invalidate()
}

// homeStatusBarSummary returns the status bar text and dot color for the home module,
// keeping paused/error semantics consistent with the monitor card.
func (d *nativeWindow) homeStatusBarSummary() (string, uint32) {
	c := d.painter.col()
	dot := c.Success
	text := "首页 · 就绪"
	if d.home.mon.Paused {
		dot = c.Warning
		text = "首页 · 已暂停"
	} else if d.home.latest().Warning != "" {
		dot = c.Danger
		text = "首页 · 采集失败"
	}
	return text, dot
}

func (h *homePage) latest() homemon.Snapshot {
	if n := len(h.mon.History); n > 0 {
		return h.mon.History[n-1]
	}
	return homemon.Empty()
}
func (d *nativeWindow) scrollHome(pt wapi.POINT, delta int) {
	h := &d.home
	by := 1
	if delta > 0 {
		by = -1
	}
	if inside(h.list, pt.X, pt.Y) {
		h.offset = max(0, min(h.limit, h.offset+by))
	}
	if inside(h.pinList, pt.X, pt.Y) {
		h.pinOffset = max(0, min(h.pinLimit, h.pinOffset+by))
	}
	if inside(h.side, pt.X, pt.Y) {
		h.sideOffset = max(0, min(h.sideLimit, h.sideOffset+by))
	}
	d.invalidate()
}

func findTracerSessionIdx(sessions []*tracerSession, id int) bool {
	for _, s := range sessions {
		if s != nil && s.id == id {
			return true
		}
	}
	return false
}

// homeScrollBar returns the SlimScrollBarCore for a home scrollbar drag mode.
func (d *nativeWindow) homeScrollBar(drag int) *SlimScrollBarCore {
	switch drag {
	case 1:
		return &d.home.progBar
	case 2:
		return &d.home.sideBar
	case 3:
		return &d.home.pinBar
	}
	return nil
}

func (d *nativeWindow) homeCurrentScrollOffset(drag int) int {
	switch drag {
	case 1:
		return d.home.offset
	case 2:
		return d.home.sideOffset
	case 3:
		return d.home.pinOffset
	}
	return 0
}

func (d *nativeWindow) homeApplyScrollPos(drag int, pos int64) bool {
	h := &d.home
	switch drag {
	case 1:
		next := int(max(int64(0), min(int64(h.limit), pos)))
		if next != h.offset {
			h.offset = next
			return true
		}
	case 2:
		next := int(max(int64(0), min(int64(h.sideLimit), pos)))
		if next != h.sideOffset {
			h.sideOffset = next
			return true
		}
	case 3:
		next := int(max(int64(0), min(int64(h.pinLimit), pos)))
		if next != h.pinOffset {
			h.pinOffset = next
			return true
		}
	}
	return false
}

func (d *nativeWindow) endHomeScrollbarDrag(release bool) {
	h := &d.home
	for _, b := range []*SlimScrollBarCore{&h.progBar, &h.sideBar, &h.pinBar} {
		if b.Dragging {
			b.OnMouseUp()
		}
	}
	h.scrollDrag = 0
	if release && d.hwnd != 0 {
		if capture, _, _ := getCapture.Call(); capture == d.hwnd {
			procReleaseCapture.Call()
		}
	}
}

func (d *nativeWindow) homeScrollbarMouseDown(x, y int32) bool {
	if d.app.module != moduleHome {
		return false
	}
	h := &d.home
	for _, entry := range []struct {
		id  int
		bar *SlimScrollBarCore
	}{{1, &h.progBar}, {2, &h.sideBar}, {3, &h.pinBar}} {
		bar := entry.bar
		if !bar.Visible || !bar.OnMouseDown(int(x), int(y)) {
			continue
		}
		h.scrollDrag = entry.id
		h.scrollDragY = y
		h.scrollDragStart = d.homeCurrentScrollOffset(entry.id)
		d.homeApplyScrollPos(entry.id, bar.Pos)
		if bar.Dragging && d.hwnd != 0 {
			procSetCapture.Call(d.hwnd)
		}
		d.invalidate()
		return true
	}
	return false
}

func (d *nativeWindow) homeScrollbarMouseMove(x, y int32) bool {
	h := &d.home
	if h.scrollDrag != 0 {
		if d.app.module != moduleHome {
			d.endHomeScrollbarDrag(true)
			return true
		}
		if bar := d.homeScrollBar(h.scrollDrag); bar != nil {
			// 纵向滚动拖拽只关心纵向位移，横向偏出沟槽时仍继续跟手拖动。
			bx := int(x)
			if bar.Dragging {
				bx = int((bar.Track.Left + bar.Track.Right) / 2)
			}
			_, pos := bar.OnMouseMove(bx, int(y))
			if d.homeApplyScrollPos(h.scrollDrag, pos) {
				d.invalidate()
			}
		}
		return true
	}
	changed := false
	for _, bar := range []*SlimScrollBarCore{&h.progBar, &h.sideBar, &h.pinBar} {
		if ch, _ := bar.OnMouseMove(int(x), int(y)); ch {
			changed = true
		}
	}
	if changed {
		d.invalidate()
	}
	return false
}

func (d *nativeWindow) homeScrollbarMouseUp(x, y int32) bool {
	h := &d.home
	if h.scrollDrag == 0 {
		return false
	}
	if bar := d.homeScrollBar(h.scrollDrag); bar != nil && bar.Dragging {
		bx := int(x)
		if bx < int(bar.Track.Left) || bx >= int(bar.Track.Right) {
			bx = int((bar.Track.Left + bar.Track.Right) / 2)
		}
		_, pos := bar.OnMouseMove(bx, int(y))
		d.homeApplyScrollPos(h.scrollDrag, pos)
	}
	d.endHomeScrollbarDrag(true)
	d.invalidate()
	return true
}
