package main

// sql_explorer_v4_windows.go · SQL 左侧「对象浏览器」v4（按 HTML 原型重构）。
//
// 结构：43px 标题栏（主题竖条 + 刷新 + 新建连接）、搜索区（对象视图可见）、
// 弹性滚动内容（对象/收藏/历史三视图）、底部三段切换栏。
// 全部圆角/状态灯/图标走 GDI+ 抗锯齿；滚动只绘制视口内行。

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
	"opstool/internal/core/sqlident"
	"opstool/internal/sqlstore"
)

// ---------- 设计令牌 ----------

type v4Palette struct {
	Surface, Surface2, Surface3, Surface4 uint32
	Border, BorderStrong                  uint32
	Text, Text2, Text3                    uint32
	Accent, AccentHover, AccentPressed    uint32
	AccentSoft, AccentText, AccentOnFill  uint32
	Green, Orange, Red                    uint32
	Dark                                  bool
}

func v4PaletteFor(dark bool) v4Palette {
	ws := workspacePalette(dark)
	theme := newTheme(dark).color
	orange := themeWarningMark
	if dark {
		orange = themeWarningMarkDark
	}
	return v4Palette{
		Surface: ws.Surface, Surface2: ws.Surface2, Surface3: ws.Surface3, Surface4: ws.Surface4,
		Border: ws.Border, BorderStrong: ws.BorderStrong, Text: ws.Text, Text2: ws.Text2, Text3: ws.Text3,
		Accent: theme.Accent, AccentHover: theme.AccentHover, AccentPressed: theme.AccentPressed,
		AccentSoft: theme.AccentSoft, AccentText: theme.AccentText, AccentOnFill: theme.AccentOnFill,
		Green: ws.Green, Orange: orange, Red: ws.RedHard, Dark: dark,
	}
}

// v4Panel 返回当前主题的令牌。
func (d *nativeWindow) v4Panel() v4Palette {
	pal := v4PaletteFor(d.app.theme.dark)
	t := d.activeTheme()
	pal.Accent, pal.AccentHover, pal.AccentPressed = t.Accent, t.AccentHover, t.AccentPressed
	pal.AccentSoft, pal.AccentText, pal.AccentOnFill = t.AccentSoft, t.AccentText, t.AccentOnFill
	return pal
}

// ---------- 状态 ----------

// explorerHistoryEntry 是「历史」子视图的一项。
type explorerHistoryEntry struct {
	id         string
	label      string
	sql        string
	at         time.Time
	status     sqlstore.HistoryStatus
	durationMs int64
	rows       int64
	affected   int64
	connID     string
	connName   string
	database   string
	dialect    string
	errorMsg   string
	routineKey string
}

// explorerHealth 是连接节点的在线状态与延迟。
// identity 冻结产生该结论的连接身份（驱动/地址/端口/库/TLS/凭据），
// 连接身份变化后旧健康必须失效，迟到事件也不得跨身份生效。
type explorerHealth struct {
	ok       bool
	bad      bool
	ms       int64
	identity string
}

// v4 视图编号。
const (
	v4TabObjects   = 0
	v4TabFavorites = 1
	v4TabHistory   = 2
)

// ---------- 几何 ----------

const (
	v4HeaderH          = 43
	v4SearchPadV       = 9
	v4SearchPadH       = PaneContentPad
	v4SearchH          = 29
	v4ContentPadTop    = 6
	v4ContentPadH      = SidebarRowPad
	v4ContentPadBottom = 12
	v4TabbarPadV       = 8
	v4TabbarPadH       = 10
	v4TabBtnH          = 30
	v4TabGap           = 6
	v4ConnRowH         = 44
	v4TreeRowH         = 28
	v4SectionH         = 24
	v4ItemRowH         = 30
	v4FavRowH          = 48
	v4HistRowH         = 52
	v4FilterBarH       = 34
	v4DateHeadH        = 26
	v4IndentBase       = 26
	v4IndentStep       = 16
)

// v4Geometry 是面板四个区域（logical y 以 rect.Top 为基准）。
func (d *nativeWindow) v4Geometry(rect wapi.RECT) (header, search, content, tabbar wapi.RECT) {
	p := d.px
	header = box(rect.Left, rect.Top, rect.Right-rect.Left, p(v4HeaderH))
	tabbar = box(rect.Left, rect.Bottom-p(v4TabbarPadV*2+v4TabBtnH), rect.Right-rect.Left, p(v4TabbarPadV*2+v4TabBtnH))
	searchTop := header.Bottom
	search = box(rect.Left+p(v4SearchPadH), searchTop+p(v4SearchPadV), rect.Right-rect.Left-p(2*v4SearchPadH), p(v4SearchH))
	content = box(rect.Left+p(v4ContentPadH), 0, rect.Right-rect.Left-p(2*v4ContentPadH), 0)
	content.Top = search.Bottom + p(v4SearchPadV) + p(v4ContentPadTop)
	content.Bottom = tabbar.Top - p(v4ContentPadBottom)
	return
}

// v4VisibleContent 返回内容区起点；收藏/历史共用搜索区并在其下增加子筛选栏。
func (d *nativeWindow) v4VisibleContent(rect wapi.RECT, s *session) wapi.RECT {
	_, _, content, _ := d.v4Geometry(rect)
	if s != nil && (s.explorer.tab == v4TabFavorites || s.explorer.tab == v4TabHistory) {
		content.Top += d.px(v4FilterBarH)
	}
	return content
}

// v4FilterBarRect 返回收藏/历史子筛选栏。
func (d *nativeWindow) v4FilterBarRect(rect wapi.RECT, s *session) wapi.RECT {
	_, _, content, _ := d.v4Geometry(rect)
	if s == nil || (s.explorer.tab != v4TabFavorites && s.explorer.tab != v4TabHistory) {
		return wapi.RECT{}
	}
	return box(content.Left, content.Top, content.Right-content.Left, d.px(v4FilterBarH))
}

// v4TabRect 返回底部第 i 个切换按钮。
func (d *nativeWindow) v4TabRect(rect wapi.RECT, index int) wapi.RECT {
	p := d.px
	padX, padY := p(v4TabbarPadH), p(v4TabbarPadV)
	innerW := rect.Right - rect.Left - 2*padX
	top := rect.Bottom - padY - p(v4TabBtnH)
	left := rect.Left + padX + int32(index)*innerW/3
	right := rect.Left + padX + int32(index+1)*innerW/3
	return box(left, top, right-left, p(v4TabBtnH))
}

