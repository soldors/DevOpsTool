package main

// 资产页视觉层：左侧分类、右侧卡片和详情抽屉。
//
// 绘制与测试共用同一组纯布局函数。所有尺寸先按 DPI 换算成物理像素，
// 再同时用于绘制、命中和子区域裁剪；业务颜色全部来自当前主题令牌。

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// 网格测量、分页和绘制共享逻辑尺寸。
const (
	assetTileWidth  = 280
	assetTileHeight = 160
	assetTileGap    = 16
)

// ---------- 分类 ----------

type assetCategoryDef struct {
	key   string
	label string
}

// assetCategoryDefs 是左侧固定四分类（顺序即键盘焦点顺序）。
func assetCategoryDefs() []assetCategoryDef {
	return []assetCategoryDef{
		{"all", "全部类型"},
		{"sql", "数据库"},
		{"api", "API 集合"},
		{"ssh", "SSH 主机"},
	}
}

// assetCategoryCounts 按真实资产聚合分类数量；“全部类型”使用总数。
func assetCategoryCounts(assets []asset) map[string]int {
	counts := map[string]int{"all": len(assets), "sql": 0, "api": 0, "ssh": 0}
	for _, a := range assets {
		counts[kindKey(a.kind)]++
	}
	return counts
}

type assetCategoryRow struct {
	key       string
	text      string
	count     int
	row       wapi.RECT
	icon      wapi.RECT
	labelRect wapi.RECT
	countRect wapi.RECT
	accent    wapi.RECT
	selected  bool
}

// assetCategoryLayout 计算分类标题与四行导航的矩形。
//
// 行高、左右留白和计数胶囊与 SQL / SSH 侧栏一致；空间不足时只登记
// 完整落在区域内的行，保证绘制和命中都不越界。
func assetCategoryLayout(r wapi.RECT, selected string, counts map[string]int,
	px func(int32) int32) (title wapi.RECT, rows []assetCategoryRow) {
	if px == nil || !assetRectValid(r) {
		return title, nil
	}
	pad := px(PaneContentPad)
	rowPad := px(SidebarRowPad)
	rowH := px(buttonHeight)
	gap := px(space4)
	headerH := px(24)
	if assetRectH(r) >= headerH {
		title = box(r.Left+pad, r.Top, max(0, assetRectWidth(r)-2*pad), headerH)
	}
	y := r.Top + headerH + gap
	for _, def := range assetCategoryDefs() {
		if assetRectWidth(r)-2*rowPad <= 0 {
			break
		}
		row := box(r.Left+rowPad, y, assetRectWidth(r)-2*rowPad, rowH)
		if row.Bottom > r.Bottom {
			break
		}
		contentW := assetRectWidth(row) - 2*pad
		if contentW <= 0 {
			break
		}
		iconSize := min(px(IconGridSize), max(px(12), rowH-px(space8)))
		countW := min(px(36), max(px(20), contentW/5))
		chipH := min(px(18), rowH-px(space4))
		countRect := box(row.Right-pad-countW, row.Top+(rowH-chipH)/2, countW, chipH)
		icon := box(row.Left+pad, row.Top+(rowH-iconSize)/2, iconSize, iconSize)
		labelLeft := icon.Right + px(space8)
		labelRight := countRect.Left - px(space8)
		if labelRight <= labelLeft {
			labelRight = max(labelLeft, row.Right-pad)
		}
		rows = append(rows, assetCategoryRow{
			key:       def.key,
			text:      def.label,
			count:     counts[def.key],
			row:       row,
			icon:      icon,
			labelRect: box(labelLeft, row.Top, max(0, labelRight-labelLeft), rowH),
			countRect: countRect,
			accent:    box(row.Left, row.Top+px(6), px(3), max(0, rowH-px(12))),
			selected:  def.key == selected,
		})
		y = row.Bottom + gap
	}
	return title, rows
}

