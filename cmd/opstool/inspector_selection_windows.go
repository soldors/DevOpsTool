package main

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core"
	"opstool/internal/core/browse"
)

type inspectorSelection struct {
	owner               *session
	nodeID              string
	result              bool
	scroll, scrollLimit int32
}

func (d *nativeWindow) clearInspectorSelection() {
	d.inspectorSelection = inspectorSelection{}
	d.inspectorExtra = nil
	d.deps.Active = false
}

func (d *nativeWindow) followInspectorNode(s *session, n *explorerNode) {
	if !d.app.inspector || s == nil || n == nil || n.id == explorerSearchID {
		return
	}
	if current := d.inspectorSelection; current.owner != s || current.nodeID != n.id {
		d.clearInspectorSelection()
		d.inspectorSelection.owner, d.inspectorSelection.nodeID = s, n.id
		s.explorer.openPreview = ""
	}
	if explorerIsRelation(n) && !inspectorHasRelation(s, n) {
		d.inspectExplorerRelation(s, n, false)
	}
	d.invalidate()
}

func (d *nativeWindow) visibleExplorerSession() *session {
	if s := d.app.currentSession(); s != nil {
		return s
	}
	return d.emptyExplorer
}

func (d *nativeWindow) inspectedTreeNode() (*session, *explorerNode) {
	s := d.visibleExplorerSession()
	if s == nil || s != d.inspectorSelection.owner {
		return nil, nil
	}
	return s, s.explorer.nodes[d.inspectorSelection.nodeID]
}

func (d *nativeWindow) followInspectorResult() {
	if d.app.inspector && !d.inspectorSelection.result {
		d.clearInspectorSelection()
		d.inspectorSelection.result = true
	}
}

func (d *nativeWindow) toggleInspector() {
	if d.app.inspector {
		d.closeInspector()
		return
	}
	d.app.inspector = true
	if _, n := d.inspectedTreeNode(); d.app.module == moduleSQL && n == nil && !d.inspectorSelection.result {
		s := d.visibleExplorerSession()
		if d.gridFocused && selectedResultRow(d.app.currentSession()).snapshot != nil {
			d.followInspectorResult()
		} else if s != nil {
			d.followInspectorNode(s, s.explorer.nodes[s.explorer.selected])
		}
	}
	d.relayout()
	d.invalidate()
}

func inspectorNodeKind(n *explorerNode) string {
	switch {
	case n.id == explorerRootID(n.asset):
		return "连接"
	case n.entry.Kind == "":
		return "对象分类"
	case n.entry.RelationKind == browse.ObjectMaterializedView:
		return "物化视图"
	case n.entry.RelationKind == browse.ObjectPartitionedTable:
		return "分区表"
	case n.entry.RelationKind == browse.ObjectForeignTable:
		return "外部表"
	default:
		return firstNonEmpty(explorerKindLabel(n.entry.Kind), "对象")
	}
}

type inspectorLine struct {
	label, value    string
	action          action
	heading, inline bool
}

type inspectorContent struct {
	name, subtitle string
	lines          []inspectorLine
}

func (c *inspectorContent) section(name string) {
	c.lines = append(c.lines, inspectorLine{label: name, heading: true})
}

func (c *inspectorContent) field(label, value string) {
	if value != "" {
		c.lines = append(c.lines, inspectorLine{label: label, value: value, inline: true})
	}
}

func (c *inspectorContent) longField(label, value string) {
	if value != "" {
		c.lines = append(c.lines, inspectorLine{label: label, value: value})
	}
}

func (c *inspectorContent) button(label string, a action) {
	c.lines = append(c.lines, inspectorLine{label: label, action: a})
}

