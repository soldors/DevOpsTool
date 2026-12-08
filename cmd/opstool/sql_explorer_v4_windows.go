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
	var pal v4Palette
	if dark {
		pal = v4Palette{Surface: rgb(0x16, 0x1b, 0x23), Surface2: rgb(0x1b, 0x21, 0x2a),
			Surface3: rgb(0x20, 0x27, 0x33), Surface4: rgb(0x26, 0x2e, 0x3b),
			Border: rgb(0x25, 0x2d, 0x3a), BorderStrong: rgb(0x33, 0x3d, 0x4d),
			Text: rgb(0xE4, 0xE9, 0xF1), Text2: rgb(0x9B, 0xA7, 0xB8), Text3: rgb(0x6B, 0x76, 0x88),
			Green: rgb(0x3F, 0xB9, 0x50), Orange: rgb(0xD2, 0x99, 0x22), Red: rgb(0xF8, 0x51, 0x49), Dark: true}
	} else {
		pal = v4Palette{Surface: rgb(0xFF, 0xFF, 0xFF), Surface2: rgb(0xF8, 0xF9, 0xFB),
			Surface3: rgb(0xF1, 0xF3, 0xF7), Surface4: rgb(0xE9, 0xED, 0xF3),
			Border: rgb(0xD8, 0xDE, 0xE9), BorderStrong: rgb(0xCB, 0xD5, 0xE1),
			Text: rgb(0x11, 0x18, 0x27), Text2: rgb(0x4B, 0x55, 0x63), Text3: rgb(0x6B, 0x72, 0x80),
			Green: rgb(0x16, 0xA3, 0x4A), Orange: rgb(0xD9, 0x77, 0x06), Red: rgb(0xDC, 0x26, 0x26)}
	}
	a := accentScaleFor(dark, AccentIndigo)
	pal.Accent, pal.AccentHover, pal.AccentPressed = a.accent, a.hover, a.pressed
	pal.AccentSoft, pal.AccentText, pal.AccentOnFill = a.soft, a.text, rgb(0xFF, 0xFF, 0xFF)
	return pal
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
	v4SearchPadH       = 10
	v4SearchH          = 29
	v4ContentPadTop    = 6
	v4ContentPadH      = 7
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
	gap := p(v4TabGap)
	btnW := (innerW - 2*gap) / 3
	top := rect.Bottom - padY - p(v4TabBtnH)
	return box(rect.Left+padX+int32(index)*(btnW+gap), top, btnW, p(v4TabBtnH))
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

func v4SourceLabel(e browse.ExplorerEntry) string {
	if e.Database != "" {
		return e.Database
	}
	if e.Schema != "" {
		return e.Schema
	}
	return "对象"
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
	p := d.painter
	pal := d.v4Panel()
	e := &s.explorer
	panel := d.explorerPanelRects(rect, s)
	header, search, tabbar := panel.header, panel.search, panel.tabbar

	p.fillRect(dc, rect, pal.Surface)
	p.vLine(dc, rect.Right-1, rect.Top, rect.Bottom-rect.Top, pal.Border)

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
	d.hits.addFocus(newR, act("asset-new", "", 0), "新建连接")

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
		d.paintObjectSearch(dc, search, p.status, placeholder, pal.Surface3, pal.BorderStrong, pal.Text, pal.Text3)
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
	d.v4PaintScrollbars(dc, m, s, pal)
	// 对象页的长名称也需要 Tooltip；收藏/历史页仍显示 SQL 预览。
	if e.tab == v4TabFavorites || e.tab == v4TabHistory || d.explorerTip.visible {
		d.paintExplorerTooltip(dc, rect, m.viewport, pal)
	}

	// 分隔条的热区贴在面板边界，与内容区内的滚动条分开。
	sashW := d.px(8)
	sash := box(rect.Right-sashW/2, m.viewport.Top, sashW, m.viewport.Bottom-m.viewport.Top)
	d.paintSQLSplitterHandle(dc, sash, d.ws(), true, d.explorerDragging)
	d.hits.addFocus(sash, act("explorer-resize", "", s.id), "调整对象浏览器宽度")
	// 底部切换栏
	p.fillRect(dc, tabbar, pal.Surface2)
	p.hLine(dc, tabbar.Left, tabbar.Top, tabbar.Right-tabbar.Left, pal.Border)
	labels := [3]string{"对象", "收藏", "历史"}
	for i := 0; i < 3; i++ {
		r := d.v4TabRect(rect, i)
		active := e.tab == i
		fill, border, fg := pal.Surface, pal.BorderStrong, pal.Text2
		if active {
			fill, border, fg = pal.AccentSoft, blendColor(pal.AccentSoft, pal.Accent, 0.35), pal.Accent
		}
		aaFillRoundRect(dc, p, r, d.px(7), fill)
		aaStrokeRoundRect(dc, p, r, d.px(7), border, 1)
		iconR := box(r.Left+d.px(10), r.Top+(r.Bottom-r.Top-d.px(13))/2, d.px(13), d.px(13))
		switch i {
		case 0:
			v4DatabaseIcon(dc, iconR, fg)
		case 1:
			v4StarIcon(dc, iconR, fg, false)
		case 2:
			v4ClockIcon(dc, iconR, fg)
		}
		d.v4TextLeft(dc, box(iconR.Right+d.px(6), r.Top, r.Right-iconR.Right-d.px(6), r.Bottom-r.Top), p.status, fg, labels[i])
		d.hits.addFocus(r, act("explorer-tab", labels[i], s.id), labels[i])
	}
}

