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
	assetTileWidth  = 300
	assetTileHeight = 132
	assetTileGap    = 12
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
	icon     wapi.RECT
	title    wapi.RECT
	status   wapi.RECT
	meta     wapi.RECT
	readOnly wapi.RECT
	address  wapi.RECT
	actions  assetActionLayout
}

type assetActionLayout struct {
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
	iconSize := min(px(IconGridSize), max(px(12), assetRectH(r)/8))
	l.icon = box(r.Left+pad, r.Top+px(13), iconSize, iconSize)

	statusW := px(72)
	if a.kind == moduleAPI {
		statusW = px(88)
	}
	statusW = min(statusW, max(px(40), innerW*55/100))
	statusLeft := r.Right - pad - statusW
	l.status = box(statusLeft, r.Top+px(14), statusW, min(px(18), max(px(12), assetRectH(r)-px(32))))
	titleLeft := l.icon.Right + px(space8)
	titleRight := max(titleLeft, statusLeft-px(space8))
	l.title = box(titleLeft, r.Top+px(10), titleRight-titleLeft, min(px(22), max(px(14), assetRectH(r)-px(20))))

	l.meta = box(r.Left+pad, r.Top+px(38), innerW, px(18))
	if readOnly {
		l.readOnly = box(r.Right-pad-px(52), l.meta.Top, px(52), l.meta.Bottom-l.meta.Top)
		l.meta.Right = max(l.meta.Left, l.readOnly.Left-px(space8))
	}
	l.address = box(r.Left+pad, r.Top+px(62), innerW, px(18))
	l.actions = assetActionRects(r, px)
	if assetRectValid(l.actions.detail) {
		limit := l.actions.detail.Top - px(space4)
		if l.address.Top >= limit {
			l.address = wapi.RECT{}
		} else if l.address.Bottom > limit {
			l.address.Bottom = limit
		}
	}
	return l
}

// assetActionRects 把三个动作靠右排布，文字与命中始终使用同一矩形。
func assetActionRects(r wapi.RECT, px func(int32) int32) assetActionLayout {
	var l assetActionLayout
	if px == nil || !assetRectValid(r) {
		return l
	}
	pad := px(PaneContentPad)
	innerW := assetRectWidth(r) - 2*pad
	if innerW <= 0 {
		return l
	}
	actionH := px(26)
	if maxH := assetRectH(r) - px(space8); maxH < actionH {
		actionH = max(px(16), maxH)
	}
	if actionH <= 0 {
		return l
	}
	top := r.Bottom - px(space8) - actionH
	if top < r.Top {
		top = r.Top
		actionH = max(1, r.Bottom-top)
	}
	gap := px(space8)
	moreW := px(26)
	var detailW, openW int32
	if innerW >= px(180) {
		detailW, openW = px(58), px(80)
	} else {
		gap = px(space4)
		moreW = min(px(26), max(px(18), innerW/7))
		rest := innerW - moreW - 2*gap
		if rest < 2 {
			gap = px(2)
			moreW = max(1, innerW/3)
			rest = innerW - moreW - 2*gap
		}
		if rest < 2 {
			gap = 0
			moreW = max(1, innerW*2/5)
			rest = max(1, innerW-moreW)
		}
		detailW = rest * 42 / 100
		if detailW >= rest {
			detailW = max(1, rest-1)
		}
		openW = rest - detailW
	}
	if detailW < 1 {
		detailW = 1
	}
	if openW < 1 {
		openW = 1
	}
	right := r.Right - pad
	l.more = box(right-moreW, top, moreW, actionH)
	l.open = box(l.more.Left-gap-openW, top, openW, actionH)
	l.detail = box(l.open.Left-gap-detailW, top, detailW, actionH)
	return l
}

func (d *nativeWindow) paintAssetTile(dc uintptr, cardR wapi.RECT, a asset) {
	if !assetRectValid(cardR) {
		return
	}
	p, c, px := d.painter, d.painter.col(), d.px
	sel := d.app.assetSelection == a.id
	hover := d.hoverIn(cardR)
	l := assetCardLayoutFor(cardR, a, a.readOnly, px)

	bg, border := c.Panel, c.Border
	switch {
	case sel:
		bg, border = c.Selected, c.Accent
	case hover:
		bg = c.Hover
	}
	p.roundRect(dc, cardR, px(radiusPanel), bg)
	p.roundFrame(dc, cardR, px(radiusPanel), border, 1)
	drawModuleGlyph(dc, p, l.icon, a.kind, condU32(sel, c.Accent, c.Muted))

	if assetRectValid(l.title) {
		p.textLeft(dc, l.title, p.bodyStrong, c.Text, a.name)
	}
	if assetRectValid(l.status) {
		label, tone := assetStatusFor(a, d.assetConnected(a))
		statusInk := c.Muted
		switch tone {
		case assetStatusSuccess:
			statusInk = c.Success
		case assetStatusAccent:
			statusInk = c.Accent
		}
		drawMiniBadge(dc, p, c, l.status, label, statusInk)
	}
	if assetRectValid(l.meta) {
		p.textLeft(dc, l.meta, p.status, c.Muted, assetCardMeta(a))
	}
	if a.readOnly && assetRectValid(l.readOnly) {
		drawMiniBadge(dc, p, c, l.readOnly, "只读", c.Success)
	}
	if addr := assetAddressText(a); addr != "" && assetRectValid(l.address) {
		p.textLeft(dc, l.address, p.code, c.Text, addr)
	}

	d.paintAssetActions(dc, a, l.actions, sel || hover)
}

func (d *nativeWindow) paintAssetActions(dc uintptr, a asset, buttons assetActionLayout, highlight bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	detailLabel := "详情"
	if d.live != nil {
		detailLabel = "编辑"
	}
	openLabel := "打开查询"
	if a.kind != moduleSQL {
		openLabel = "打开"
	}
	if assetRectValid(buttons.detail) {
		d.toolbarAction(dc, buttons.detail, detailLabel, true, d.hoverIn(buttons.detail))
		d.hits.addFocus(buttons.detail, act2("asset-detail", a.id, ""), detailLabel)
	}
	if assetRectValid(buttons.open) {
		d.toolbarAction(dc, buttons.open, openLabel, true, d.hoverIn(buttons.open))
		d.hits.addFocus(buttons.open, act2("asset-open", a.id, ""), openLabel)
	}
	if assetRectValid(buttons.more) {
		if highlight || d.hoverIn(buttons.more) {
			p.roundRect(dc, buttons.more, px(radiusControl), c.Hover)
		}
		drawAssetMoreGlyph(dc, p, buttons.more, c.Muted, px)
		d.hits.add(buttons.more, act2("asset-more", a.id, ""), a.name+" 更多")
	}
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
	if a.readOnly {
		add("权限", "只读")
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
	if a.readOnly {
		l.readOnly = box(r.Right-pad-px(52), metaTop, px(52), px(18))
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
	if a.readOnly && assetRectWithin(l.readOnly, r) {
		drawMiniBadge(dc, p, c, l.readOnly, "只读", c.Success)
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