func (d *nativeWindow) inspectorObjectContent(s *session, n *explorerNode) inspectorContent {
	e := n.entry
	content := inspectorContent{name: firstNonEmpty(e.Name, n.label, n.asset), subtitle: inspectorNodeKind(n)}
	id := d.nodeAssetID(s, n)
	conn := d.app.assetFor(id)
	if n.id == explorerRootID(n.asset) {
		content.section("连接配置")
		if conn == nil {
			content.field("状态", "连接已移除")
			return content
		}
		content.name = conn.name
		content.subtitle = driverLabel(conn.driver) + " · " + conn.env.label()
		content.field("服务器", (connRecord{Host: conn.host, Port: conn.port}).HostPort())
		content.field("默认数据库", firstNonEmpty(conn.db, "由驱动决定"))
		content.field("访问权限", condStr(conn.readOnly, "只读", "读写"))
		if d.live != nil && d.live.assets != nil {
			if record, ok := d.live.assets.Get(core.AssetID(id)); ok {
				content.field("TLS 模式", firstNonEmpty(record.TLSMode, "驱动默认"))
			}
		}
		status := "尚未检测"
		if h, ok := s.explorer.status[id]; ok && (h.identity == "" || h.identity == d.connectionIdentity(id)) {
			switch {
			case h.ok && !h.bad:
				status = "在线"
				if h.ms > 0 {
					content.field("最近延迟", fmt.Sprintf("%d ms", h.ms))
				}
			case h.bad:
				status = "连接失败"
			}
		}
		content.field("最近连接状态", status)
		if n.loaded {
			content.field("可见数据库", fmt.Sprint(max(n.total, int64(len(n.children)))))
		}
		content.button("在默认库新建查询", action{kind: "inspector-object", a: n.id, b: "query-default", n: s.id})
		return content
	}

	content.section("对象属性")
	if conn != nil {
		content.field("连接", conn.name)
		content.field("访问权限", condStr(conn.readOnly, "只读", "读写"))
	}
	content.field("数据库", firstNonEmpty(e.Database, n.request.Parent.Database))
	content.field("Schema", firstNonEmpty(e.Schema, n.request.Parent.Schema))
	if e.Kind != "" {
		content.longField("限定名", d.explorerQualifiedFor(id, e))
	}
	if e.Parent != "" {
		content.field("所属对象", strings.TrimPrefix(e.ParentSchema+"."+e.Parent, "."))
	}
	if e.Ordinal != 0 {
		content.field("顺序", strconv.FormatUint(uint64(e.Ordinal), 10))
	}
	content.longField("参数签名", e.Signature)
	content.field("状态", e.TriggerStatus)
	content.longField("目录信息", e.Detail)
	content.longField("备注", e.Comment)
	if n.loaded {
		content.field("已加载子项", fmt.Sprint(len(n.children)))
		if n.more && n.total > int64(len(n.children)) {
			content.field("目录总数", fmt.Sprint(n.total))
		}
	} else if n.load != "" {
		content.field("目录状态", "正在读取…")
	}
	content.longField("目录提示", n.message)

	switch {
	case explorerIsRelation(n):
		content.button("新建只读预览草稿", action{kind: "inspector-object", a: n.id, b: "preview", n: s.id})
		if d.hasSQLExplorer() && s == d.app.currentSession() {
			content.button("查看结构 SQL", action{kind: "inspector-object", a: n.id, b: "source", n: s.id})
		}
		d.inspectorAddColumns(&content, s, n)
		d.inspectorAddRelated(&content, s, n)
	case e.Kind == browse.ExplorerDatabase || e.Kind == browse.ExplorerSchema:
		content.button("在此数据库新建查询", action{kind: "inspector-object", a: n.id, b: "query", n: s.id})
	case d.hasSQLExplorer() && s == d.app.currentSession() && (e.Kind == browse.ExplorerFunction || e.Kind == browse.ExplorerProcedure || e.Kind == browse.ExplorerTrigger):
		content.button("查看定义", action{kind: "inspector-object", a: n.id, b: "source", n: s.id})
	}
	return content
}