// v4RowIndent 返回第 depth 层行内容起点。
func (d *nativeWindow) v4RowIndent(content wapi.RECT, depth int) int32 {
	if depth <= 0 {
		return content.Left
	}
	return content.Left + d.px(v4IndentBase+int32(depth-1)*v4IndentStep)
}

// ---------- 行模型 ----------

type v4RowKind int

const (
	v4RowConn v4RowKind = iota
	v4RowDir
	v4RowLeaf
	v4RowSection
	v4RowFav
	v4RowHist
	v4RowHint
	v4RowSearchAction
)

type v4Row struct {
	kind       v4RowKind
	y, h       int32
	depth      int
	assetID    string
	nodeID     string
	label      string
	meta       string
	count      int64
	hasCount   bool
	open       bool
	expandable bool
	starred    bool
	pinned     bool
	favID      string
	health     explorerHealth
	driver     string
	host       string
	port       string
	sub        string
	hist       int
	status     sqlstore.HistoryStatus
	db         string
	durationMs int64
	rowCount   int64
}

// v4BuildRows 生成当前视图的行（对象 / 收藏 / 历史）。
func (d *nativeWindow) v4BuildRows(s *session, content wapi.RECT) []v4Row {
	if s == nil {
		return nil
	}
	e := &s.explorer
	query := strings.ToLower(strings.TrimSpace(effectiveSidebarFilter(d.app.sidebarFilter)))
	var rows []v4Row
	y := content.Top
	appendRow := func(r v4Row) {
		r.y = y
		if r.h == 0 {
			r.h = d.px(v4TreeRowH)
		}
		y += r.h
		rows = append(rows, r)
	}
	switch e.tab {
	case v4TabFavorites:
		return d.v4BuildFavoriteRows(s, content, query)
	case v4TabHistory:
		return d.v4BuildHistoryRows(s, content, query)
	}

	if d.hasSQLExplorer() {
		if search := d.activeExplorerSearch(s); search != nil {
			return d.v4BuildSearchRows(s, content, search)
		}
		query = ""
	}

	// 对象视图：连接平铺在根级（无环境分组）。
	for _, a := range d.app.assets {
		if a.kind != moduleSQL {
			continue
		}
		root := e.nodes[explorerRootID(a.id)]
		open := root != nil && root.open
		health := e.status[a.id]
		conn := v4Row{kind: v4RowConn, assetID: a.id, label: a.name, driver: a.driver,
			host: a.host, port: a.port, open: open, expandable: true, health: health, h: d.px(v4ConnRowH)}
		if query != "" && !v4ConnMatches(d, e, a.id, root, query) {
			continue
		}
		appendRow(conn)
		if root == nil || (!open && query == "") {
			continue
		}
		var walk func(n *explorerNode, depth int)
		walk = func(n *explorerNode, depth int) {
			for _, key := range d.procedureChildren(s, n) {
				child := e.nodes[key]
				if child == nil {
					continue
				}
				hasKids := child.request.Kind != "" || len(child.children) > 0
				if query != "" && !v4NodeMatches(child, query) && !v4SubtreeMatches(e, child, query) {
					continue
				}
				row := v4Row{kind: v4RowLeaf, nodeID: child.id, label: child.label, depth: depth,
					open: child.open, expandable: hasKids, starred: d.isObjectFavorited(e, child), count: child.total, hasCount: child.loaded && child.total > 0}
				if hasKids {
					row.kind = v4RowDir
				}
				if child.load == "" && child.message != "" {
					row.meta = "重试"
				}
				appendRow(row)
				if hasKids && (child.open || query != "") && child.load == "" {
					walk(child, depth+1)
				}
				if child.more && child.load == "" && (child.open || query != "") {
					appendRow(v4Row{kind: v4RowLeaf, nodeID: child.id + "/more", label: "加载更多…", depth: depth + 1, meta: ""})
				}
			}
		}
		walk(root, 1)
	}
	if len(rows) == 0 {
		appendRow(v4Row{kind: v4RowHint, label: "没有匹配的对象", h: d.px(60)})
	}
	return rows
}