func (d *nativeWindow) paintAssetCategories(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	title, rows := assetCategoryLayout(r, d.app.inventory.kind,
		assetCategoryCounts(d.app.assets), px)
	if assetRectValid(title) {
		p.textLeft(dc, title, p.panelTitle, c.Text, "分类")
	}
	for _, row := range rows {
		hover := d.hoverIn(row.row)
		bg, ink, iconInk := c.SidebarSurface, c.Text, c.Muted
		switch {
		case row.selected:
			bg, ink, iconInk = c.Selected, c.AccentText, c.Accent
		case hover:
			bg, ink, iconInk = c.Hover, c.Text, c.Text
		}
		if row.selected || hover {
			p.roundRect(dc, row.row, px(radiusControl), bg)
		}
		if row.selected {
			p.roundRect(dc, row.accent, px(2), c.Accent)
		}
		drawAssetCategoryIcon(dc, p, row.icon, row.key, iconInk)
		labelFont := p.body
		if row.selected {
			labelFont = p.bodyStrong
		}
		p.textLeft(dc, row.labelRect, labelFont, ink, row.text)

		chipBg, chipInk := c.Raised, c.Muted
		if row.selected {
			chipBg, chipInk = c.Accent, c.AccentOnFill
		}
		p.roundRect(dc, row.countRect, px(radiusControl), chipBg)
		p.textCenter(dc, row.countRect, p.status, chipInk, fmt.Sprintf("%d", row.count))
		d.hits.addFocus(row.row, act2("inv-kind-pick", row.key, ""), row.text)
	}
}

func drawAssetCategoryIcon(dc uintptr, p nativePainter, r wapi.RECT, key string, color uint32) {
	if !assetRectValid(r) {
		return
	}
	switch key {
	case "sql":
		drawModuleGlyph(dc, p, r, moduleSQL, color)
	case "api":
		drawModuleGlyph(dc, p, r, moduleAPI, color)
	case "ssh":
		drawModuleGlyph(dc, p, r, moduleSSH, color)
	default:
		drawAssetAllGlyph(dc, p, r, color)
	}
}

// drawAssetAllGlyph 用 2×2 圆角方块表示“全部类型”，与模块图标的 16 网格一致。
func drawAssetAllGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32) {
	side := min(assetRectWidth(r), assetRectH(r))
	if side <= 0 {
		return
	}
	gap := max(1, side/8)
	cell := max(1, (side-gap)/2)
	radius := max(1, side/8)
	p.roundRect(dc, box(r.Left, r.Top, cell, cell), radius, color)
	p.roundRect(dc, box(r.Right-cell, r.Top, cell, cell), radius, color)
	p.roundRect(dc, box(r.Left, r.Bottom-cell, cell, cell), radius, color)
	p.roundRect(dc, box(r.Right-cell, r.Bottom-cell, cell, cell), radius, color)
}

// ---------- 卡片 ----------

type assetStatusTone int

const (
	assetStatusNeutral assetStatusTone = iota
	assetStatusSuccess
	assetStatusAccent
)

type assetCardLayout struct {
	summary, production wapi.RECT
	icon                wapi.RECT
	title               wapi.RECT
	status              wapi.RECT
	meta                wapi.RECT
	readOnly            wapi.RECT
	address             wapi.RECT
	actions             assetActionLayout
}

type assetActionLayout struct {
	test   wapi.RECT
	detail wapi.RECT
	open   wapi.RECT
	more   wapi.RECT
}

// assetStatusFor 返回真实状态文案与语义色阶。API 没有在线态，使用请求摘要。
func assetStatusFor(a asset, connected bool) (string, assetStatusTone) {
	if a.kind == moduleAPI {
		return assetsAPISummary(a), assetStatusAccent
	}
	if connected {
		return "已连接", assetStatusSuccess
	}
	return "未连接", assetStatusNeutral
}

// assetAPIRequestCount 解析聚合资产 host 中的“N 个请求”。
func assetAPIRequestCount(a asset) (int, bool) {
	if a.kind != moduleAPI {
		return 0, false
	}
	host := strings.TrimSpace(a.host)
	const suffix = "个请求"
	if !strings.HasSuffix(host, suffix) {
		return 0, false
	}
	n, err := strconv.Atoi(strings.TrimSpace(strings.TrimSuffix(host, suffix)))
	if err != nil || n < 0 {
		return 0, false
	}
	return n, true
}

// assetKindLabel 是详情页使用的类型标题。
func assetKindLabel(kind module) string {
	switch kind {
	case moduleSQL:
		return "数据库连接"
	case moduleAPI:
		return "API 集合"
	case moduleSSH:
		return "SSH 主机"
	}
	return "资产"
}