func inspectorHasRelation(s *session, n *explorerNode) bool {
	req := s.catalog.req
	return s.explorer.inspected == n.id && s.objectAsset == n.asset &&
		req.Database == n.entry.Database && req.Schema == n.entry.Schema && req.Relation == n.entry.Name
}

func (d *nativeWindow) inspectorAddColumns(content *inspectorContent, s *session, n *explorerNode) {
	content.section("字段")
	if !inspectorHasRelation(s, n) {
		content.field("字段状态", "尚未读取")
		return
	}
	if s.catalog.columnID != "" {
		content.field("字段状态", "正在读取…")
		return
	}
	if len(s.catalog.columns) == 0 {
		content.field("字段状态", firstNonEmpty(s.catalog.columnMessage, "目录未返回字段"))
		return
	}
	if total := s.catalog.columnTotal; total > int64(len(s.catalog.columns)) {
		// 计数必须以真实渲染的字段列表为准（inspectorLoadedFieldCount），
		// 绝不读子分类目录长度，保证与下方字段条数 100% 一致。
		content.field("已加载字段", fmt.Sprintf("%d / %d", inspectorLoadedFieldCount(s), total))
	}
	if s.catalog.columnTotal <= int64(len(s.catalog.columns)) {
		content.field("字段数", strconv.Itoa(inspectorLoadedFieldCount(s)))
	}
	for i, col := range s.catalog.columns {
		pos := col.Position
		if pos <= 0 {
			pos = i + 1
		}
		attrs := []string{firstNonEmpty(col.TypeName, "类型未知"), condStr(col.Nullable, "可空", "非空")}
		if i < len(s.catalog.columnDetails) {
			detail := s.catalog.columnDetails[i]
			if detail.Name == col.Name && detail.Generated {
				attrs = append(attrs, "生成列")
			}
		}
		content.longField(fmt.Sprintf("%d. %s", pos, col.Name), strings.Join(attrs, " · "))
		content.longField("默认值", col.Default)
		content.longField("字段备注", col.Comment)
	}
}

func (d *nativeWindow) inspectorAddRelated(c *inspectorContent, s *session, n *explorerNode) {
	for _, id := range n.children {
		group := s.explorer.nodes[id]
		if group == nil || group.request.Kind == "" || group.request.Kind == browse.ExplorerColumn {
			continue
		}
		c.section(group.label)
		for _, entryID := range group.children {
			if entry := s.explorer.nodes[entryID]; entry != nil {
				c.longField(entry.entry.Name, firstNonEmpty(entry.entry.Detail, entry.entry.Comment, "—"))
			}
		}
		switch {
		case group.load != "":
			c.field("状态", "正在读取…")
		case group.loaded && len(group.children) == 0:
			c.field("状态", "目录未返回对象")
		case group.message != "":
			c.longField("目录提示", group.message)
		}
		if d.hasSQLExplorer() && group.load == "" && (!group.loaded || group.more || group.message != "") {
			label := "读取" + group.label
			if group.more {
				label = "加载更多" + group.label
			}
			c.button(label, action{kind: "inspector-object", a: n.id, b: "related:" + id, n: s.id})
		}
	}
}

func (d *nativeWindow) runInspectorObjectAction(a action) {
	s, n := d.inspectedTreeNode()
	if !d.app.inspector || n == nil || n.id != a.a || s.id != a.n {
		return
	}
	id := d.nodeAssetID(s, n)
	conn := d.app.assetFor(id)
	if conn == nil {
		d.setToast("连接已移除")
		return
	}
	switch a.b {
	case "query-default":
		d.newExplorerQuery(id, conn.db, d.nextQueryTabTitle(), "")
	case "query":
		d.newExplorerQuery(id, firstNonEmpty(n.entry.Database, n.entry.Name), d.nextQueryTabTitle(), "")
	case "preview":
		if explorerIsRelation(n) {
			d.newExplorerQuery(id, n.entry.Database, "预览 "+n.entry.Name, explorerDialectSelect(conn, n, v34PreviewLimit))
		}
	case "source":
		if d.hasSQLExplorer() {
			d.explorerCommand(s, n, "source")
		}
	default:
		if id, ok := strings.CutPrefix(a.b, "related:"); ok && d.hasSQLExplorer() {
			group := s.explorer.nodes[id]
			if group != nil && group.parent == n.id && group.load == "" {
				offset := group.nextOffset
				if group.message != "" {
					offset = group.retryOffset
				}
				d.loadExplorer(s, group, offset, "")
			}
		}
	}
}