func (d *nativeWindow) v4BuildFavoriteRows(s *session, content wapi.RECT, query string) []v4Row {
	e := &s.explorer
	var rows []v4Row
	y := content.Top
	appendRow := func(r v4Row) {
		r.y = y
		if r.h == 0 {
			r.h = d.px(v4ItemRowH)
		}
		y += r.h
		rows = append(rows, r)
	}

	type favEntry struct {
		title, meta, sub string
		section          string
		nodeID, itemID   string
		pinned           bool
	}
	sectionOrder := []string{"收藏的表", "收藏的对象", "收藏的其他"}
	groups := map[string][]favEntry{}
	objectSeen := map[string]bool{}

	var storeItems []sqlstore.FavoriteItem
	if d.favoritesStore != nil {
		storeItems = d.favoritesStore.Items()
	}
	storeByID := map[string]sqlstore.FavoriteItem{}
	for _, it := range storeItems {
		storeByID[it.ID] = it
	}
	objectKeyOf := func(it sqlstore.FavoriteItem) string {
		return strings.Join([]string{it.ConnID, it.Database, it.Schema, it.ObjectName, it.ObjectType}, "\x00")
	}
	storeObjectKey := func(conn, db, schema, name, typ string) string {
		return strings.Join([]string{conn, db, schema, name, typ}, "\x00")
	}
	nodeByKey := map[string]*explorerNode{}
	for _, n := range e.nodes {
		if n == nil {
			continue
		}
		key := storeObjectKey(n.asset, n.entry.Database, n.entry.Schema,
			firstNonEmpty(n.entry.Name, n.label), explorerFavoriteType(n.entry.Kind))
		nodeByKey[key] = n
	}
	for id := range e.fav {
		n := e.nodes[id]
		if n == nil {
			continue
		}
		item, hasItem := storeByID[n.id]
		key := storeObjectKey(n.asset, n.entry.Database, n.entry.Schema, firstNonEmpty(n.entry.Name, n.label), explorerFavoriteType(n.entry.Kind))
		if !hasItem {
			for _, it := range storeItems {
				if it.Kind == sqlstore.FavoriteKindObject && objectKeyOf(it) == key {
					item, hasItem = it, true
					break
				}
			}
		}
		title := n.label
		if hasItem && strings.TrimSpace(item.Title) != "" {
			title = item.Title
		}
		section := "收藏的对象"
		switch n.entry.Kind {
		case browse.ExplorerTable, browse.ExplorerView:
			section = "收藏的表"
		case browse.ExplorerDatabase, browse.ExplorerSchema, browse.ExplorerFunction, browse.ExplorerProcedure:
			section = "收藏的其他"
		}
		entry := favEntry{title: title, meta: v4Qualified(n.entry), sub: explorerFavoriteTypeLabel(n.entry.Kind),
			section: section, nodeID: n.id, pinned: hasItem && item.Pinned}
		if hasItem {
			entry.itemID = item.ID
		}
		groups[section] = append(groups[section], entry)
		objectSeen[key] = true
	}
	// 树节点尚未加载时仍展示持久化对象；点击回退为新建查询，不再“重启后消失”。
	for _, it := range storeItems {
		if it.Kind != sqlstore.FavoriteKindObject {
			continue
		}
		key := objectKeyOf(it)
		if objectSeen[key] {
			continue
		}
		section := "收藏的对象"
		switch strings.ToLower(it.ObjectType) {
		case "table", "view":
			section = "收藏的表"
		case "database", "schema", "proc", "func":
			section = "收藏的其他"
		}
		metaParts := []string{}
		if it.ConnName != "" {
			metaParts = append(metaParts, it.ConnName)
		}
		qualified := strings.Join(nonEmptyStrings(it.Database, it.Schema, it.ObjectName), ".")
		if qualified != "" {
			metaParts = append(metaParts, qualified)
		}
		title := firstNonEmpty(it.Title, it.ObjectName, qualified, "收藏对象")
		typeLabel := "对象"
		switch strings.ToLower(it.ObjectType) {
		case "table":
			typeLabel = "表"
		case "view":
			typeLabel = "视图"
		case "proc":
			typeLabel = "过程"
		case "func":
			typeLabel = "函数"
		case "database":
			typeLabel = "库"
		case "schema":
			typeLabel = "架构"
		}
		sub := typeLabel
		if dialect := strings.TrimSpace(it.Dialect); dialect != "" && !strings.EqualFold(dialect, "any") {
			sub += " · " + strings.ToUpper(dialect)
		}
		var foundNode *explorerNode
		if n := nodeByKey[key]; n != nil {
			foundNode = n
		}
		nodeID := ""
		if foundNode != nil {
			nodeID = foundNode.id
		}
		groups[section] = append(groups[section], favEntry{
			title: title, meta: strings.Join(metaParts, " · "), sub: sub,
			section: section, nodeID: nodeID, itemID: it.ID, pinned: it.Pinned,
		})
		objectSeen[key] = true
	}
	for _, section := range sectionOrder {
		entries := groups[section]
		filtered := entries[:0]
		for _, entry := range entries {
			if !favoriteMatchesQuery(query, entry.title, entry.meta, entry.sub) {
				continue
			}
			filtered = append(filtered, entry)
		}
		groups[section] = filtered
		sort.SliceStable(groups[section], func(i, j int) bool {
			a, b := groups[section][i], groups[section][j]
			if a.pinned != b.pinned {
				return a.pinned
			}
			return strings.ToLower(a.title) < strings.ToLower(b.title)
		})
	}
	if e.favFilter != 2 {
		for _, section := range sectionOrder {
			entries := groups[section]
			if len(entries) == 0 {
				continue
			}
			appendRow(v4Row{kind: v4RowSection, label: section, count: int64(len(entries)), hasCount: true, h: d.px(v4SectionH)})
			for _, entry := range entries {
				appendRow(v4Row{kind: v4RowFav, nodeID: entry.nodeID, favID: firstNonEmpty(entry.nodeID, entry.itemID),
					label: entry.title, meta: entry.meta, sub: entry.sub, pinned: entry.pinned, h: d.px(v4FavRowH)})
			}
		}
	}
	if e.favFilter != 1 {
		var snippets []sqlstore.FavoriteItem
		for _, it := range storeItems {
			if it.Kind != sqlstore.FavoriteKindSnippet {
				continue
			}
			if !favoriteMatchesQuery(query, it.Title, it.SQL, it.Group, it.Dialect) {
				continue
			}
			snippets = append(snippets, it)
		}
		if len(snippets) > 0 {
			// 片段按 (Pinned DESC, Title ASC) 稳定排序，MarkUsed 更新 LastUsedAt 不引起列表跳位。
			sort.SliceStable(snippets, func(i, j int) bool {
				if snippets[i].Pinned != snippets[j].Pinned {
					return snippets[i].Pinned
				}
				ti := firstNonEmpty(snippets[i].Title, summarizeSQL(snippets[i].SQL))
				tj := firstNonEmpty(snippets[j].Title, summarizeSQL(snippets[j].SQL))
				if ti != tj {
					return strings.ToLower(ti) < strings.ToLower(tj)
				}
				return snippets[i].ID < snippets[j].ID
			})
			appendRow(v4Row{kind: v4RowSection, label: "SQL 片段", count: int64(len(snippets)), hasCount: true, h: d.px(v4SectionH)})
			for _, it := range snippets {
				sub := it.Group
				if sub == "" {
					sub = strings.ToUpper(firstNonEmpty(it.Dialect, "any"))
				}
				appendRow(v4Row{kind: v4RowFav, favID: it.ID, label: firstNonEmpty(it.Title, summarizeSQL(it.SQL)),
					meta: summarizeSQL(it.SQL), sub: sub, pinned: it.Pinned, h: d.px(v4FavRowH)})
			}
		}
	}
	if len(rows) == 0 {
		hint := "还没有收藏对象 · 右键对象树加入收藏"
		if query != "" {
			hint = "没有匹配的收藏"
		} else if e.favFilter == 2 {
			hint = "还没有 SQL 片段 · 工具栏「保存片段」创建"
		} else if e.favFilter == 1 {
			hint = "还没有收藏对象"
		}
		appendRow(v4Row{kind: v4RowHint, label: hint, h: d.px(48)})
	}
	return rows
}

func nonEmptyStrings(values ...string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			out = append(out, v)
		}
	}
	return out
}