// assetTypeText 优先使用资产自身的驱动/认证方式，缺失时回退类型名。
func assetTypeText(a asset) string {
	if s := strings.TrimSpace(a.driver); s != "" {
		return s
	}
	return assetKindLabel(a.kind)
}

// assetCardMeta 是卡片第二行：数据库显示驱动与库名，其余显示类型。
func assetCardMeta(a asset) string {
	driver := assetTypeText(a)
	if a.kind == moduleSQL {
		if db := strings.TrimSpace(a.db); db != "" {
			return driver + " · " + db
		}
	}
	return driver
}

// assetDisplayHost 去掉可能的 userinfo，避免把凭据带进界面。
func assetDisplayHost(host string) string {
	host = strings.TrimSpace(host)
	if i := strings.LastIndex(host, "@"); i >= 0 {
		host = strings.TrimSpace(host[i+1:])
	}
	return host
}

// assetAddressText 生成 host:port 展示串；无端口时不补尾冒号，API 请求数不重复展示。
func assetAddressText(a asset) string {
	if a.kind == moduleAPI && a.baseURL != "" {
		return a.baseURL
	}
	if _, countOnly := assetAPIRequestCount(a); countOnly {
		return ""
	}
	host := assetDisplayHost(a.host)
	if host == "" {
		return ""
	}
	port := strings.TrimSpace(a.port)
	if port == "" {
		return host
	}
	if strings.Contains(host, ":") && !strings.HasPrefix(host, "[") {
		host = "[" + host + "]"
	}
	if a.kind == moduleSSH && a.user != "" && !strings.ContainsAny(a.user, ":@\r\n") {
		host = a.user + "@" + host
	}
	return host + ":" + port
}

// assetCardLayoutFor 计算卡片内所有文字、状态和动作矩形。
func assetCardLayoutFor(r wapi.RECT, a asset, readOnly bool, px func(int32) int32) assetCardLayout {
	var l assetCardLayout
	if px == nil || !assetRectValid(r) {
		return l
	}
	pad := px(PaneContentPad)
	innerW := assetRectWidth(r) - 2*pad
	if innerW <= 0 {
		return l
	}
	x, right := r.Left+pad, r.Right-pad
	l.icon = box(x, r.Top+px(14), px(28), px(28))
	statusW := px(76)
	if a.kind == moduleAPI {
		statusW = px(84)
	}
	l.status = box(right-statusW, r.Top+px(10), statusW, px(21))
	left := l.icon.Right + px(8)
	l.title = box(left, r.Top+px(7), max(1, l.status.Left-left-px(4)), px(22))
	l.meta = box(left, r.Top+px(30), right-left, px(19))
	l.summary = box(x, r.Top+px(84), innerW, px(20))
	y := r.Top + px(54)
	if a.env == envProd && a.kind != moduleAPI {
		l.production = box(right-px(40), y, px(40), px(23))
		right = l.production.Left - px(4)
	}
	if a.kind == moduleSQL || a.kind == moduleAPI && a.methods != "" {
		bw := px(66)
		if a.kind == moduleAPI {
			bw = min(px(118), innerW/2)
		}
		l.readOnly = box(right-bw, y, bw, px(23))
		right = l.readOnly.Left - px(6)
	}
	l.address = box(x, y, max(1, right-x), px(23))
	l.actions = assetActionRects(r, px)
	return l
}

func assetActionRects(r wapi.RECT, px func(int32) int32) assetActionLayout {
	var l assetActionLayout
	if px == nil || !assetRectValid(r) {
		return l
	}
	pad, gap := px(PaneContentPad), px(4)
	w := assetRectWidth(r) - 2*pad
	y, h := r.Bottom-px(36), px(26)
	l.more = box(r.Right-pad-px(24), y, px(24), h)
	ow := min(px(80), w*36/100)
	l.open = box(l.more.Left-gap-ow, y, ow, h)
	ew := min(px(50), w/5)
	l.detail = box(l.open.Left-gap-ew, y, ew, h)
	l.test = box(r.Left+pad, y, min(px(72), l.detail.Left-gap-r.Left-pad), h)
	return l
}