func (d *nativeWindow) inspectorRecord() resultRowHit {
	s := d.app.currentSession()
	if s == nil || d.deps.Active || len(d.inspectorExtra) != 0 ||
		(!d.inspectorSelection.result && s.object != "") {
		return resultRowHit{}
	}
	return selectedResultRow(s)
}

func inspectorRecordContent(row resultRowHit) inspectorContent {
	c := inspectorContent{
		name:     fmt.Sprintf("记录 %d", row.sourceIndex+1),
		subtitle: fmt.Sprintf("%d 个字段", len(row.snapshot.columns)),
	}
	c.button("复制本行原值", action{kind: "result-copy-row", resultRow: row})
	c.section("字段值")
	for _, col := range row.snapshot.columns {
		value, isNull := cellOriginal(row.snapshot, row.sourceIndex, col.key)
		shown := firstNonEmpty(value, "（空字符串）")
		if isNull {
			shown = nullMarker
		}
		c.lines = append(c.lines, inspectorLine{
			label: col.label, value: shown,
			action: action{kind: "inspector-copy-value", a: col.key, resultRow: row},
		})
	}
	return c
}

func (d *nativeWindow) copyInspectorValue(a action) {
	if !d.app.inspector {
		return
	}
	if a.resultRow.snapshot != nil {
		row := d.inspectorRecord()
		if _, node := d.inspectedTreeNode(); node == nil && row == a.resultRow {
			value, isNull := cellOriginal(row.snapshot, row.sourceIndex, a.a)
			if isNull {
				value = nullMarker
			}
			d.copyWithToast(value, "已复制字段值")
		}
		return
	}
	if s, n := d.inspectedTreeNode(); n != nil && n.id == a.b && s.id == a.n {
		d.copyWithToast(a.a, "已复制属性值")
	}
}

func (d *nativeWindow) scrollInspector(delta int32) {
	v := &d.inspectorSelection
	next := min(v.scrollLimit, max(0, v.scroll+delta))
	if next != v.scroll {
		v.scroll = next
		invalidateRegion(d.hwnd, &d.layout.inspector)
	}
}