func (d *nativeWindow) v4BuildHistoryRows(s *session, content wapi.RECT, query string) []v4Row {
	e := &s.explorer
	var rows []v4Row
	y := content.Top
	appendRow := func(r v4Row) {
		r.y = y
		if r.h == 0 {
			r.h = d.px(v4HistRowH)
		}
		y += r.h
		rows = append(rows, r)
	}
	target := d.tabContextOf(s)
	if s == d.emptyExplorer {
		target = d.explorerSelectedNode
	}
	if e.histObjectLabel != "" {
		appendRow(v4Row{kind: v4RowSection, label: "对象 · " + e.histObjectLabel})
	}
	headerCount := len(rows)
	now := time.Now()
	group := ""
	for i := len(e.hist) - 1; i >= 0; i-- {
		h := e.hist[i]
		if e.histObjectKey != "" && h.routineKey != e.histObjectKey {
			continue
		}
		if query != "" && !strings.Contains(strings.ToLower(h.label+" "+h.sql+" "+h.database+" "+h.errorMsg), query) {
			continue
		}
		if e.histFilter == 1 && h.status != sqlstore.HistorySuccess {
			continue
		}
		if e.histFilter == 2 && h.status == sqlstore.HistorySuccess {
			continue
		}
		if e.histSameDB && (target.Database == "" || !strings.EqualFold(h.database, target.Database) ||
			(h.connID != "" && target.ConnID != "" && h.connID != target.ConnID)) {
			continue
		}
		if g := historyDayGroup(h.at, now); g != group {
			group = g
			appendRow(v4Row{kind: v4RowSection, label: g, h: d.px(v4DateHeadH)})
		}
		meta := summarizeSQL(h.sql)
		if h.status != sqlstore.HistorySuccess && h.errorMsg != "" {
			meta = summarizeSQL(h.errorMsg)
		}
		appendRow(v4Row{kind: v4RowHist, label: firstNonEmpty(h.label, summarizeSQL(h.sql)), meta: meta,
			sub: v4ClockLabel(h.at), hist: i, status: statusOfHistory(h.status), db: h.database,
			durationMs: h.durationMs, rowCount: h.rows, h: d.px(v4HistRowH)})
	}
	if len(rows) == headerCount {
		hint := "还没有执行历史"
		if e.histObjectKey != "" {
			hint = "没有此对象的已关联记录"
		}
		switch {
		case query != "":
			hint = "没有匹配的历史 SQL"
		case e.histFilter == 1:
			hint = "没有成功执行记录"
		case e.histFilter == 2:
			hint = "没有失败或取消记录"
		case e.histSameDB:
			hint = condStr(target.Database == "", "请先选择数据库", "当前数据库还没有执行历史")
		}
		appendRow(v4Row{kind: v4RowHint, label: hint, h: d.px(48)})
	}
	return rows
}

// statusOfHistory 把持久化状态映射为结果状态配色，保留只读拦截/取消的区分。
func statusOfHistory(st sqlstore.HistoryStatus) sqlstore.HistoryStatus {
	if st == "" {
		return sqlstore.HistorySuccess
	}
	return st
}

func historyDayGroup(t, now time.Time) string {
	if t.IsZero() {
		return "更早"
	}
	t, now = t.In(time.Local), now.In(time.Local)
	y1, m1, d1 := t.Date()
	y2, m2, d2 := now.Date()
	if y1 == y2 && m1 == m2 && d1 == d2 {
		return "今天"
	}
	yesterday := now.AddDate(0, 0, -1)
	if yy, mm, dd := yesterday.Date(); y1 == yy && m1 == mm && d1 == dd {
		return "昨天"
	}
	start := now.AddDate(0, 0, -7)
	if !t.Before(time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, start.Location())) {
		return "近7天"
	}
	return "更早"
}

func v4ConnMatches(d *nativeWindow, e *explorerSession, assetID string, root *explorerNode, query string) bool {
	for _, a := range d.app.assets {
		if a.id != assetID {
			continue
		}
		if strings.Contains(strings.ToLower(a.name), query) || strings.Contains(strings.ToLower(a.host), query) {
			return true
		}
	}
	return root != nil && v4SubtreeMatches(e, root, query)
}

func v4NodeMatches(n *explorerNode, query string) bool {
	return strings.Contains(strings.ToLower(n.label), query)
}

func v4SubtreeMatches(e *explorerSession, n *explorerNode, query string) bool {
	for _, key := range n.children {
		child := e.nodes[key]
		if child == nil {
			continue
		}
		if v4NodeMatches(child, query) || v4SubtreeMatches(e, child, query) {
			return true
		}
	}
	return false
}

func v4Qualified(e browse.ExplorerEntry) string {
	parts := []string{}
	if e.Database != "" {
		parts = append(parts, e.Database)
	}
	if e.Schema != "" {
		parts = append(parts, e.Schema)
	}
	if e.Name != "" {
		parts = append(parts, e.Name)
	}
	return strings.Join(parts, ".")
}

func summarizeSQL(sql string) string {
	s := strings.Join(strings.Fields(sql), " ")
	if len([]rune(s)) > 46 {
		return string([]rune(s)[:46]) + "…"
	}
	return s
}

func v4ClockLabel(t time.Time) string {
	now := time.Now()
	if t.Year() == now.Year() && t.YearDay() == now.YearDay() {
		return t.Format("15:04")
	}
	if now.Sub(t) < 48*time.Hour {
		return "昨天 " + t.Format("15:04")
	}
	return t.Format("01-02")
}

// ---------- 绘制 ----------