func assetBrand(a asset, c colorToken) (string, uint32) {
	switch a.kind {
	case moduleAPI:
		return "API", c.Accent
	case moduleSSH:
		return "SSH", c.AccentHover
	}
	switch a.driver {
	case "SQL Server":
		return "MS", c.Primary
	case "PostgreSQL":
		return "PG", c.Success
	case "MySQL":
		return "MY", c.AccentPressed
	case "Oracle":
		return "ORA", c.Danger
	}
	return "DB", c.Muted
}

func (d *nativeWindow) paintAssetTile(dc uintptr, r wapi.RECT, a asset) {
	if !assetRectValid(r) {
		return
	}
	p, px := d.painter, d.px
	c := p.col()
	l := assetCardLayoutFor(r, a, a.readOnly, px)
	border, stroke := c.CardBorder, int32(1)
	if d.app.assetSelection == a.id {
		border, stroke = c.Accent, (px(3)+1)/2
	} else if d.hoverIn(r) {
		border = c.CardHoverBorder
	}
	aaFillRoundRect(dc, p, r, px(8), c.CardSurface)
	aaStrokeRoundRect(dc, p, r, px(8), border, stroke)
	if d.app.theme.dark {
		p.hLine(dc, r.Left+px(8), r.Top+1, max(0, r.Right-r.Left-2*px(8)), c.CardTopHighlight)
	}
	p.hLine(dc, r.Left+px(8), r.Bottom-1, max(0, r.Right-r.Left-2*px(8)), c.CardBottomEdge)
	if assetRectValid(l.production) {
		aaFillRoundRect(dc, p, box(r.Left+stroke, r.Top+px(7), px(3), assetRectH(r)-px(14)), px(2), c.Danger)
		drawMiniBadge(dc, p, c, l.production, "生产", c.Danger)
	}
	mark, ink := assetBrand(a, c)
	aaFillRoundRect(dc, p, l.icon, px(6), ink)
	p.textCenter(dc, l.icon, p.badge, c.Panel, mark)
	p.textLeft(dc, l.title, p.bodyStrong, c.Text, a.name)
	meta, summary := assetCardMeta(a), ""
	switch a.kind {
	case moduleSQL:
		summary = "TLS " + orDefault(a.tlsMode, "—")
		if a.user != "" && !strings.ContainsAny(a.user, ":@\r\n") {
			summary = "账号 " + a.user + " · " + summary
		}
		d.paintAssetPermission(dc, l.readOnly, a)
	case moduleSSH:
		auth := "密码认证"
		if strings.Contains(a.driver, "私钥") {
			auth = "私钥认证"
		} else if strings.Contains(a.driver, "代理") {
			auth = "代理认证"
		}
		meta = "SSH 主机 · " + auth
		summary = "直连"
		if a.jump != "" {
			summary = "跳板机 " + a.jump
		}
	case moduleAPI:
		summary = a.methods
		if summary != "" {
			drawMiniBadge(dc, p, c, l.readOnly, strings.Split(summary, " · ")[0], c.Muted)
			if !strings.Contains(summary, " · ") {
				summary = ""
			}
		}
	}
	p.textLeft(dc, l.meta, p.status, c.Muted, meta)
	p.textLeft(dc, l.summary, p.status, c.Muted, summary)
	label, tone := assetStatusFor(a, d.assetConnected(a))
	if a.kind == moduleAPI {
		drawMiniBadge(dc, p, c, l.status, label, c.Accent)
	} else {
		bg, fg := c.Raised, c.Muted
		if tone == assetStatusSuccess {
			bg, fg = c.SuccessBg, c.Success
		}
		// 统一 20px 全圆状态胶囊 + 左侧 5px 语义小圆点。
		h := min(l.status.Bottom-l.status.Top, px(20))
		tw := textWidth(dc, p.status, label)
		w := min(l.status.Right-l.status.Left, max(px(40), px(18)+tw))
		b := box(l.status.Right-w, l.status.Top+(l.status.Bottom-l.status.Top-h)/2, w, h)
		aaFillRoundRect(dc, p, b, h/2, bg)
		dotD := max(4, px(5))
		dotX := b.Left + px(8) + dotD/2
		aaCircleFill(dc, dotX, (b.Top+b.Bottom)/2, max(2, dotD/2)-1, fg)
		p.textLeft(dc, box(dotX+dotD/2+px(5), b.Top, max(0, b.Right-(dotX+dotD/2+px(5))-px(6)), b.Bottom-b.Top), p.status, fg, label)
	}
	if addr := assetAddressText(a); addr != "" {
		b := l.address
		b.Right = min(b.Right, b.Left+textWidth(dc, p.tableMono, addr)+px(34))
		aaFillRoundRect(dc, p, b, px(5), c.EditorGutter)
		if d.hoverIn(b) {
			aaStrokeRoundRect(dc, p, b, px(5), c.Accent, 1)
		}
		d.hits.addFocus(b, act2("asset-copy", a.id, ""), "复制地址")
		icon := box(b.Right-px(17), b.Top+px(6), px(8), px(9))
		aaStrokeRoundRect(dc, p, icon, px(2), c.Muted, 1)
		icon = box(icon.Left+px(3), icon.Top+px(3), px(8), px(9))
		aaFillRoundRect(dc, p, icon, px(2), c.EditorGutter)
		aaStrokeRoundRect(dc, p, icon, px(2), c.Muted, 1)
		b.Left += px(6)
		b.Right -= px(21)
		p.textLeft(dc, b, p.tableMono, c.Text, addr)
	} else if a.kind == moduleAPI {
		hint := "暂无可用地址"
		if count, _ := assetAPIRequestCount(a); count == 0 {
			hint = "暂无请求"
		}
		p.textLeft(dc, l.address, p.status, c.Muted, hint)
	}
	p.hLine(dc, l.summary.Left, l.actions.open.Top-px(8), assetRectWidth(l.summary), c.SoftBorder)
	d.paintAssetActions(dc, a, l.actions, false)
}