// v4PaintFilterBar 绘制收藏/历史子筛选：胶囊状态、当前库开关与清空。
func (d *nativeWindow) v4PaintFilterBar(dc uintptr, r wapi.RECT, s *session, pal v4Palette) {
	p, px := d.painter, d.px
	e := &s.explorer
	p.fillRect(dc, r, pal.Surface)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, pal.Border)
	chip := func(x int32, label string, active bool, a action, tip string) int32 {
		w := textWidth(dc, p.status, label) + px(18)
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
		return cr.Right + px(6)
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
	clearW := textWidth(dc, p.status, "清空") + px(16)
	clearR := box(r.Right-px(2)-clearW, r.Top+px(6), clearW, px(22))
	scopeW := textWidth(dc, p.status, "仅当前库") + px(20)
	scopeR := box(clearR.Left-px(6)-scopeW, r.Top+px(6), scopeW, px(22))
	if scopeR.Left > x {
		if e.histSameDB {
			aaFillRoundRect(dc, p, scopeR, px(11), pal.AccentSoft)
			aaStrokeRoundRect(dc, p, scopeR, px(11), blendColor(pal.AccentSoft, pal.Accent, 0.45), 1)
			p.textCenter(dc, scopeR, p.status, pal.Accent, "仅当前库")
		} else {
			if d.hoverIn(scopeR) {
				aaFillRoundRect(dc, p, scopeR, px(11), pal.Surface3)
			}
			p.textCenter(dc, scopeR, p.status, pal.Text3, "仅当前库")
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

// v4PaintRow 绘制单行并注册命中。
func (d *nativeWindow) v4PaintRow(dc uintptr, content wapi.RECT, row v4Row, s *session, pal v4Palette) {
	p := d.painter
	px := d.px
	left := d.v4RowIndent(content, row.depth)
	rowR := box(left, row.y, content.Right-left, row.h)
	hover := d.hoverIn(rowR)

	switch row.kind {
	case v4RowSection:
		lbl := box(content.Left+px(4), row.y, content.Right-content.Left-px(8), row.h)
		p.textLeft(dc, lbl, p.tableHead, pal.Text3, row.label)
		if row.hasCount {
			v4CountPill(d, dc, rowR, row.count, pal)
		}
		return
	case v4RowHint:
		p.textLeft(dc, box(content.Left+px(8), row.y, content.Right-content.Left-px(16), row.h), p.status, pal.Text3, row.label)
		return
	case v4RowFav, v4RowHist:
		fill := pal.Surface
		if hover {
			fill = pal.Surface3
		}
		aaFillRoundRect(dc, p, rowR, px(6), fill)
		iconR := box(rowR.Left+px(8), row.y+(row.h-px(13))/2, px(13), px(13))
		if row.kind == v4RowFav {
			v4StarIcon(dc, iconR, pal.Orange, true)
		} else {
			v4ClockIcon(dc, iconR, pal.Text3)
		}
		textR := box(iconR.Right+px(8), row.y, rowR.Right-iconR.Right-px(90), row.h)
		p.textLeft(dc, textR, p.status, pal.Text2, row.label)
		if row.sub != "" {
			pillW := textWidth(dc, p.status, row.sub) + px(10)
			pill := box(rowR.Right-px(8)-pillW, row.y+(row.h-px(17))/2, pillW, px(17))
			aaFillRoundRect(dc, p, pill, px(4), pal.Surface3)
			p.textCenter(dc, pill, p.status, pal.Text3, row.sub)
		}
		kind := "explorer-fav"
		if row.kind == v4RowHist {
			kind = "explorer-hist"
		}
		d.hits.addFocus(rowR, act(kind, favKey(row), s.id), row.label)
		return
	}

	if row.kind == v4RowConn {
		fill := pal.Surface
		if s.explorer.selected == explorerRootID(row.assetID) {
			fill = pal.AccentSoft
		} else if hover {
			fill = pal.Surface3
		}
		connR := box(content.Left+px(0), row.y, content.Right-content.Left, row.h)
		aaFillRoundRect(dc, p, connR, px(7), fill)
		// 选中态只保留整行柔和背景，不再绘制左侧蓝色竖条。
		chev := box(connR.Left+px(8), connR.Top+(connR.Bottom-connR.Top-px(14))/2, px(14), px(14))
		v4Chevron(dc, chev, row.open, pal.Text3)
		badge := box(chev.Right+px(7), connR.Top+(connR.Bottom-connR.Top-px(18))/2, px(18), px(18))
		v4DriverBadge(d, dc, badge, row.driver)
		nameX := badge.Right + px(7)
		dotR := px(5)
		p.textLeft(dc, box(nameX, connR.Top+px(6), connR.Right-nameX-px(56), px(18)), p.table, pal.Text, row.label)
		if row.health.ok || row.health.bad {
			cx := nameX + min(textWidth(dc, p.table, row.label), connR.Right-nameX-px(64)) + px(5)
			dotColor := pal.Green
			if row.health.bad {
				dotColor = pal.Red
			} else if row.health.ms > 500 {
				dotColor = pal.Orange
			}
			halo := box(cx-dotR, connR.Top+px(12), dotR*2, dotR*2)
			aaCircleFill(dc, halo.Left+dotR, halo.Top+dotR, dotR+px(2), blendColor(fill, dotColor, 0.25))
			aaCircleFill(dc, cx, connR.Top+px(12)+dotR, dotR, dotColor)
		}
		host := row.host
		if row.port != "" {
			host += ":" + row.port
		}
		p.textLeft(dc, box(nameX, connR.Top+px(24), connR.Right-nameX-px(56), px(14)), p.status, pal.Text3, host)
		latency := "—"
		if row.health.ms > 0 {
			latency = fmt.Sprintf("%dms", row.health.ms)
		}
		pillW := textWidth(dc, p.status, latency) + px(10)
		pill := box(connR.Right-px(8)-pillW, connR.Top+(connR.Bottom-connR.Top-px(17))/2, pillW, px(17))
		aaFillRoundRect(dc, p, pill, px(4), pal.Surface3)
		latColor := pal.Text3
		if s.explorer.selected == explorerRootID(row.assetID) {
			latColor = pal.Accent
		}
		p.textCenter(dc, pill, p.status, latColor, latency)
		// 行主体：单击仅选中（不展开）；左侧箭头单独负责展开/折叠。
		d.hits.addFocus(connR, act("explorer-select-conn", row.assetID, s.id), row.label)
		// 箭头热区后加入 -> 命中优先级高于行主体；不小于 20×20 逻辑像素。
		arrowH := max32(px(20), min32(connR.Bottom-connR.Top, px(24)))
		arrowW := max32(px(20), px(22))
		d.hits.addFocus(box(connR.Left+px(2), row.y+(row.h-arrowH)/2, arrowW, arrowH),
			act("explorer-toggle-conn", row.assetID, s.id), row.label+" 展开/折叠")
		d.hits.addFocus(box(connR.Right-px(22), connR.Top, px(22), connR.Bottom-connR.Top),
			d.explorerHit(s, "explorer-menu", explorerRootID(row.assetID)), row.label+" 菜单")
		return
	}

	// 目录 / 叶子
	fill := pal.Surface
	selected := row.nodeID != "" && s.explorer.selected == row.nodeID
	if selected {
		fill = pal.AccentSoft
	} else if hover {
		fill = pal.Surface3
	}
	aaFillRoundRect(dc, p, rowR, px(6), fill)
	// 选中态只保留整行柔和背景，不再绘制左侧蓝色竖条。
	x := rowR.Left + px(4)
	var chevR wapi.RECT
	if row.expandable {
		chevR = box(x, row.y+(row.h-px(12))/2, px(12), px(12))
		v4Chevron(dc, chevR, row.open, pal.Text3)
		x = chevR.Right + px(6)
	} else {
		x += px(18)
	}
	iconR := box(x, row.y+(row.h-px(13))/2, px(13), px(13))
	if row.kind == v4RowDir {
		v4FolderIcon(dc, iconR, pal.Text2)
	} else {
		v4ObjectIcon(dc, iconR, row.nodeID, s, pal.Text2)
	}
	x = iconR.Right + px(6)
	// 正常节点统一使用正文色，禁用态才使用 Text3/Disabled，避免整棵树像灰色禁用。
	textColor := pal.Text
	if selected {
		textColor = pal.Accent
	}
	nameR := box(x, row.y, rowR.Right-x-px(8), row.h)
	if hover && row.starred {
		nameR.Right -= px(24)
	} else if hover {
		nameR.Right -= px(24)
	}
	p.textLeft(dc, nameR, p.status, textColor, row.label)

	// 右侧：计数胶囊或行数元数据；Hover 时换成收藏按钮
	if hover {
		star := box(rowR.Right-px(22), row.y+(row.h-px(18))/2, px(18), px(18))
		v4StarIcon(dc, box(star.Left+px(2), star.Top+px(2), px(14), px(14)), pal.Orange, row.starred)
		d.hits.addFocus(star, act("explorer-star", row.nodeID, s.id), "收藏对象")
	} else if row.hasCount {
		v4CountPill(d, dc, rowR, row.count, pal)
	} else if row.meta != "" {
		p.textRight(dc, box(rowR.Left, row.y, rowR.Right-rowR.Left-px(8), row.h), p.status, pal.Text3, row.meta)
	}

	if row.nodeID != "" {
		// 行主体：单击仅选中 + 上下文/Inspector，不展开、不发远程请求。
		bodyAction := d.explorerHit(s, "explorer-node", row.nodeID)
		d.hits.addFocus(rowR, bodyAction, row.label)
		if row.expandable {
			// 热区跟随箭头中心（含层级缩进），≥20×20。
			d.hits.addFocus(v4ArrowHitRect(chevR, px(20)),
				d.explorerHit(s, "explorer-toggle", row.nodeID), row.label+" 展开/折叠")
		}
		d.hits.addFocus(box(rowR.Right-px(22), row.y, px(22), row.h), d.explorerHit(s, "explorer-menu", row.nodeID), row.label+" 菜单")
	}
}

func v4ConnAction(assetID string) action {
	return act("explorer-select-conn", assetID, 0)
}

// v4CountPill 在行右侧绘制数量胶囊（无数量时不绘制）。
func v4CountPill(d *nativeWindow, dc uintptr, row wapi.RECT, count int64, pal v4Palette) {
	if count < 0 {
		return
	}
	p, px := d.painter, d.px
	text := formatCount(count)
	w := textWidth(dc, p.status, text) + px(10)
	pill := box(row.Right-px(8)-w, row.Top+(row.Bottom-row.Top-px(17))/2, w, px(17))
	aaFillRoundRect(dc, p, pill, px(8), pal.Surface4)
	p.textCenter(dc, pill, p.status, pal.Text3, text)
}

// v4DriverBadge 绘制驱动徽章（渐变近似：底色 + 顶部高光）。
func v4DriverBadge(d *nativeWindow, dc uintptr, r wapi.RECT, driver string) {
	p := d.painter
	label, from, to := v4DriverStyle(driver)
	aaFillRoundRect(dc, p, r, d.px(5), from)
	aaFillRoundRect(dc, p, box(r.Left, r.Top, r.Right-r.Left, (r.Bottom-r.Top)*2/3), d.px(5), to)
	p.textCenter(dc, r, p.badge, rgb(0xFF, 0xFF, 0xFF), label)
}

func v4DriverStyle(driver string) (label string, from, to uint32) {
	lower := strings.ToLower(driver)
	switch {
	case strings.Contains(lower, "mysql"):
		return "MY", rgb(0x00, 0x75, 0x8F), rgb(0x00, 0xA3, 0xB9)
	case strings.Contains(lower, "sql server"), strings.Contains(lower, "mssql"):
		return "MS", rgb(0x25, 0x63, 0xEB), rgb(0x3B, 0x82, 0xF6)
	case strings.Contains(lower, "oracle"):
		return "OR", rgb(0xC2, 0x41, 0x0C), rgb(0xF9, 0x73, 0x16)
	case strings.Contains(lower, "redis"):
		return "RD", rgb(0xA9, 0x1D, 0x24), rgb(0xDC, 0x38, 0x2D)
	default:
		return "PG", rgb(0x33, 0x67, 0x91), rgb(0x4A, 0x86, 0xB8)
	}
}

// v4ObjectIcon 按对象类型绘制叶子图标。
func v4ObjectIcon(dc uintptr, r wapi.RECT, nodeID string, s *session, color uint32) {
	var kind browse.ExplorerKind
	if n := s.explorer.nodes[nodeID]; n != nil {
		kind = n.entry.Kind
	}
	switch kind {
	case browse.ExplorerView:
		v4ViewIcon(dc, r, color)
	case browse.ExplorerFunction:
		v4FunctionIcon(dc, r, color)
	case browse.ExplorerProcedure:
		v4ProcedureIcon(dc, r, color)
	case browse.ExplorerTrigger:
		v4TriggerIcon(dc, r, color)
	case browse.ExplorerDatabase, browse.ExplorerSchema:
		v4DatabaseIcon(dc, r, color)
	case browse.ExplorerColumn:
		aaLine(dc, r.Left, r.Top+r.Bottom/2, r.Right, r.Top+r.Bottom/2, color, 1.2)
		aaLine(dc, r.Left, r.Top+r.Bottom/2, r.Left+r.Bottom/2, r.Top, color, 1.2)
	default:
		v4TableIcon(dc, r, color)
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

// blendColor 按比例混合两色（用于状态灯光晕与选中边框）。
func blendColor(a, b uint32, t float64) uint32 {
	ar, ag, ab := float64(a>>16&0xFF), float64(a>>8&0xFF), float64(a&0xFF)
	br, bg, bb := float64(b>>16&0xFF), float64(b>>8&0xFF), float64(b&0xFF)
	return rgb(uint32(ar+(br-ar)*t), uint32(ag+(bg-ag)*t), uint32(ab+(bb-ab)*t))
}

// insertExplorerHistory 把历史 SQL 插入当前编辑器光标处（单步撤销）。
func (d *nativeWindow) insertExplorerHistory(sql string) {
	pane, ok := d.panes[d.sessionID()]
	if !ok || pane == nil || sql == "" {
		d.setToast("当前没有可用的 SQL 编辑器")
		return
	}
	_, caret := pane.SelectionEndpoints()
	text := sql
	if !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	pane.UndoGroup(func() { pane.ReplaceRange(caret, caret, text) })
	pane.Focus()
	d.invalidate()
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

// explorerHealthOf 返回连接健康状态（未测速时为零值）。
func (d *nativeWindow) explorerHealthOf(s *session, assetID string) explorerHealth {
	if s == nil || s.explorer.status == nil {
		return explorerHealth{}
	}
	return s.explorer.status[assetID]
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
		d.newExplorerQuery(it.ConnID, it.Database, it.ObjectName, "")
		return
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
	switch a.kind {
	case "explorer-hist", "explorer-hist-insert":
		idx, err := strconv.Atoi(a.a)
		if err != nil || idx < 0 || idx >= len(s.explorer.hist) {
			return true
		}
		if a.kind == "explorer-hist-insert" {
			if d.explorerOpenThrottled(a.kind + ":" + a.a) {
				return true
			}
			if d.app.currentSession() == s {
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
	d.newExplorerQuery(firstNonEmpty(h.connID, s.assetID), firstNonEmpty(h.database, s.queryDatabase), "历史 SQL", h.sql)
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