// paintExplorerV4 绘制整个 v4 面板并注册命中区。
func (d *nativeWindow) paintExplorerV4(dc uintptr, rect wapi.RECT, s *session) {
	s.explorer.status = d.sharedHealth()
	p := d.painter
	pal := d.ideSidePanel()
	e := &s.explorer
	panel := d.explorerPanelRects(rect, s)
	header, search, tabbar := panel.header, panel.search, panel.tabbar

	p.fillRect(dc, rect, pal.Surface)

	// 标题栏
	p.fillRect(dc, header, pal.Surface2)
	p.hLine(dc, header.Left, header.Bottom-1, header.Right-header.Left, pal.Border)
	bar := box(header.Left+d.px(14), header.Top+(header.Bottom-header.Top-d.px(11))/2, d.px(3), d.px(11))
	aaFillRoundRect(dc, p, bar, d.px(2), pal.Accent)
	d.v4TextLeft(dc, box(bar.Right+d.px(8), header.Top, header.Right-bar.Right-d.px(100), header.Bottom-header.Top),
		p.panelTitle, pal.Text2, "对象浏览器")

	newR, refR := panel.add, panel.refresh
	v4IconButton(d, dc, refR, pal, func(r wapi.RECT) { v4RefreshIcon(dc, r, pal.Text3) })
	v4IconButton(d, dc, newR, pal, func(r wapi.RECT) { v4PlusIcon(dc, r, pal.Text3) })
	d.hits.addFocus(refR, d.explorerHit(s, "explorer-refresh", ""), "刷新对象树")
	d.hits.addFocus(newR, act("sql-new-connection", "", 0), "新建数据库连接")

	// 搜索区：对象 / 收藏 / 历史共用，占位符随页签切换。
	if e.tab == v4TabObjects || e.tab == v4TabFavorites || e.tab == v4TabHistory {
		placeholder := "筛选连接 / 表 / 视图…"
		switch e.tab {
		case v4TabFavorites:
			placeholder = "筛选收藏对象 / SQL 片段…"
		case v4TabHistory:
			placeholder = "筛选历史 SQL / 库名 / 报错…"
		default:
			if d.hasSQLExplorer() {
				placeholder = "输入对象名，按 Enter 搜索"
			}
		}
		d.paintObjectSearch(dc, search, p.status, placeholder, d.ideSearchFill(), pal.BorderStrong, pal.Text, pal.Text3)
	}

	// 内容：计算视口与滚动范围，裁剪后只绘可视行，再绘制按需滚动条。
	if bar := d.v4FilterBarRect(rect, s); bar != (wapi.RECT{}) {
		d.v4PaintFilterBar(dc, bar, s, pal)
	}
	content := d.v4VisibleContent(rect, s)
	rows := d.v4BuildRows(s, content)
	m := d.v4ScrollMetricsOf(dc, content, rows, s)
	e.scrollX = max(0, min(m.maxX, e.scrollX))
	e.maxScrollX, e.maxScrollY = m.maxX, m.maxY
	if d.app.sidebarScroll < 0 {
		d.app.sidebarScroll = 0
	}
	if d.app.sidebarScroll > m.maxY {
		d.app.sidebarScroll = m.maxY
	}
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(m.viewport.Left), uintptr(m.viewport.Top), uintptr(m.viewport.Right), uintptr(m.viewport.Bottom))
	}
	scroll := d.app.sidebarScroll
	firstRowHit := len(d.hits.regions)
	for _, row := range rows {
		y := row.y - scroll
		if y+row.h <= m.viewport.Top || y >= m.viewport.Bottom {
			continue
		}
		row.y = y
		d.v4PaintRowFixed(dc, m.viewport, row, s, pal, e.scrollX)
	}
	if len(rows) == 1 && rows[0].kind == v4RowHint && strings.Contains(rows[0].label, "没有匹配") {
		midY := (m.viewport.Top + m.viewport.Bottom) / 2
		v4SearchIcon(dc, box((m.viewport.Left+m.viewport.Right)/2-d.px(9), midY-d.px(30), d.px(18), d.px(18)), pal.Text3)
		p.textCenter(dc, box(m.viewport.Left, midY-d.px(6), m.viewport.Right-m.viewport.Left, d.px(20)), p.status, pal.Text3, "没有匹配的对象")
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
	// 滚动列表的命中区统一裁剪到 m.viewport：不可能覆盖顶部筛选栏「清空」或底部切换栏。
	d.clipAssetHits(firstRowHit, m.viewport)
	d.v4PaintScrollbars(dc, m, s, pal)
	// 对象页的长名称也需要 Tooltip；收藏/历史页仍显示 SQL 预览。
	if e.tab == v4TabFavorites || e.tab == v4TabHistory || d.explorerTip.visible {
		d.paintExplorerTooltip(dc, rect, m.viewport, pal)
	}

	d.paintSidebarSegments(dc, rect, tabbar, pal, e.tab, [3]sidebarSegment{
		{"对象", v4DatabaseIcon, act("explorer-tab", "对象", s.id)},
		{"收藏", v4FavoriteSegmentIcon, act("explorer-tab", "收藏", s.id)},
		{"历史", v4ClockIcon, act("explorer-tab", "历史", s.id)},
	})
}

// v4PaintFilterBar 绘制收藏/历史子筛选：胶囊状态、当前库开关与清空。
func (d *nativeWindow) v4PaintFilterBar(dc uintptr, r wapi.RECT, s *session, pal v4Palette) {
	p, px := d.painter, d.px
	e := &s.explorer
	p.fillRect(dc, r, pal.Surface)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, pal.Border)
	chip := func(x int32, label string, active bool, a action, tip string) int32 {
		w := textWidth(dc, p.status, label) + px(12)
		cr := box(x, r.Top+px(6), w, px(22))
		if active {
			aaFillRoundRect(dc, p, cr, px(11), pal.AccentSoft)
			aaStrokeRoundRect(dc, p, cr, px(11), blendColor(pal.AccentSoft, pal.Accent, 0.45), 1)
			p.textCenter(dc, cr, p.status, pal.Accent, label)
		} else {
			if d.hoverIn(cr) {
				aaFillRoundRect(dc, p, cr, px(11), pal.Surface3)
			}
			p.textCenter(dc, cr, p.status, pal.Text2, label)
		}
		d.hits.addFocus(cr, a, tip)
		return cr.Right + px(2)
	}
	x := r.Left + px(2)
	if e.tab == v4TabFavorites {
		x = chip(x, "全部", e.favFilter == 0, act("explorer-fav-filter", "all", s.id), "显示全部收藏")
		x = chip(x, "对象", e.favFilter == 1, act("explorer-fav-filter", "object", s.id), "仅显示收藏对象")
		chip(x, "片段", e.favFilter == 2, act("explorer-fav-filter", "snippet", s.id), "仅显示 SQL 片段")
		return
	}
	x = chip(x, "全部", e.histFilter == 0, act("explorer-hist-filter", "all", s.id), "显示全部历史")
	x = chip(x, "成功", e.histFilter == 1, act("explorer-hist-filter", "success", s.id), "仅显示成功记录")
	x = chip(x, "失败", e.histFilter == 2, act("explorer-hist-filter", "failed", s.id), "仅显示失败/取消记录")
	// 右侧：仅当前库 + 清空。窄面板下按内容宽度自适应。
	clearW := textWidth(dc, p.status, "清空") + px(12)
	clearR := box(r.Right-px(2)-clearW, r.Top+px(6), clearW, px(22))
	scopeLabel := "仅当前库"
	if textWidth(dc, p.status, scopeLabel)+px(12) > clearR.Left-px(4)-x {
		scopeLabel = "本库"
	}
	scopeW := textWidth(dc, p.status, scopeLabel) + px(12)
	scopeR := box(clearR.Left-px(4)-scopeW, r.Top+px(6), scopeW, px(22))
	if scopeR.Left >= x {
		if e.histSameDB {
			aaFillRoundRect(dc, p, scopeR, px(11), pal.AccentSoft)
			aaStrokeRoundRect(dc, p, scopeR, px(11), blendColor(pal.AccentSoft, pal.Accent, 0.45), 1)
			p.textCenter(dc, scopeR, p.status, pal.Accent, scopeLabel)
		} else {
			if d.hoverIn(scopeR) {
				aaFillRoundRect(dc, p, scopeR, px(11), pal.Surface3)
			}
			p.textCenter(dc, scopeR, p.status, pal.Text3, scopeLabel)
		}
		d.hits.addFocus(scopeR, act("explorer-hist-scope", "", s.id), "仅显示当前数据库")
	}
	if d.hoverIn(clearR) {
		aaFillRoundRect(dc, p, clearR, px(11), blendColor(pal.Surface3, pal.Red, 0.14))
	}
	p.textCenter(dc, clearR, p.status, pal.Red, "清空")
	d.hits.addFocus(clearR, act("explorer-hist-clear", "", s.id), "清空执行历史")
}