func (d *nativeWindow) paintAssetActions(dc uintptr, a asset, b assetActionLayout, _ bool) {
	p, px := d.painter, d.px
	c := p.col()
	if a.kind != moduleAPI {
		label := "测试"
		busy := d.assetTesting(a.id)
		if busy {
			label = "测试中…"
		}
		hover := !busy && d.hoverIn(b.test)
		d.toolbarAction(dc, b.test, label, !busy, hover)
		p.roundFrame(dc, b.test, px(RadiusControl), condU32(hover, c.Accent, c.BorderStrong), 1)
		if !busy {
			d.hits.addFocus(b.test, act2("asset-test", a.id, ""), label)
		}
	}
	edit := "编辑"
	if d.live == nil {
		edit = "详情"
	}
	d.toolbarAction(dc, b.detail, edit, true, d.hoverIn(b.detail))
	d.hits.addFocus(b.detail, act2("asset-detail", a.id, ""), edit)
	label := "打开查询"
	if a.kind == moduleSSH {
		label = "打开终端"
	} else if a.kind == moduleAPI {
		label = "打开集合"
	}
	bg, fg := c.AccentSoft, c.AccentText
	if d.hoverIn(b.open) {
		bg, fg = c.Accent, c.AccentOnFill
	}
	aaFillRoundRect(dc, p, b.open, px(5), bg)
	p.textCenter(dc, b.open, p.body, fg, label)
	d.hits.addFocus(b.open, act2("asset-open", a.id, ""), label)
	if d.hoverIn(b.more) || d.explorerMenu.open && d.app.inventory.menuAsset == a.id {
		aaFillRoundRect(dc, p, b.more, px(5), c.Hover)
	}
	drawAssetMoreGlyph(dc, p, b.more, c.Muted, px)
	d.hits.addFocus(b.more, act2("asset-more", a.id, ""), a.name+" 更多")
}

// drawAssetMoreGlyph 在按钮矩形中心画三个等距圆点。
func drawAssetMoreGlyph(dc uintptr, p nativePainter, r wapi.RECT, color uint32, px func(int32) int32) {
	if !assetRectValid(r) {
		return
	}
	cx, cy := (r.Left+r.Right)/2, (r.Top+r.Bottom)/2
	dot := max(1, px(1))
	spacing := max(dot*2, px(4))
	for i := int32(-1); i <= 1; i++ {
		aaCircleFill(dc, cx+i*spacing, cy, dot, color)
	}
}

// ---------- 详情 ----------

type assetInfoField struct {
	label string
	value string
}