func (d *nativeWindow) paintSelectedInspector(dc uintptr, panel wapi.RECT, top int32) bool {
	var content inspectorContent
	s, node := d.inspectedTreeNode()
	if node != nil {
		content = d.inspectorObjectContent(s, node)
	} else if row := d.inspectorRecord(); row.snapshot != nil {
		content = inspectorRecordContent(row)
	} else {
		return false
	}
	p, c, px := d.painter, d.painter.col(), d.px
	x, width := panel.Left+px(14), panel.Right-panel.Left-px(28)
	header := box(x, top, width, px(62))
	p.roundRect(dc, header, px(8), c.Raised)
	p.roundFrame(dc, header, px(8), c.Border, 1)
	p.textLeft(dc, box(x+px(12), top+px(8), width-px(24), px(24)), p.bodyStrong, c.Text, content.name)
	p.textLeft(dc, box(x+px(12), top+px(33), width-px(24), px(20)), p.status, c.Muted, content.subtitle)
	if node != nil {
		if conn := d.app.assetFor(d.nodeAssetID(s, node)); conn != nil && conn.readOnly {
			badge := box(header.Right-px(58), top+px(34), px(46), px(18))
			drawMiniBadge(dc, p, c, badge, "只读", c.Success)
			d.uiaSQL.readOnly = badge
		}
	}

	body := wapi.RECT{Left: x, Top: header.Bottom + px(8), Right: x + width, Bottom: panel.Bottom - px(8)}
	if body.Bottom <= body.Top {
		return true
	}
	height := func(line inspectorLine) int32 {
		if line.heading || line.inline || line.value == "" {
			return px(32)
		}
		return px(46)
	}
	total := int32(0)
	for _, line := range content.lines {
		total += height(line)
	}
	view := &d.inspectorSelection
	view.scrollLimit = max(0, total-(body.Bottom-body.Top))
	view.scroll = min(view.scroll, view.scrollLimit)
	contentRight := body.Right
	if view.scrollLimit > 0 {
		contentRight -= px(10)
	}
	y := body.Top - view.scroll
	saved, _, _ := gdiSaveDC.Call(dc)
	if saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(body.Left), uintptr(body.Top), uintptr(contentRight), uintptr(body.Bottom))
	}
	for _, line := range content.lines {
		h := height(line)
		r := box(x, y, contentRight-x, h)
		y += h
		if r.Bottom <= body.Top {
			continue
		}
		if r.Top >= body.Bottom {
			break
		}
		visible := r
		visible.Top, visible.Bottom = max(r.Top, body.Top), min(r.Bottom, body.Bottom)
		switch {
		case line.heading:
			p.textLeft(dc, r, p.bodyStrong, c.Text, line.label)
		case line.value == "":
			btn := inset(r, 0, px(3))
			drawSecondaryButton(dc, p, c, btn, line.label, true, d.hoverIn(visible))
			d.hits.addFocus(visible, line.action, line.label)
		default:
			a := line.action
			if a.kind == "" && node != nil {
				a = action{kind: "inspector-copy-value", a: line.value, b: node.id, n: s.id}
			}
			if a.kind != "" {
				if d.hoverIn(visible) {
					p.roundRect(dc, r, px(5), c.Hover)
				}
				d.hits.addFocus(visible, a, "复制 "+line.label)
			}
			label := box(r.Left+px(6), r.Top+px(1), r.Right-r.Left-px(12), px(18))
			value := box(label.Left, r.Top+px(19), label.Right-label.Left, px(22))
			if line.inline {
				label.Top, label.Bottom, label.Right = r.Top, r.Bottom, label.Left+px(86)
				value = box(label.Right+px(4), r.Top, r.Right-label.Right-px(10), h)
			}
			p.textLeft(dc, label, p.status, c.Muted, line.label)
			if node != nil && explorerIsRelation(node) && line.label == "限定名" {
				d.uiaSQL.qualified = visible
			}
			text, _, _ := strings.Cut(line.value, "\n")
			p.textLeft(dc, value, p.table, c.Text, text)
			drawCrispHLine(p, dc, r.Left+px(6), r.Bottom-1, r.Right-r.Left-px(12), c.SoftBorder)
		}
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
	if view.scrollLimit > 0 {
		// The track sits outside the text viewport and offers paging as well as wheel scrolling.
		track := box(contentRight, body.Top, px(10), body.Bottom-body.Top)
		off, size := calcSlimThumb(int64(body.Bottom-body.Top), int64(total), int64(view.scroll), int64(track.Bottom-track.Top), int64(px(24)))
		thumb := box(track.Left+px(2), track.Top+int32(off), px(6), int32(size))
		aaFillRoundRect(dc, p, thumb, px(3), c.BorderStrong)
		split := track.Top + int32(off+size/2)
		d.hits.add(box(track.Left, track.Top, track.Right-track.Left, split-track.Top), act("inspector-scroll", "", -1), "向上滚动详情")
		d.hits.add(box(track.Left, split, track.Right-track.Left, track.Bottom-split), act("inspector-scroll", "", 1), "向下滚动详情")
	}
	return true
}