// v4IconButton 绘制 24×24 图标按钮（Hover 背景 + 边框）。
func v4IconButton(d *nativeWindow, dc uintptr, r wapi.RECT, pal v4Palette, draw func(wapi.RECT)) {
	if d.hoverIn(r) {
		aaFillRoundRect(dc, d.painter, r, d.px(6), pal.Surface3)
		aaStrokeRoundRect(dc, d.painter, r, d.px(6), pal.Border, 1)
	}
	draw(box(r.Left+d.px(5), r.Top+d.px(5), r.Right-r.Left-d.px(10), r.Bottom-r.Top-d.px(10)))
}

// driverBadgeFill 返回驱动徽标底色。
//
// 与 SSH 主机徽标保持一致：跟随当前主题强调色（Light/Dark 各自取 Accent），
// 不再使用写死的品牌色，切换主题时徽标随之变化。
func (d *nativeWindow) driverBadgeFill() uint32 {
	return d.activeTheme().Accent
}

// v4DriverBadge 绘制驱动徽标：底色跟随主题强调色（driverBadgeFill）。
func v4DriverBadge(d *nativeWindow, dc uintptr, r wapi.RECT, driver string) {
	aaFillRoundRect(dc, d.painter, r, d.px(RadiusControl), d.driverBadgeFill())
	d.painter.textCenter(dc, r, d.painter.badge, themeWhite, v4DriverLabel(driver))
}

// v4DriverLabel 返回驱动徽标文案（MS / PG / MY / OR / RD / DB）。
//
// 只负责标签：配色统一由 driverBadgeFill 取主题强调色，
// 不再保留按驱动写死的品牌色，避免主题切换时徽标不跟随。
func v4DriverLabel(driver string) string {
	lower := strings.ToLower(driver)
	switch {
	case lower == "my", strings.Contains(lower, "mysql"), strings.Contains(lower, "mariadb"):
		return "MY"
	case lower == "ms", strings.Contains(lower, "sql server"), strings.Contains(lower, "mssql"):
		return "MS"
	case lower == "or", strings.Contains(lower, "oracle"):
		return "OR"
	case lower == "rd", strings.Contains(lower, "redis"):
		return "RD"
	case lower == "db":
		return "DB"
	default:
		return "PG"
	}
}

// formatCount 把数量格式化为 1,024 / 3.6M。
func formatCount(n int64) string {
	switch {
	case n >= 1_000_000:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 10_000:
		return fmt.Sprintf("%.0fK", float64(n)/1_000)
	}
	s := fmt.Sprintf("%d", n)
	var out []byte
	for i, c := range []byte(s) {
		if i > 0 && (len(s)-i)%3 == 0 {
			out = append(out, ',')
		}
		out = append(out, c)
	}
	return string(out)
}

// insertExplorerHistory 把历史 SQL 插入当前编辑器光标处（单步撤销）。
func (d *nativeWindow) insertExplorerHistory(sql string) {
	pane, ok := d.panes[d.sessionID()]
	if !ok || pane == nil || sql == "" {
		d.setToast("当前没有可用的 SQL 编辑器")
		return
	}
	_, caret := pane.SelectionEndpoints()
	text := ensureInsertLineBreaks(pane.GetText(), caret, sql)
	pane.UndoGroup(func() { pane.ReplaceRange(caret, caret, text) })
	pane.Focus()
	d.invalidate()
}

// ensureInsertLineBreaks avoids gluing inserted SQL onto existing tokens at the caret
// (e.g. "biz_chargeSELECT ...") by adding a leading newline when needed.
func ensureInsertLineBreaks(full string, caret int, text string) string {
	pos := max(0, min(caret, len(full)))
	prefix := ""
	if pos > 0 && strings.TrimSpace(full[:pos]) != "" && !strings.HasSuffix(full[:pos], "\n") {
		prefix = "\n"
	}
	out := prefix + text
	if strings.TrimSpace(text) != "" && !strings.HasSuffix(out, "\n") {
		out += "\n"
	}
	return out
}

// pushExplorerHistoryLocal 只写入当前会话内存列表（用于打开标签时回放，不冒充执行记录）。
func (d *nativeWindow) pushExplorerHistoryLocal(s *session, label, sql string) bool {
	if s == nil || strings.TrimSpace(sql) == "" {
		return false
	}
	e := &s.explorer
	for _, h := range e.hist {
		if h.sql == sql {
			return false
		}
	}
	e.hist = append(e.hist, explorerHistoryEntry{
		label: label, sql: sql, at: time.Now(), status: sqlstore.HistorySuccess,
		connID: s.assetID, connName: d.nodeAssetName(s.assetID), database: s.queryDatabase,
		dialect: d.nodeDialectString(&explorerNode{asset: s.assetID}),
	})
	if len(e.hist) > 200 {
		e.hist = e.hist[len(e.hist)-200:]
	}
	return true
}

// pushExplorerHistory 记录一条已完成后台可回放的历史（测试/显式成功路径）。
func (d *nativeWindow) pushExplorerHistory(s *session, label, sql string) {
	if !d.pushExplorerHistoryLocal(s, label, sql) {
		return
	}
	d.appendSQLHistory(s, sql, sqlstore.HistorySuccess, 0, 0, 0, "")
}

// favKey 返回收藏/历史项的定位键（收藏用节点 ID，历史用索引）。
func favKey(row v4Row) string {
	if row.kind == v4RowHist {
		return strconv.Itoa(row.hist)
	}
	if row.favID != "" {
		return row.favID
	}
	return row.nodeID
}

// explorerOpenThrottled 合并系统双击产生的两次 LBUTTONUP，避免重复开标签/重复插入。
func (d *nativeWindow) explorerOpenThrottled(key string) bool {
	now := time.Now()
	if key != "" && key == d.lastExplorerOpenKey && now.Sub(d.lastExplorerOpenAt) < 500*time.Millisecond {
		return true
	}
	d.lastExplorerOpenKey, d.lastExplorerOpenAt = key, now
	return false
}