// assetInfoFields 按资产种类返回真实、可展示的字段；请求数只作为 API 状态出现一次。
func assetInfoFields(a asset) []assetInfoField {
	var fields []assetInfoField
	add := func(label, value string) {
		if value = strings.TrimSpace(value); value != "" {
			fields = append(fields, assetInfoField{label: label, value: value})
		}
	}
	kind := assetKindLabel(a.kind)
	typ := assetTypeText(a)
	typeLabel := "类型"
	if a.kind == moduleSQL {
		typeLabel = "驱动"
	}
	if typ != kind {
		add(typeLabel, typ)
	}
	if addr := assetAddressText(a); addr != "" {
		add("地址", addr)
	}
	switch a.kind {
	case moduleSQL:
		add("数据库", a.db)
		add("模式", a.oracleMode)
		add("角色", a.oracleRole)
	case moduleAPI:
		if db := strings.TrimSpace(a.db); db != "" && db != kind && db != typ {
			add("集合", db)
		}
	}
	if a.kind == moduleSQL {
		add("权限", assetPermission(a))
	}
	return fields
}

type assetFieldLayout struct {
	field assetInfoField
	label wapi.RECT
	value wapi.RECT
}

type assetInspectorLayout struct {
	title           wapi.RECT
	close           wapi.RECT
	icon            wapi.RECT
	name            wapi.RECT
	status          wapi.RECT
	kind            wapi.RECT
	readOnly        wapi.RECT
	identityDivider wapi.RECT
	actionsDivider  wapi.RECT
	fields          []assetFieldLayout
	actions         assetActionLayout
}

// assetInspectorLayoutFor 计算详情抽屉的标题、状态、字段与底部动作。
func assetInspectorLayoutFor(r wapi.RECT, a asset, px func(int32) int32) assetInspectorLayout {
	var l assetInspectorLayout
	if px == nil || !assetRectValid(r) {
		return l
	}
	pad := px(PaneContentPad)
	innerW := assetRectWidth(r) - 2*pad
	if innerW <= 0 {
		return l
	}
	closeW, closeH := px(28), px(26)
	l.close = box(r.Right-pad-closeW, r.Top+px(9), closeW, closeH)
	titleRight := max(r.Left+pad, l.close.Left-px(space8))
	l.title = box(r.Left+pad, r.Top, titleRight-(r.Left+pad), min(px(44), assetRectH(r)))

	contentTop := r.Top + px(52)
	statusW := px(72)
	if a.kind == moduleAPI {
		statusW = px(80)
	}
	statusW = min(statusW, max(px(44), innerW/2))
	l.status = box(r.Right-pad-statusW, contentTop, statusW, min(px(18), max(px(12), assetRectH(r)-contentTop+r.Top)))
	iconSize := min(px(IconGridSize), max(px(12), assetRectH(r)/16))
	l.icon = box(r.Left+pad, contentTop+px(3), iconSize, iconSize)
	nameLeft := l.icon.Right + px(space8)
	nameRight := max(nameLeft, l.status.Left-px(space8))
	l.name = box(nameLeft, contentTop, nameRight-nameLeft, px(22))

	metaTop := contentTop + px(27)
	l.kind = box(r.Left+pad, metaTop, innerW, px(18))
	if a.kind == moduleSQL {
		l.readOnly = box(r.Right-pad-px(74), metaTop, px(74), px(18))
		l.kind.Right = max(l.kind.Left, l.readOnly.Left-px(space8))
	}
	dividerY := metaTop + px(18) + px(space8)
	l.identityDivider = box(r.Left+pad, dividerY, innerW, px(1))

	l.actions = assetActionRects(r, px)
	fieldsBottom := r.Bottom - px(space12)
	if assetRectValid(l.actions.detail) {
		l.actionsDivider = box(r.Left+pad, l.actions.detail.Top-px(space8), innerW, px(1))
		fieldsBottom = l.actionsDivider.Top - px(space8)
	}
	y := dividerY + px(space8)
	labelW := px(52)
	rowH := px(25)
	for _, field := range assetInfoFields(a) {
		if y+rowH > fieldsBottom {
			break
		}
		label := box(r.Left+pad, y, labelW, rowH)
		valueLeft := label.Right + px(space8)
		if r.Right-pad <= valueLeft {
			break
		}
		l.fields = append(l.fields, assetFieldLayout{
			field: field,
			label: label,
			value: box(valueLeft, y, r.Right-pad-valueLeft, rowH),
		})
		y += rowH
	}
	return l
}

