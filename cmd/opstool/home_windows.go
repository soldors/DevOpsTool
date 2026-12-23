package main

import (
	"context"
	"fmt"
	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
	"opstool/internal/homemon"
	"sort"
	"strconv"
	"strings"
	"time"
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
	progBar                              SlimScrollBarCore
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
				h.items = append(h.items, homeItem{name: firstNonEmpty(e.database, e.connName, "历史查询"), id: e.id, kind: moduleSQL, at: e.at, history: true})
			}
		}
	}
	for _, s := range d.sqlSnippets(12) {
		h.items = append(h.items, homeItem{name: s.name + ".sql", id: s.path, kind: moduleSQL, at: s.modified})
	}
	for _, s := range d.app.ssh.sidebar.History {
		item := homeItem{name: s.Name, id: s.HostID, kind: moduleSSH, at: s.ConnectedAt}
		if len([]rune(strings.TrimSpace(s.Name))) <= 2 {
			if host := d.sshHostByID(s.HostID); host != nil {
				item.detail = sshDisplayAddress(*host)
			} else if strings.TrimSpace(s.Address) != "" {
				item.detail = strings.TrimSpace(s.Address)
			}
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
	r := d.home.anchors[key]
	pt := wapi.POINT{X: r.Left, Y: r.Top}
	if d.hwnd != 0 {
		wapi.ClientToScreen(d.hwnd, &pt)
	}
	anchor := box(pt.X, pt.Y, r.Right-r.Left, r.Bottom-r.Top)
	d.openTitledContextMenuAt(title, items, anchor.Right-1, anchor.Bottom-1, func(v string) {
		if d.app.module == moduleHome {
			choose(v)
			d.invalidate()
		}
	}, &anchor)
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
				opts = append(opts, explorerMenuEntry{kind: host.id, label: host.name})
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
		if a.n >= 0 && a.n < len(h.items) {
			item := h.items[a.n]
			d.switchModule(item.kind)
			switch item.kind {
			case moduleTrace:
				if item.id != "" {
					d.tracerOpenReplay(item.id)
					return
				}
				for i, s := range d.app.tracer.sessions {
					if s.id == item.traceID {
						d.tracerDispatch(action{kind: "tracer-tab", n: i})
						return
					}
				}
				d.setToast("追踪会话已关闭")
			case moduleSQL:
				if !item.history {
					d.openEmptySnippet(item.id)
					return
				}
				if d.emptyExplorer != nil {
					for i, e := range d.emptyExplorer.explorer.hist {
						if e.id == item.id {
							d.v4OpenHistory(d.emptyExplorer, i)
							return
						}
					}
				}
				d.setToast("该历史记录已删除")
			case moduleSSH:
				d.sshOpenRecent(item.id)
			case moduleAPI:
				for i, e := range d.app.api.historyEntries() {
					if e.id == item.apiID {
						d.openAPIHistoryDraft(i)
						return
					}
				}
			}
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