// ---------- 视图动作（action 与测试共用） ----------

// v4SetTab 切换底部视图（对象 / 收藏 / 历史）。
// explorerFilterChanged invalidates submitted results when the object search text changes.
func (d *nativeWindow) explorerFilterChanged() {
	s := d.explorerSearchSession()
	if s != nil && s.explorer.tab == v4TabObjects {
		d.explorerSearchChanged()
	} else if s != nil {
		switch s.explorer.tab {
		case v4TabFavorites:
			d.app.filterFavorites = d.app.sidebarFilter
		case v4TabHistory:
			d.app.filterHistory = d.app.sidebarFilter
		}
	}
	d.invalidate()
}

func (d *nativeWindow) v4SetTab(s *session, label string) {
	if s == nil {
		return
	}
	switch s.explorer.tab {
	case v4TabObjects:
		d.app.filterObjects = d.app.sidebarFilter
	case v4TabFavorites:
		d.app.filterFavorites = d.app.sidebarFilter
	case v4TabHistory:
		d.app.filterHistory = d.app.sidebarFilter
	}
	switch label {
	case "收藏":
		s.explorer.tab = v4TabFavorites
		d.app.sidebarFilter = d.app.filterFavorites
	case "历史":
		s.explorer.histObjectKey, s.explorer.histObjectLabel = "", ""
		s.explorer.tab = v4TabHistory
		d.app.sidebarFilter = d.app.filterHistory
	default:
		s.explorer.tab = v4TabObjects
		d.app.sidebarFilter = d.app.filterObjects
	}
	d.app.sidebarScroll = 0
	d.clearExplorerTooltip()
	d.invalidate()
}

// v4SelectNode 选中树节点（不改变展开状态）。
func (d *nativeWindow) v4SelectNode(s *session, id string) {
	if s == nil {
		return
	}
	if n := s.explorer.nodes[id]; n != nil {
		s.explorer.selected = n.id
		if asset := d.nodeAssetID(s, n); asset != "" {
			s.browse = asset
		}
		d.rememberNodeContext(s, n)
		d.followInspectorNode(s, n)
	}
	d.invalidate()
}

// v4ToggleFavorite 切换收藏状态。
func (d *nativeWindow) v4ToggleFavorite(s *session, id string) {
	if s == nil || id == "" {
		return
	}
	e := &s.explorer
	if e.fav == nil {
		e.fav = map[string]bool{}
	}
	if d.uiFav == nil {
		d.uiFav = map[string]bool{}
	}
	n := e.nodes[id]
	on := e.fav[id] || d.uiFav[id] || d.isObjectFavorited(e, n)
	if on {
		delete(e.fav, id)
		delete(d.uiFav, id)
		if n != nil {
			d.persistObjectFavorite(s, n, false)
		}
	} else {
		e.fav[id] = true
		if n != nil {
			d.persistObjectFavorite(s, n, true)
		}
	}
	d.invalidate()
	d.saveUIConfig()
}

// v4OpenFavorite 优先按节点定位；节点未加载时回退到持久化片段/对象条目。
func (d *nativeWindow) v4OpenFavorite(s *session, id string) {
	if s != nil && s.explorer.nodes[id] != nil {
		d.v4JumpFavorite(s, id)
		return
	}
	if d.favoritesStore == nil {
		return
	}
	for _, it := range d.favoritesStore.Items() {
		if it.ID != id {
			continue
		}
		_ = d.favoritesStore.MarkUsed(id)
		if it.Kind == sqlstore.FavoriteKindSnippet {
			d.insertOrOpenSnippet(it.SQL)
			return
		}
		// 收藏对象只读草稿预览：绝不自动执行；已有同对象未修改标签则直接复用激活。
		schema := it.Schema
		for i, existing := range d.app.sessions {
			if d.sessionDirty(existing) || existing.object != it.ObjectName {
				continue
			}
			if it.ConnID != "" && existing.assetID != it.ConnID && existing.browse != it.ConnID {
				continue
			}
			if it.Database != "" && existing.queryDatabase != it.Database {
				continue
			}
			if it.Schema != "" && existing.ctxSchema != "" && !strings.EqualFold(existing.ctxSchema, it.Schema) {
				continue
			}
			schema = existing.ctxSchema
			d.activateSession(i)
			d.invalidate()
			return
		}
		draft := favoriteObjectDraftSQL(it, schema)
		ns := d.newExplorerQuerySchema(it.ConnID, it.Database, it.Schema, it.ObjectName, draft)
		if ns != nil {
			ns.object = it.ObjectName
			ns.objectAsset = it.ConnID
			ns.savedHash = sessionTextHash(draft)
			ns.savedEmpty = strings.TrimSpace(draft) == ""
		}
		return
	}
}

// favoriteObjectDraftSQL builds a read-only preview draft for a favorite object.
func favoriteObjectDraftSQL(it sqlstore.FavoriteItem, schemaOverride string) string {
	dialect := firstNonEmpty(it.Dialect, "postgres")
	schema := firstNonEmpty(schemaOverride, it.Schema)
	qual := sqlident.QuoteQualified(dialect, schema, it.ObjectName)
	typ := strings.ToLower(it.ObjectType)
	switch {
	case strings.Contains(typ, "proc"), strings.Contains(typ, "function"), strings.Contains(typ, "routine"):
		return fmt.Sprintf("-- 收藏对象: %s (%s)\n-- 存储过程/函数仅生成说明，不会自动执行；请补充参数后手动编写调用。\n", qual, it.ObjectType)
	case sqlident.Normalize(dialect) == sqlident.MSSQL:
		return fmt.Sprintf("SELECT TOP 100 * FROM %s;", qual)
	case sqlident.Normalize(dialect) == sqlident.Oracle:
		return sqlident.PreviewSQL(dialect, schema, it.ObjectName, 100)
	default:
		return fmt.Sprintf("SELECT * FROM %s LIMIT 100;", qual)
	}
}

func (d *nativeWindow) insertOrOpenSnippet(sql string) {
	if d.app.currentSession() == nil {
		d.newExplorerQuery("", "", "SQL 片段", sql)
		return
	}
	d.insertIntoEditor(sql)
}