func (d *nativeWindow) paintAssetInspector(dc uintptr, r wapi.RECT) {
	a := d.app.assetFor(d.app.assetSelection)
	if a == nil || !assetRectValid(r) {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	l := assetInspectorLayoutFor(r, *a, px)
	p.fillRect(dc, r, c.Panel)
	p.vLine(dc, r.Left, r.Top, assetRectH(r), c.Border)

	if assetRectValid(l.title) {
		p.textLeft(dc, l.title, p.panelTitle, c.Text, "资产详情")
	}
	if assetRectValid(l.close) {
		if d.hoverIn(l.close) {
			p.roundRect(dc, l.close, px(radiusControl), c.Hover)
		}
		drawCaptionIcon(dc, p, centeredSquare(l.close, px(16)), "close", c.Muted, false)
		d.hits.addFocus(l.close, act("asset-detail-close", "", 0), "关闭资产详情")
	}
	if r.Top+px(44) < r.Bottom {
		p.hLine(dc, r.Left, r.Top+px(44), assetRectWidth(r), c.Border)
	}

	if assetRectWithin(l.icon, r) {
		drawModuleGlyph(dc, p, l.icon, a.kind, c.Accent)
	}
	if assetRectWithin(l.name, r) {
		p.textLeft(dc, l.name, p.bodyStrong, c.Text, a.name)
	}
	if assetRectWithin(l.status, r) {
		label, tone := assetStatusFor(*a, d.assetConnected(*a))
		statusInk := c.Muted
		switch tone {
		case assetStatusSuccess:
			statusInk = c.Success
		case assetStatusAccent:
			statusInk = c.Accent
		}
		drawMiniBadge(dc, p, c, l.status, label, statusInk)
	}
	if assetRectWithin(l.kind, r) {
		p.textLeft(dc, l.kind, p.status, c.Muted, assetKindLabel(a.kind))
	}
	if a.kind == moduleSQL && assetRectWithin(l.readOnly, r) {
		d.paintAssetPermission(dc, l.readOnly, *a)
	}
	if assetRectValid(l.identityDivider) {
		p.hLine(dc, l.identityDivider.Left, l.identityDivider.Top,
			assetRectWidth(l.identityDivider), c.SoftBorder)
	}
	for _, field := range l.fields {
		p.textLeft(dc, field.label, p.table, c.Muted, field.field.label)
		p.textLeft(dc, field.value, p.body, c.Text, field.field.value)
	}

	if assetRectValid(l.actionsDivider) {
		p.hLine(dc, l.actionsDivider.Left, l.actionsDivider.Top,
			assetRectWidth(l.actionsDivider), c.SoftBorder)
	}
	d.paintAssetActions(dc, *a, l.actions, false)
}

// ---------- 小工具 ----------

func assetRectValid(r wapi.RECT) bool {
	return r.Right > r.Left && r.Bottom > r.Top
}

func assetRectWidth(r wapi.RECT) int32 { return r.Right - r.Left }

func assetRectH(r wapi.RECT) int32 { return r.Bottom - r.Top }

func assetRectWithin(child, parent wapi.RECT) bool {
	return assetRectValid(child) && child.Left >= parent.Left && child.Top >= parent.Top &&
		child.Right <= parent.Right && child.Bottom <= parent.Bottom
}

func (d *nativeWindow) paintAssetPermission(dc uintptr, r wapi.RECT, a asset) {
	p := d.painter
	c := p.col()
	label := assetPermission(a)
	fg, bg := c.Warning, c.WarningBg
	if label == "只读" {
		fg, bg = c.Success, c.SuccessBg
	} else if label == "直接可写" {
		fg, bg = c.Danger, c.DangerBg
	}
	radius := (r.Bottom - r.Top) / 2
	aaFillRoundRect(dc, p, r, radius, bg)
	if label != "只读" {
		p.roundFrame(dc, r, radius, blendColor(bg, fg, 0.35), 1)
	}
	p.textCenter(dc, r, p.status, fg, label)
}