// v4InsertFavorite 把收藏对象名或片段 SQL 插入当前编辑器，不执行、不跳转。
func (d *nativeWindow) v4InsertFavorite(s *session, id string) {
	if s == nil || id == "" {
		return
	}
	if n := s.explorer.nodes[id]; n != nil {
		d.insertIntoEditor(d.explorerQualifiedFor(n.asset, n.entry))
		return
	}
	if d.favoritesStore == nil {
		return
	}
	for _, it := range d.favoritesStore.Items() {
		if it.ID != id {
			continue
		}
		_ = d.favoritesStore.MarkUsed(id)
		if it.Kind == sqlstore.FavoriteKindSnippet {
			d.insertIntoEditor(it.SQL)
			return
		}
		parts := nonEmptyStrings(it.Database, it.Schema, it.ObjectName)
		d.insertIntoEditor(strings.Join(parts, "."))
		return
	}
}

func (d *nativeWindow) clearExplorerHistory(s *session) {
	if s == nil {
		return
	}
	if d.hwnd != 0 {
		d.showConfirm(5, "清空执行历史", "将删除全部 SQL 执行历史记录。该操作不可撤销。", "清空", s.id)
		return
	}
	d.clearExplorerHistoryNow(s)
}

func (d *nativeWindow) handleExplorerHistoryAction(s *session, a action) bool {
	if s == nil {
		return false
	}
	switch a.kind {
	case "explorer-hist", "explorer-hist-insert":
		idx, err := strconv.Atoi(a.a)
		if err != nil || idx < 0 || idx >= len(s.explorer.hist) {
			return true
		}
		if a.kind == "explorer-hist-insert" {
			// 插入到当前激活编辑器（不要求历史面板归属的 s 与当前会话指针相同）；
			// 只有 0 标签空态才回退新建 1 个标签回填，绝不重复新开标签。
			if d.app.currentSession() != nil {
				d.insertExplorerHistory(s.explorer.hist[idx].sql)
				return true
			}
		}
		d.v4OpenHistory(s, idx)
		return true
	case "explorer-hist-filter":
		switch a.a {
		case "success":
			s.explorer.histFilter = 1
		case "failed":
			s.explorer.histFilter = 2
		default:
			s.explorer.histFilter = 0
		}
	case "explorer-hist-scope":
		s.explorer.histSameDB = !s.explorer.histSameDB
	case "explorer-hist-clear":
		d.clearExplorerHistory(s)
		return true
	default:
		return false
	}
	d.app.sidebarScroll = 0
	d.clearExplorerTooltip()
	d.invalidate()
	return true
}

func (d *nativeWindow) clearExplorerHistoryNow(s *session) {
	if s == nil {
		return
	}
	if d.historyStore != nil {
		_ = d.historyStore.Clear()
	}
	d.setExplorerHistoryRows(nil)
	d.clearExplorerTooltip()
	d.app.sidebarScroll = 0
	d.setToast("已清空执行历史")
	d.invalidate()
}

// v4JumpFavorite 从收藏定位回对象视图：选中并展开祖先。
func (d *nativeWindow) v4JumpFavorite(s *session, id string) {
	if s == nil {
		return
	}
	e := &s.explorer
	leaf := e.nodes[id]
	if leaf == nil {
		return
	}
	e.tab = v4TabObjects
	e.selected = leaf.id
	s.browse = leaf.asset
	for cur := leaf; cur != nil && cur.parent != ""; {
		parent := e.nodes[cur.parent]
		if parent == nil {
			break
		}
		parent.open = true
		cur = parent
	}
	if root := e.nodes[explorerRootID(leaf.asset)]; root != nil {
		root.open = true
	}
	d.invalidate()
}

// v4OpenHistory 在新标签中回填历史 SQL。
func (d *nativeWindow) v4OpenHistory(s *session, idx int) {
	if s == nil || idx < 0 || idx >= len(s.explorer.hist) {
		return
	}
	h := s.explorer.hist[idx]
	// 历史双击只新建标签回填，绝不自动执行；优先沿用原连接/库。
	d.newExplorerQuery(firstNonEmpty(h.connID, s.assetID), firstNonEmpty(h.database, s.queryDatabase), d.nextHistoryTabTitle(h), h.sql)
}

// nextHistoryTabTitle 为从历史打开的标签生成有辨识度的名称，并在重名时追加序号。
func (d *nativeWindow) nextHistoryTabTitle(h explorerHistoryEntry) string {
	base := strings.TrimSpace(firstNonEmpty(suggestSnippetTitle(h.sql), h.label, h.database, "历史 SQL"))
	if strings.HasSuffix(strings.ToLower(base), ".sql") {
		base = strings.TrimSpace(base[:len(base)-4])
	}
	if base == "" {
		base = "历史 SQL"
	}
	if runes := []rune(base); len(runes) > 24 {
		base = string(runes[:23]) + "…"
	}
	nameExists := func(name string) bool {
		for _, s := range d.app.sessions {
			if s != nil && s.name == name {
				return true
			}
		}
		return false
	}
	if !nameExists(base + ".sql") {
		return base
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s (%d)", base, n)
		if !nameExists(candidate + ".sql") {
			return candidate
		}
	}
}

// normalizeFavoriteQuery 归一化收藏页筛选词：剥掉「对象:」「表:」「过程:」等中文前缀，
// 再去掉库/架构限定（dbo.p_bgqx → p_bgqx 也参与匹配），统一小写。
func normalizeFavoriteQuery(raw string) string {
	q := strings.TrimSpace(raw)
	if i := strings.LastIndex(q, ":"); i >= 0 {
		q = strings.TrimSpace(q[i+1:])
	}
	if i := strings.LastIndex(q, "："); i >= 0 {
		q = strings.TrimSpace(q[i+1:])
	}
	return strings.ToLower(q)
}

// favoriteMatchesQuery 统一归一化匹配：同时比较「裸名 / schema.name / 全限定名」
// 与标题、元信息、类型标签，避免入库与筛选字段格式不一致导致"刚收藏却查不到"。
func favoriteMatchesQuery(query string, fields ...string) bool {
	q := normalizeFavoriteQuery(query)
	if q == "" {
		return true
	}
	// 裸名：取最后一个点号之后的部分。
	bare := q
	if i := strings.LastIndex(q, "."); i >= 0 && i+1 < len(q) {
		bare = q[i+1:]
	}
	for _, f := range fields {
		v := strings.ToLower(strings.TrimSpace(f))
		if v == "" {
			continue
		}
		if strings.Contains(v, q) || strings.Contains(v, bare) {
			return true
		}
		// 反向：字段是限定名、筛选是裸名。
		if i := strings.LastIndex(v, "."); i >= 0 && i+1 < len(v) {
			if strings.Contains(v[i+1:], bare) {
				return true
			}
		}
	}
	return false
}
