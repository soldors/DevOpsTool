package main

// D27–D38 · API 调试工作区（原型三分栏）：左侧集合树、中间请求编辑（方法/地址/
// 发送/参数-请求头-请求体）、右侧响应（状态/耗时/正文-响应头分页）。
//
// 视图状态全部在 apiState；发送边界见 api_live_windows.go（-live 用 apicfg/httpsvc，
// Demo 用 mockService）。此文件只负责绘制与登记命中动作。

import (
	"fmt"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
)

// apiLayout 计算 API 页双卡矩形（与 SQL 模块一致）：
//
//	side = 左侧「API 集合」卡片；work = 右侧统一工作区卡片；
//	resp = 工作区内右侧响应分栏（请求分栏由 apiPaneRects 取得）。
func (d *nativeWindow) apiLayout(r wapi.RECT) (ctx wapi.RECT, side, work, resp wapi.RECT) {
	ctx = wapi.RECT{}
	side, work = d.apiFrameRects(r)
	_, _, resp = d.apiPanesFromWork(work)
	return
}

func (d *nativeWindow) paintAPI(dc uintptr, r wapi.RECT) {
	// 直接调用 paintAPI（不经外壳）时，用上一帧完整命中区先固定绘制期焦点动作。
	if d.paintFocusAction.kind == "" {
		d.paintFocusAction = d.apiEditTarget().field
		defer func() { d.paintFocusAction = action{} }()
	}
	p, pal := d.painter, d.ws()
	api := &d.app.api
	d.apiPruneTabs()
	_, side, work, _ := d.apiLayout(r)
	d.idePaneFill(dc, work, pal, false)
	if !blockedRect(side) {
		d.paintAPISidebar(dc, side)
	} else {
		api.sidebarSearchRect = wapi.RECT{}
	}

	if api.showAPIWelcome() {
		d.paintAPIEmpty(dc, work)
	} else {
		// 标签、地址及下方左右分栏共用工作区。
		row1, row2, _ := d.apiWorkRows(work)
		d.paintAPIRequestTabs(dc, row1)
		d.paintAPIAddressBar(dc, row2)
		p.hLine(dc, work.Left, row2.Bottom, work.Right-work.Left, pal.Border)
		reqPane, split, respPane := d.apiPanesFromWork(work)
		hit := d.ideDividerHitRect(split.Left, split.Top, split.Bottom, true)
		d.hits.addFocus(hit, act("api-splitter", "", 0), "拖动调整请求/响应比例")
		d.paintAPIRequest(dc, reqPane)
		d.paintAPIResponse(dc, respPane)
		d.paintIDEDivider(dc, split.Left, split.Top, split.Bottom, true, api.apiSplitDrag || d.hoverIn(hit))
	}

	// 全选高亮已下沉到各输入框文字下方绘制，不再叠加无效底线。
	if api.detailsOpen && !api.authModal {
		d.paintAPIDetails(dc, d.apiDetailsRect(r))
	}
	// 侧栏与主工作区之间的 1px 发丝线 + 隐形拖拽热区（收起后不登记）。
	if !blockedRect(side) {
		sash := d.ideDividerHitRect(side.Right, side.Top, side.Bottom, true)
		d.paintIDEDivider(dc, side.Right, side.Top, side.Bottom, true, d.explorerDragging || d.hoverIn(sash))
		d.hits.add(sash, act("api-sidebar-resize", "", 0), "拖动调整 API 集合侧栏宽度")
	}
	// 同步侧栏筛选框的原生 EDIT（位置/显隐/占位词）。
	d.syncSidebarFilterEdits()
}

func (d *nativeWindow) paintAPIEmpty(dc uintptr, work wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	a := &d.app.api
	cx := (work.Left + work.Right) / 2
	width := min(px(280), work.Right-work.Left-px(24))
	if width <= 0 {
		return
	}
	left := cx - width/2
	height := work.Bottom - work.Top
	history := a.historyEntries()
	recent := min(4, len(history), int(max(0, height-px(350))/px(30)))
	total := px(232) + int32(recent)*px(30)
	y := max(work.Top+px(12), (work.Top+work.Bottom-total)/2)
	c := d.painter.col()
	icon := box(cx-px(22), y, px(44), px(44))
	aaFillRoundRect(dc, p, icon, px(22), blendColor(c.CardSurface, c.AccentSoft, 0.62))
	aaStrokeRoundRect(dc, p, icon, px(22), blendColor(c.CardBorder, c.Accent, 0.16), HairlineWidth)
	p.textCenter(dc, icon, p.font(FontPanelTitle), pal.Accent, "API")
	y = icon.Bottom + px(12)
	p.textCenter(dc, box(left, y, width, px(22)), p.font(FontEmptyTitle), pal.Text, "没有打开的 API 请求")
	y += px(26)
	p.textCenter(dc, box(left, y, width, px(20)), p.font(FontSub), pal.Text2, "从集合选择请求，或直接创建新请求")
	y += px(32)
	button := box(cx-px(58), y, px(116), px(34))
	aaFillRoundRect(dc, p, button, px(RadiusControl), pal.Accent)
	p.textCenter(dc, button, p.font(FontBodyBold), pal.AccentOnFill, apiNewRequestLabel)
	a.newAnchor = button
	d.hits.addFocus(button, act("api-new-menu", "", 0), apiNewRequestLabel)
	y = button.Bottom + px(8)
	if env := a.activeEnvironment(); env != nil {
		d.paintEmptyTargetPill(dc, cx, y, width, "当前环境 · "+env.name, pal.Green)
		y += px(28)
	}
	if height >= px(310) {
		y = d.paintEmptyShortcutRows(dc, left, y, width, [][2]string{{"打开历史请求", "双击"}})
	}
	if recent > 0 {
		y += px(12)
		p.textLeft(dc, box(left, y, width, px(20)), p.font(FontSub), pal.Text2, "最近请求")
		for i, item := range history[:recent] {
			row := box(left, y+px(20)+int32(i)*px(30), width, px(30))
			if d.hoverIn(row) {
				aaFillRoundRect(dc, p, row, px(RadiusControl), pal.Surface2)
			}
			p.textLeft(dc, inset(row, px(6), 0), p.font(FontBody), pal.Text, item.label)
			d.hits.addFocus(row, act("api-recent-open", "", i), item.label)
		}
	}
}

func (d *nativeWindow) apiDetailsRect(r wapi.RECT) wapi.RECT {
	// G-v5：页头已移除，详情面板覆盖工作区整高右列。
	r.Left = r.Right - min(d.px(300), max(d.px(150), (r.Right-r.Left)/4))
	return r
}

func (d *nativeWindow) paintAPIDetails(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	p.fillRect(dc, r, pal.Surface)
	p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, pal.Border)
	// N02/G117 复核：详情面板覆盖工作区右列，而响应标签行随 body 收窄仍在其左
	// 可见可达，故面板内不再重复收起按钮，保持「单个可发现入口」。
	d.v4TextLeft(dc, box(r.Left+px(14), r.Top, r.Right-r.Left-px(28), px(44)), p.panelTitle, pal.Text, "请求详情")
	y := r.Top + px(44)
	p.hLine(dc, r.Left, y, r.Right-r.Left, pal.Border)
	y += px(8)
	w := r.Right - r.Left - px(24)
	x := r.Left + px(12)
	rowH := min(px(27), max(px(19), (r.Bottom-y-px(20))/15))
	lineColor := func(label, value string, ink uint32) {
		if y+rowH > r.Bottom {
			return
		}
		left := min(w/2, textWidth(dc, p.status, label)+px(5))
		p.textLeft(dc, box(x, y, left, rowH), p.status, pal.Text2, label)
		p.textRight(dc, box(x+left, y, w-left, rowH), p.status, ink, value)
		y += rowH
	}
	line := func(label, value string) { lineColor(label, value, pal.Text) }
	api := &d.app.api
	if env := api.activeEnvironment(); env != nil {
		line("环境", env.name)
	}
	line("认证", authStateLabel(api))
	if strings.TrimSpace(api.proxyURL) != "" || strings.TrimSpace(api.sshRoute) != "" || api.insecureTLS {
		line("出口", apiNetworkExportLabel(api))
		if api.insecureTLS {
			lineColor("TLS 校验", "已跳过（仅本次请求）", c.Warning)
		}
	}
	if spec := api.activeRequestSpec(); spec != nil {
		line("请求摘要", apiRequestSummary(*spec))
	}
	resp := api.response
	if resp == nil || api.pending {
		line("网络分析", "等待响应")
		return
	}
	if resp.err != "" {
		line("请求失败", resp.errKind)
	}
	if resp.elapsed > 0 {
		line("总耗时", fmt.Sprintf("%.1f ms", float64(resp.elapsed)/1e6))
	}
	if resp.hops > 0 {
		conn := "新建"
		if resp.reused {
			conn = "复用"
		}
		if resp.hops > 1 {
			conn = fmt.Sprintf("末次 %s · 共 %d 次", conn, resp.hops)
		}
		line("连接", conn)
	}
	if resp.tls != "" {
		line("协议", resp.tls)
	}
	if resp.tlsInsecure {
		lineColor("TLS 校验", "已跳过证书校验", c.Warning)
	}
	if len(resp.timing) == 0 {
		for _, v := range resp.phases {
			line(v.label, fmt.Sprintf("%d ms", v.ms))
		}
	} else {
		y += px(6)
		var peak time.Duration
		for _, t := range resp.timing {
			if t.label != "首字节累计" {
				peak = max(peak, t.duration)
			}
		}
		for _, t := range resp.timing {
			if y+rowH > r.Bottom {
				break
			}
			line(t.label, fmt.Sprintf("%.2f ms", float64(t.duration)/1e6))
			if t.label == "首字节累计" || resp.elapsed <= 0 {
				continue
			}
			color := pal.Accent
			if peak == t.duration && peak >= time.Second {
				color = c.Warning
			}
			bar := max(int32(1), int32(float64(w)*min(1.0, float64(t.duration)/float64(resp.elapsed))))
			p.hLine(dc, x, y-px(2), w, pal.Border)
			p.hLine(dc, x, y-px(2), bar, color)
		}
	}
	if y+px(36) <= r.Bottom && resp.window.valid() {
		y += px(7)
		for i, tool := range []struct{ label, kind string }{{"SQL 追踪", "api-sql-window"}, {"SSH 终端", "api-ssh-link"}} {
			bw := (w - px(4)) / 2
			b := box(x+int32(i)*(bw+px(4)), y, bw, px(26))
			d.drawAPIGhostButton(dc, b, tool.label, apiGhostButtonStyle{hover: d.hoverIn(b)})
			d.hits.addFocus(b, act("api-diag-link", tool.kind, 0), tool.label)
		}
	}
}

// paintAPISidebar 绘制集合/历史/环境侧栏与集合树。
// 令牌、图标按钮、搜索框、滚动条与页签全部复用 SQL 对象浏览器（v4Panel）。
func (d *nativeWindow) paintAPISidebar(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ideSidePanel()
	api := &d.app.api
	p.fillRect(dc, r, pal.Surface)

	// 顶部标题栏与 SQL 对象浏览器一致：短蓝竖标 + 标题 + 刷新/新建。
	headerH := px(v4HeaderH)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), pal.Surface2)
	p.hLine(dc, r.Left, r.Top+headerH-1, r.Right-r.Left, pal.Border)
	bar := box(r.Left+px(14), r.Top+(headerH-px(11))/2, px(3), px(11))
	aaFillRoundRect(dc, p, bar, px(2), pal.Accent)
	title := "API 集合"
	if api.sidebarTab == 2 {
		title = "环境管理"
	}
	d.v4TextLeft(dc, box(bar.Right+px(8), r.Top, r.Right-bar.Right-px(124), headerH), p.panelTitle, pal.Text2, title)
	addR := box(r.Right-px(10)-px(24), r.Top+(headerH-px(24))/2, px(24), px(24))
	refR := box(addR.Left-px(6)-px(24), addR.Top, px(24), px(24))
	if api.sidebarTab == 2 {
		v4IconButton(d, dc, addR, pal, func(ir wapi.RECT) { v4PlusIcon(dc, ir, pal.Text3) })
		d.hits.addFocus(addR, act("api-env-edit", "new", 0), "新建环境")
	} else {
		v4IconButton(d, dc, refR, pal, func(ir wapi.RECT) { v4RefreshIcon(dc, ir, pal.Text3) })
		v4IconButton(d, dc, addR, pal, func(ir wapi.RECT) { v4PlusIcon(dc, ir, pal.Text3) })
		d.hits.addFocus(refR, act("api-sidebar-refresh", "", 0), "刷新集合")
		api.newAnchor = addR
		d.hits.addFocus(addR, act("api-new-menu", "", 0), "新建请求或集合")
		// 集合顺序批量执行入口：与刷新/＋同一右侧操作组，轻量无底框（仅悬停显浅底），
		// 不再使用紧贴标题的灰底药丸，避免与「API 集合」标题粘连。
		res := &d.app.api
		batchLbl := "批量"
		batchKind := "api-batch-start"
		if res.batch.active {
			batchLbl = "取消"
			batchKind = "api-batch-cancel"
		}
		bw := max(px(38), textWidth(dc, p.status, batchLbl)+px(12))
		batchR := box(refR.Left-px(8)-bw, addR.Top, bw, px(24))
		d.drawAPIGhostButton(dc, batchR, batchLbl, apiGhostButtonStyle{
			hover:  d.hoverIn(batchR),
			active: res.batch.active,
		})
		d.hits.addFocus(batchR, act(batchKind, "", 0), map[bool]string{true: "取消批量执行", false: "顺序执行当前集合"}[res.batch.active])
	}

	// 三段式：标题行 → 搜索框 → 集合树（与 SQL 相同的搜索盒与留白）。
	searchR := box(r.Left+px(v4SearchPadH), r.Top+headerH+px(v4SearchPadV),
		r.Right-r.Left-px(2*v4SearchPadH), px(v4SearchH))
	api.sidebarSearchRect = searchR
	paintAPISidebarSearch(d, dc, searchR, pal)
	d.hits.addFocus(searchR, act("api-sidebar-search", "", 0), "搜索集合或请求")

	footerH := px(v4TabbarPadV*2 + v4TabBtnH)
	footerTop := r.Bottom - footerH
	viewportTop := searchR.Bottom + px(v4SearchPadV+v4ContentPadTop)
	viewportBottom := max(viewportTop, footerTop-px(v4ContentPadBottom))
	content := box(r.Left+px(v4ContentPadH), viewportTop,
		r.Right-r.Left-px(2*v4ContentPadH), viewportBottom-viewportTop)

	if api.sidebarTab == 1 {
		d.paintAPIHistoryTab(dc, content, pal)
		d.paintAPISidebarTabs(dc, r)
		return
	}
	if api.sidebarTab == 2 {
		d.paintAPIEnvTab(dc, content, pal)
		d.paintAPISidebarTabs(dc, r)
		return
	}

	contentHeight := int32(0)
	contentWidth := int32(0)
	treeNodes := api.apiTreeNodes()
	for _, node := range treeNodes {
		if node.reqIdx >= 0 {
			contentHeight += px(v4ItemRowH)
			contentWidth = max(contentWidth, textWidth(dc, p.table, node.reqName)+px(108)+px(16)*int32(node.depth))
		} else {
			if node.depth == 0 {
				contentHeight += px(v4ConnRowH)
				contentWidth = max(contentWidth, textWidth(dc, p.bodyStrong, node.name)+px(98))
				continue
			}
			contentHeight += px(v4TreeRowH)
			contentWidth = max(contentWidth, textWidth(dc, p.bodyStrong, node.name)+px(72)+px(16)*int32(node.depth))
		}
	}
	vScrollW, hScrollH := px(6), px(6)
	viewW, viewH := content.Right-content.Left, content.Bottom-content.Top
	hasVertical := contentHeight > viewH
	hasHorizontal := contentWidth > viewW || (hasVertical && contentWidth > viewW-vScrollW)
	if hasVertical || (hasHorizontal && contentHeight > viewH-hScrollH) {
		content.Right = max(content.Left, content.Right-vScrollW)
	}
	if hasHorizontal {
		content.Bottom = max(content.Top, content.Bottom-hScrollH)
	}
	viewW, viewH = content.Right-content.Left, content.Bottom-content.Top
	api.sidebarScrollLimit = max(0, contentHeight-viewH)
	api.sidebarScroll = min(max(0, api.sidebarScroll), api.sidebarScrollLimit)
	api.sidebarScrollXLimit = max(0, contentWidth-viewW)
	api.sidebarScrollX = min(max(0, api.sidebarScrollX), api.sidebarScrollXLimit)
	y := viewportTop - api.sidebarScroll
	clipRestore := func() {}
	if saved, _, _ := gdiSaveDC.Call(dc); saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(content.Left), uintptr(content.Top), uintptr(content.Right), uintptr(content.Bottom))
		clipRestore = func() { gdiRestoreDC.Call(dc, saved) }
	}
	addVisibleHit := func(rect wapi.RECT, act action, label string) {
		rect.Top = max(rect.Top, content.Top)
		rect.Bottom = min(rect.Bottom, content.Bottom)
		rect.Left = max(rect.Left, content.Left)
		rect.Right = min(rect.Right, content.Right)
		if rect.Top < rect.Bottom && rect.Left < rect.Right {
			d.hits.addFocus(rect, act, label)
		}
	}
	if contentHeight == 0 {
		midY := (content.Top + content.Bottom) / 2
		v4SearchIcon(dc, box((content.Left+content.Right)/2-px(9), midY-px(30), px(18), px(18)), pal.Text3)
		p.textCenter(dc, box(content.Left, midY-px(6), content.Right-content.Left, px(20)), p.status, pal.Text3, "无匹配集合或请求")
		p.textCenter(dc, box(content.Left, midY+px(14), content.Right-content.Left, px(18)), p.status, pal.Text3, "按 Esc 或点击 × 清空筛选")
	}
	api.apiHoverName = ""
	for _, node := range treeNodes {
		indent := px(16) * int32(node.depth)
		if node.reqIdx >= 0 {
			coll := api.collections[api.findCollectionIndex(node.collID)]
			req := coll.reqs[node.reqIdx]
			rr := box(content.Left+px(v4IndentBase)+indent, y, content.Right-content.Left-px(v4IndentBase)-indent, px(v4ItemRowH))
			sel := api.sidebarCollID == "" && api.activeColl == api.findCollectionIndex(node.collID) && api.activeReq == node.reqIdx
			if sel {
				aaFillRoundRect(dc, p, rr, px(6), pal.AccentSoft)
			} else if d.hoverIn(rr) {
				aaFillRoundRect(dc, p, rr, px(6), pal.Surface3)
			}
			methodColor := apiMethodColor(c, req.method)
			d.v4TextLeft(dc, box(rr.Left+px(8)-api.sidebarScrollX, rr.Top, px(44), rr.Bottom-rr.Top), p.status, methodColor, req.method)
			selectR := rr
			if !api.pending && api.unavailable == "" && rr.Right-rr.Left >= px(120) {
				// 与 SQL/SSH 一致：行末 ··· 更多按钮（悬停/选中显态），点击弹出同一分组菜单。
				moreR := box(rr.Right-px(26), rr.Top+(rr.Bottom-rr.Top-px(20))/2, px(20), px(20))
				selectR.Right = moreR.Left - px(2)
				if sel || d.hoverIn(rr) {
					aaFillRoundRect(dc, p, moreR, px(RadiusControl), blendColor(pal.Surface3, pal.Text3, 0.10))
					for k := int32(-1); k <= 1; k++ {
						aaCircleFill(dc, moreR.Left+px(10)+k*px(4), (moreR.Top+moreR.Bottom)/2, px(1), pal.Text3)
					}
					addVisibleHit(moreR, act2("api-req-more", coll.id, req.id), req.name+" 更多")
				}
			}
			nameR := box(rr.Left+px(56)-api.sidebarScrollX, rr.Top, max(0, selectR.Right-rr.Left-px(60)+api.sidebarScrollX), rr.Bottom-rr.Top)
			d.v4TextLeft(dc, nameR, p.status, pal.Text, req.name)
			if d.hoverIn(rr) && textWidth(dc, p.status, req.name) > nameR.Right-nameR.Left {
				api.apiHoverName, api.apiHoverRect = req.name, box(rr.Left, rr.Bottom, r.Right-r.Left-px(16), px(24))
			}
			addVisibleHit(selectR, act2("api-req", coll.id, req.id), req.name)
			y += px(v4ItemRowH)
			continue
		}
		ci := api.findCollectionIndex(node.collID)
		coll := api.collections[ci]
		rowH := px(v4TreeRowH)
		if node.depth == 0 {
			rowH = px(v4ConnRowH)
		}
		collR := box(content.Left+indent, y, content.Right-content.Left-indent, rowH)
		fill := pal.Surface
		hovered := d.hoverIn(collR)
		if api.sidebarCollID == coll.id || (api.sidebarCollID == "" && ci == api.activeColl && api.activeReq < 0) {
			fill = pal.AccentSoft
		} else if hovered {
			fill = pal.Surface3
		}
		if fill != pal.Surface {
			aaFillRoundRect(dc, p, collR, px(RadiusControl), fill)
		}
		expanded := api.collectionExpanded(ci)
		chev := box(collR.Left+px(8), collR.Top+(collR.Bottom-collR.Top-px(14))/2, px(14), px(14))
		v4Chevron(dc, chev, expanded, pal.Text3)
		selectR := box(collR.Left+px(26), collR.Top, collR.Right-collR.Left-px(26), rowH)
		if node.depth == 0 {
			badge := d.paintSidebarBadgeOnly(dc, collR, collR.Left+px(29), "API", pal.Accent)
			x := badge.Right + px(9)
			if !api.pending && api.unavailable == "" {
				more := d.paintSidebarMore(dc, collR, fill, pal)
				selectR.Right = more.Left
				addVisibleHit(more, act("api-coll-more", coll.id, 0), coll.name+" · 更多")
			}
			w := max(0, selectR.Right-x-px(5))
			saved := clipToRect(dc, box(x, collR.Top, w, rowH))
			p.textLeft(dc, box(x-api.sidebarScrollX, collR.Top+px(5), w+api.sidebarScrollX, px(18)), p.bodyStrong, pal.Text, coll.name)
			restoreClip(dc, saved)
			summary := fmt.Sprintf("%d 个请求", len(coll.reqs))
			if node.isFolder {
				n := len(api.apiChildCollections(coll.id))
				summary += fmt.Sprintf(" · %d 个文件夹", n)
			}
			p.textLeft(dc, box(x, collR.Top+px(24), w, px(15)), p.status, pal.Text3, summary)
			if hovered && textWidth(dc, p.bodyStrong, coll.name) > w {
				api.apiHoverName, api.apiHoverRect = coll.name, box(collR.Left, collR.Bottom, r.Right-r.Left-px(16), px(24))
			}
		} else {
			folderR := box(chev.Right+px(7), collR.Top+(collR.Bottom-collR.Top-px(14))/2, px(14), px(14))
			drawFolderGlyph(dc, p, folderR, pal.Orange)
			nameX := folderR.Right + px(7) - api.sidebarScrollX
			nameR := box(nameX, collR.Top, collR.Right-nameX-px(48), collR.Bottom-collR.Top)
			d.v4TextLeft(dc, nameR, p.status, pal.Text, coll.name)
			v4CountPillAt(d, dc, collR, collR.Top+(collR.Bottom-collR.Top-px(16))/2, int64(len(coll.reqs)), pal)
			if hovered && textWidth(dc, p.status, coll.name) > nameR.Right-nameR.Left {
				api.apiHoverName, api.apiHoverRect = coll.name, box(collR.Left, collR.Bottom, r.Right-r.Left-px(16), px(24))
			}
		}
		// 顶层集合与子文件夹都可通过 api-coll 选中；右键菜单据 parentID 区分「新建子文件夹」。
		addVisibleHit(selectR, act("api-coll", "", ci), coll.name)
		label := "展开 " + coll.name
		if expanded {
			label = "折叠 " + coll.name
		}
		arrowH := max(px(20), min(collR.Bottom-collR.Top, px(24)))
		arrowW := max(px(20), px(22))
		arrowCX := chev.Left + (chev.Right-chev.Left)/2
		addVisibleHit(box(arrowCX-arrowW/2, collR.Top+(collR.Bottom-collR.Top-arrowH)/2, arrowW, arrowH),
			act("api-coll-toggle", coll.id, 0), label)
		y += rowH
	}
	clipRestore()
	// 滚动条位于树视口之外，必须恢复列表裁剪后再绘制。
	if api.sidebarScrollLimit > 0 && viewH > 0 {
		track := box(r.Right-px(8), content.Top, vScrollW, viewH)
		offset, length := calcSlimThumb(int64(viewH), int64(contentHeight), int64(api.sidebarScroll), int64(viewH), int64(px(24)))
		aaFillRoundRect(dc, p, track, px(3), pal.Surface3)
		aaFillRoundRect(dc, p, box(track.Left, track.Top+int32(offset), vScrollW, int32(length)), px(3),
			v4SlimThumbColor(pal, d.app.theme.dark, api.apiScrollDrag == 1, d.hoverIn(track)))
		d.hits.addFocus(track, act("api-side-sb-v", "", int(viewH-int32(length))), "集合树竖向滚动")
	}
	if api.sidebarScrollXLimit > 0 && viewW > 0 {
		track := box(content.Left, content.Bottom+px(1), viewW, hScrollH)
		offset, length := calcSlimThumb(int64(viewW), int64(contentWidth), int64(api.sidebarScrollX), int64(viewW), int64(px(24)))
		aaFillRoundRect(dc, p, track, px(3), pal.Surface3)
		aaFillRoundRect(dc, p, box(track.Left+int32(offset), track.Top, int32(length), hScrollH), px(3),
			v4SlimThumbColor(pal, d.app.theme.dark, api.apiScrollDrag == 2, d.hoverIn(track)))
		d.hits.addFocus(track, act("api-side-sb-h", "", int(viewW-int32(length))), "集合树横向滚动")
	}
	if api.apiHoverName != "" && d.app.module == moduleAPI {
		tip := box(min(api.apiHoverRect.Left, r.Right-px(220)), min(api.apiHoverRect.Top, r.Bottom-px(26)), min(px(210), r.Right-r.Left-px(16)), px(22))
		p.roundRect(dc, tip, px(4), pal.Surface)
		p.roundFrame(dc, tip, px(4), pal.Border, 1)
		p.textLeft(dc, inset(tip, px(6), 0), p.status, pal.Text, api.apiHoverName)
	}
	d.paintAPISidebarTabs(dc, r)
}

// paintAPIHistoryTab 绘制「历史」页签：本次会话发送过的请求（状态点 + 状态码 + 耗时）。
// 只保留脱敏摘要，不回显正文与认证；点击载入到当前请求视图。
func (d *nativeWindow) paintAPIHistoryTab(dc uintptr, content wapi.RECT, pal v4Palette) {
	p, c, px := d.painter, d.painter.col(), d.px
	api := &d.app.api
	entries := api.historyEntries()
	order := api.apiHistoryFiltered()
	if len(entries) == 0 {
		drawEmptyState(dc, p, c, content, "暂无请求历史", "发送过的请求会保留在当前会话。")
		return
	}
	if len(order) == 0 {
		drawEmptyState(dc, p, c, content, "无匹配历史记录", "按 Esc 或点击 × 清空筛选。")
		api.historyScrollLimit = 0
		api.historyScroll = 0
		return
	}
	rowH := px(v4ItemRowH)
	y := content.Top - api.historyScroll
	visible := 0
	for _, i := range order {
		e := entries[i]
		rr := box(content.Left, y, content.Right-content.Left, rowH)
		if rr.Bottom <= content.Top || rr.Top >= content.Bottom {
			y += rowH
			continue
		}
		visible++
		hovered := d.hoverIn(rr)
		selected := i == api.historySel
		if selected {
			aaFillRoundRect(dc, p, rr, px(6), pal.AccentSoft)
		} else if hovered {
			aaFillRoundRect(dc, p, rr, px(6), pal.Surface3)
		}
		dotColor := statusCodeColor(c, e.code)
		if e.errKind != "" {
			dotColor = c.Danger
		}
		aaCircleFill(dc, rr.Left+px(10), (rr.Top+rr.Bottom)/2, px(3), dotColor)
		methodR := box(rr.Left+px(20), rr.Top, px(44), rowH)
		d.v4TextLeft(dc, methodR, p.status, apiMethodColor(c, e.method), e.method)
		nameX := methodR.Right + px(4)
		nameR := box(nameX, rr.Top, max(0, rr.Right-nameX-px(96)), rowH)
		d.v4TextLeft(dc, nameR, p.status, pal.Text, e.label)
		meta := fmt.Sprintf("%d ms", e.elapsed.Milliseconds())
		if e.code > 0 {
			meta = itoa(e.code) + " · " + meta
		}
		pillW := textWidth(dc, p.status, meta) + px(10)
		pill := box(rr.Right-px(8)-pillW, rr.Top+(rowH-px(17))/2, pillW, px(17))
		aaFillRoundRect(dc, p, pill, px(4), pal.Surface3)
		p.textCenter(dc, pill, p.status, pal.Text3, meta)
		if rr.Bottom > content.Top && rr.Top < content.Bottom {
			d.hits.addFocus(rr, act("api-history-pick", "", i), "单击选中历史，双击打开草稿 "+e.label)
		}
		y += rowH
	}
	api.historyScrollLimit = max(0, int32(len(order))*rowH-(content.Bottom-content.Top))
	api.historyScroll = min(max(0, api.historyScroll), api.historyScrollLimit)
	_ = visible
}

func apiMethodColor(c colorToken, m string) uint32 {
	switch strings.ToUpper(m) {
	case "GET":
		return c.Success
	case "POST":
		return c.Accent
	case "PUT", "PATCH":
		return c.Warning
	case "DELETE":
		return c.Danger
	}
	return c.Muted
}

// apiRequestRowRects keeps the URL usable by giving it its own row when needed.
func apiRequestRowRects(r wapi.RECT, px func(int32) int32) (methodR, urlR, sendR, saveR wapi.RECT) {
	gap, rowH := px(8), px(32)
	top, width := r.Top+px(10), r.Right-r.Left
	methodW, sendW, saveW := px(96), px(84), px(64)
	stacked := width < methodW+sendW+saveW+px(60)+3*gap
	if stacked {
		buttonW := max(0, (width-2*gap)/3)
		methodW, sendW, saveW = min(methodW, buttonW), min(sendW, buttonW), min(saveW, buttonW)
	}
	methodR = box(r.Left, top, methodW, rowH)
	saveR = box(r.Right-saveW, top, saveW, rowH)
	sendR = box(saveR.Left-gap-sendW, top, sendW, rowH)
	if stacked {
		urlR = box(r.Left, top+rowH+gap, width, rowH)
	} else {
		left := methodR.Right + gap
		urlR = box(left, top, sendR.Left-gap-left, rowH)
	}
	return
}

func (d *nativeWindow) paintAPIRequest(dc uintptr, r wapi.RECT) {
	d.apiURL = apiURLGeometry{}
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	api := &d.app.api
	// 方法与地址栏已上移到整行 Row2；本分栏从子标签行开始（与右侧响应 Tab 行同基线）。
	_ = c
	// Row3 左分栏首行：子标签（参数/请求头/请求体/断言）+ 右侧 超时▾ / 认证▾，
	// 与右分栏响应 Tab 行严格同基线。cURL 已上移到 Row2 下拉，此处空间充足。
	ty := r.Top + px(8)
	tabs := []string{"参数", "请求头", "请求体", "断言"}
	authLabel := map[string]string{"none": "无认证", "bearer": "Bearer", "basic": "Basic", "apikey": "API Key"}[api.authStyle]
	authText := authLabel
	authW := max(px(96), d.apiLightSelectWidth(dc, authText, apiLightIconAuth))
	authR := box(r.Right-authW, ty, authW, px(30))
	// 超时下拉宽度按「图标 + 实测文案 + 箭头 + 内边距」动态计算，绝不允许 30s 被裁成 3。
	timeoutText := timeoutLabelForSec(apiTimeoutSec(api))
	timeoutW := d.apiLightSelectWidth(dc, timeoutText, apiLightIconClock)
	var timeoutR wapi.RECT
	if r.Right-px(12)-authW-px(8)-timeoutW-r.Left >= px(160) {
		timeoutR = box(authR.Left-px(8)-timeoutW, ty, timeoutW, px(30))
	}
	if timeoutR.Right > timeoutR.Left {
		api.timeoutAnchor = timeoutR
		d.drawAPILightSelect(dc, timeoutR, timeoutText, apiLightIconClock, api.pending, d.hoverIn(timeoutR))
		if !api.pending {
			d.hits.addFocus(timeoutR, act("api-timeout", "", 0), "请求超时")
		}
	}
	edge := authR.Left
	if timeoutR.Right > timeoutR.Left {
		edge = timeoutR.Left
	}
	// 请求级网络入口：直连 / 代理 / SSH 隧道 + TLS 状态统一到一个常驻入口，
	// 不再与独立 SSH 按钮重复，把宽度留给左侧子标签。
	hasProxy := strings.TrimSpace(api.proxyURL) != ""
	hasSSH := strings.TrimSpace(api.sshRoute) != ""
	netText := "直连"
	if hasSSH {
		host := strings.TrimSpace(api.sshRoute)
		if h := d.sshHostByID(api.sshRoute); h != nil {
			host = h.name
		}
		netText = "SSH · " + host
	} else if hasProxy {
		netText = "代理"
	}
	if api.insecureTLS {
		netText += " · TLS!"
	}
	netText += " ▾"
	netW := max(px(56), textWidth(dc, p.body, netText)+px(20))
	if edge-r.Left-netW < px(240) {
		narrow := netText
		if api.insecureTLS {
			narrow = "TLS! ▾"
		} else if hasSSH {
			narrow = "SSH ▾"
		}
		netText = narrow
		netW = max(px(44), textWidth(dc, p.body, netText)+px(20))
	}
	netR := box(edge-netW-px(6), ty, netW, px(30))
	api.networkAnchor = netR
	netInk := pal.Text2
	if hasProxy || hasSSH {
		netInk = c.Accent
	}
	if api.insecureTLS {
		netInk = c.Warning
		aaFillRoundRect(dc, p, netR, px(radiusControl), c.WarningBg)
		aaStrokeRoundRect(dc, p, netR, px(radiusControl), blendColor(c.Warning, pal.Border, 0.4), 1)
	} else if hasProxy || hasSSH {
		aaFillRoundRect(dc, p, netR, px(radiusControl), pal.AccentSoft)
		aaStrokeRoundRect(dc, p, netR, px(radiusControl), blendColor(c.Accent, pal.Border, 0.4), 1)
	} else {
		aaFillRoundRect(dc, p, netR, px(radiusControl), pal.Surface2)
		aaStrokeRoundRect(dc, p, netR, px(radiusControl), pal.Border, 1)
	}
	p.textCenter(dc, netR, p.body, netInk, netText)
	if !api.pending {
		d.hits.addFocus(netR, act("api-network", "", 0), "网络与 TLS 设置 · "+netText)
	}
	edge = netR.Left - px(4)
	tx := r.Left
	for i, name := range tabs {
		remaining := int32(len(tabs) - i)
		rightEdge := edge - px(8)
		avail := max(px(40), rightEdge-tx)
		w := min(textWidth(dc, p.body, name)+px(26), avail/remaining)
		tr := box(tx, ty, w, px(30))
		if i == api.tab {
			p.hLine(dc, tr.Left+px(6), tr.Bottom-px(1), tr.Right-tr.Left-px(12), pal.Accent)
			p.textCenter(dc, tr, p.bodyStrong, pal.Accent, name)
		} else {
			p.textCenter(dc, tr, p.body, pal.Text2, name)
		}
		d.hits.addFocus(tr, act("api-reqtab", "", i), name)
		tx = tr.Right + px(4)
	}
	if authR.Right > authR.Left {
		api.authAnchor = authR
		d.drawAPILightSelect(dc, authR, authText, apiLightIconAuth, api.pending, d.hoverIn(authR))
		d.hits.addFocus(authR, act("api-auth", "", 0), "认证方式")
	}
	p.hLine(dc, r.Left, ty+px(32), r.Right-r.Left, c.Border)

	// D34 变量预览（位于标签下方）。
	infoY := ty + px(34)
	env := api.activeEnvironment()
	resolved, missing := api.resolveAPIVars(api.url)
	if len(missing) > 0 {
		names := strings.Join(missing, ", ")
		p.roundRect(dc, box(r.Left, infoY-px(2), px(74), px(22)), px(radiusControl), c.WarningBg)
		p.textCenter(dc, box(r.Left, infoY-px(2), px(74), px(22)), p.status, c.Warning, "缺失变量")
		p.textLeft(dc, box(r.Left+px(82), infoY, r.Right-r.Left-px(90), px(18)), p.status, c.Danger, names)
	} else if env != nil && len(apiVarKeys(api.url)) > 0 {
		p.textLeft(dc, box(r.Left, infoY, r.Right-r.Left, px(18)), p.status, c.Muted, "已解析预览："+truncateStr(resolved, 60))
	}
	infoH := px(24)

	bodyR := box(r.Left, ty+px(34)+infoH, r.Right-r.Left, r.Bottom-(ty+px(34)+infoH)-px(8))
	switch api.tab {
	case 0:
		d.paintAPIKeyValues(dc, bodyR, false)
	case 1:
		d.paintAPIKeyValues(dc, bodyR, true)
	case 2:
		border := c.Border
		if api.editField == "body" {
			border = c.Accent
		}
		p.roundRect(dc, bodyR, px(radiusControl), c.Canvas)
		p.roundFrame(dc, bodyR, px(radiusControl), border, condI32(api.editField == "body", 2, 1))
		innerBody := inset(bodyR, px(10), px(8))
		typeR := box(innerBody.Left, innerBody.Top, px(90), px(24))
		api.bodyTypeAnchor = typeR
		drawSelect(dc, p, c, typeR, apiBodyKindLabel(normalizeAPIBodyKind(api.bodyType)), api.pending, d.hoverIn(typeR))
		d.hits.addFocus(typeR, act("api-body-type", "", 0), "请求体类型")
		x, y := typeR.Right+px(4), typeR.Top
		for _, it := range []struct {
			label, kind string
			w           int32
			active      bool
		}{
			{"校验", "check", 42, true}, {"格式化", "format", 54, true}, {"压缩", "minify", 42, true}, {"SOAP ▾", "soap", 56, true}, {"行号", "lineno", 42, api.bodyLineNo}, {"换行", "wrap", 42, api.bodyWrap}} {
			if x+px(it.w) > innerBody.Right {
				x = innerBody.Left
				y += px(26)
			}
			b := box(x, y, px(it.w), px(24))
			d.drawAPIGhostButton(dc, b, it.label, apiGhostButtonStyle{hover: d.hoverIn(b), active: it.active && (it.kind == "lineno" || it.kind == "wrap")})
			action := "api-body-" + it.kind
			if it.kind == "soap" {
				action = "api-soap-template"
				api.soapTemplateAnchor = b
			}
			d.hits.addFocus(b, act(action, "", 0), it.label+"请求体")
			x = b.Right + px(2)
		}
		y += px(28)
		if msg := api.editor().diagnostic; msg != "" {
			ink := c.Danger
			if msg == "JSON 格式正确" || msg == "XML 格式正确" {
				ink = c.Success
			}
			p.textLeft(dc, box(innerBody.Left, y, innerBody.Right-innerBody.Left, px(20)), p.status, ink, msg)
			y += px(22)
		}
		if y >= innerBody.Bottom {
			return
		}
		codeR := box(innerBody.Left, y, innerBody.Right-innerBody.Left, innerBody.Bottom-y)
		d.paintBodyEditor(dc, codeR)
		d.hits.addFocus(codeR, act("api-body", "", 0), "请求体")
	case 3:
		d.paintAPIAsserts(dc, bodyR)
	}
}

// 空表只绘制一行输入框，首次输入才会创建参数或请求头。
func (d *nativeWindow) paintAPIKeyValues(dc uintptr, r wapi.RECT, headers bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	a := &d.app.api
	prefix, name, tab, count, actions := "h", "请求头", 1, len(a.headers), int32(32)
	var params []apiParamRow
	enabled := 0
	if !headers {
		prefix, name, tab, actions = "p", "参数", 0, 60
		params = apiParseParams(a.url)
		enabled = len(params)
		if len(a.pausedParams) > 0 && a.pausedParams[0].base != apiParamBase(a.url) {
			a.pausedParams = nil
		}
		for _, v := range a.pausedParams {
			params = append(params, v.row)
		}
		count = len(params)
	}
	rowLeft := r.Left
	if headers {
		rowLeft += px(22)
	}
	width := r.Right - rowLeft - px(actions)
	half := width / 2
	y := r.Top + px(26)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, px(26)), c.Raised)
	p.textLeft(dc, box(rowLeft+px(8), r.Top, half-px(8), px(26)), p.tableHead, c.Muted, "键")
	p.textLeft(dc, box(rowLeft+half+px(10), r.Top, half-px(10), px(26)), p.tableHead, c.Muted, "值")
	first, last := d.apiEditWindow(r, max(1, count), tab)
	firstHit := len(d.hits.regions)
	for i := first; i < last; i++ {
		key, value := "", ""
		paused := !headers && count > 0 && i >= enabled
		muted := paused
		protected := false
		if i < count {
			if headers {
				h := a.headers[i]
				key, value = h.key, h.value
				muted = h.disabled
				protected = isProtectedAPIHeader(h)
				if protected {
					value = maskedValue(value)
				}
			} else {
				key, value = params[i].key, params[i].value
			}
		}
		p.hLine(dc, r.Left, y+px(30)-1, r.Right-r.Left, c.SoftBorder)
		keyR := box(rowLeft, y+px(2), half-px(2), px(26))
		valR := box(rowLeft+half+px(2), y+px(2), width-half-px(2), px(26))
		d.paintAPIKVCell(dc, keyR, prefix+"key", i, key, "键", name, muted, false)
		d.paintAPIKVCell(dc, valR, prefix+"val", i, value, "值", name, muted, protected)
		if headers && i < count {
			cb := box(r.Left+px(4), y+px(7), px(16), px(16))
			p.roundRect(dc, cb, px(3), c.Canvas)
			p.roundFrame(dc, cb, px(3), c.Border, 1)
			if !a.headers[i].disabled {
				p.roundRect(dc, cb, px(3), c.Accent)
				aaLine(dc, cb.Left+px(3), cb.Top+px(8), cb.Left+px(6), cb.Bottom-px(4), c.PrimaryText, IconStrokeWidth)
				aaLine(dc, cb.Left+px(6), cb.Bottom-px(4), cb.Right-px(3), cb.Top+px(4), c.PrimaryText, IconStrokeWidth)
			}
			toggleLabel := "停用请求头"
			if a.headers[i].disabled {
				toggleLabel = "启用请求头"
			}
			d.hits.addFocus(box(r.Left, y+px(2), px(24), px(26)), act("api-htoggle", "", i), toggleLabel)
		}
		if count > 0 {
			if !headers {
				label := "停用参数"
				if paused {
					label = "启用参数"
				}
				d.paintAPIKVAction(dc, box(r.Right-px(56), y+px(3), px(24), px(24)), act("api-ptoggle", "", i), label, paused)
			}
			d.paintAPIKVAction(dc, box(r.Right-px(28), y+px(3), px(24), px(24)), act("api-"+prefix+"del", "", i), "删除"+name, false)
		}
		y += px(30)
	}
	d.paintAPIEditFooter(dc, r, first, last, count, headers)
	if hover := d.paintHover; hover != nil && hover.active {
		for _, hit := range d.hits.regions[firstHit:] {
			switch hit.action.kind {
			case "api-ptoggle", "api-htoggle", "api-pdel", "api-hdel":
				if inside(hit.rect, hover.x, hover.y) {
					bar := r
					bar.Bottom = hit.rect.Bottom
					d.paintToolbarTooltip(dc, bar, firstHit, d.ws(), px)
					return
				}
			}
		}
	}
}

func (d *nativeWindow) paintAPIKVCell(dc uintptr, r wapi.RECT, field string, i int, value, hint, name string, paused, protected bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	a := &d.app.api
	focused := !paused && a.editField == field && a.editHeader == i
	edge := c.Border
	if !paused && d.hoverIn(r) && !focused {
		aaFillRoundRect(dc, p, r, px(4), c.Hover)
		edge = c.Accent
	}
	placeholder := hint
	if value == "" && !focused && !paused {
		placeholder = "输入" + name + hint
	}
	p.roundFrame(dc, r, px(4), condU32(focused, c.Accent, edge), condI32(focused, 2, 1))
	inner := inset(r, px(8), 0)
	if protected {
		drawMiniBadge(dc, p, c, box(r.Right-px(64), r.Top+px(3), px(58), px(20)), "受保护", c.Warning)
		inner.Right -= px(60)
	}
	if inner.Right > inner.Left {
		if value == "" && !focused {
			p.textLeft(dc, inner, p.body, c.Muted, placeholder)
		} else {
			if focused && textWidth(dc, p.code, value) >= inner.Right-inner.Left {
				runes := []rune(value)
				lo, hi := 0, len(runes)
				for lo < hi {
					mid := (lo + hi) / 2
					if textWidth(dc, p.code, string(runes[mid:])) >= inner.Right-inner.Left {
						lo = mid + 1
					} else {
						hi = mid
					}
				}
				value = string(runes[lo:])
			}
			sel := !paused && d.apiFieldAllSelected(act("api-"+field, "", i)) && value != ""
			if sel {
				aaFillRoundRect(dc, p, apiFieldSelectionRect(inner, textWidth(dc, p.code, value), px(3), px), px(3), apiFieldSelectionBg(c))
			}
			p.textLeft(dc, inner, p.code, condU32(paused, c.Muted, c.Text), value)
			if focused && !sel {
				x := inner.Left + textWidth(dc, p.code, value)
				p.vLine(dc, x, r.Top+px(5), r.Bottom-r.Top-px(10), c.Accent)
			}
		}
	}
	if !paused {
		d.hits.addFocus(r, act("api-"+field, "", i), name+hint)
	}
}

func (d *nativeWindow) paintAPIKVAction(dc uintptr, r wapi.RECT, op action, label string, paused bool) {
	p, c, px := d.painter, d.painter.col(), d.px
	ink := c.Muted
	if d.hoverIn(r) {
		p.roundRect(dc, r, px(4), c.Raised)
		ink = condU32(op.kind == "api-ptoggle", c.Accent, c.Danger)
	}
	icon := inset(r, px(4), px(4))
	switch {
	case op.kind != "api-ptoggle":
		d.drawMenuIcon(dc, icon, explorerMenuEntry{icon: menuIconTrash}, ink)
	case paused:
		d.drawMenuIcon(dc, icon, explorerMenuEntry{icon: menuIconPlay}, c.Accent)
	default:
		for _, offset := range []int32{4, 10} {
			p.fillRect(dc, box(icon.Left+px(offset), icon.Top+px(3), px(2), px(10)), ink)
		}
	}
	d.hits.addFocus(r, op, label)
}

func (d *nativeWindow) apiEditWindow(r wapi.RECT, count, tab int) (int, int) {
	space := r.Bottom - r.Top - d.px(60)
	capacity := max(1, int(space/d.px(30)))
	first := min(max(0, count-capacity), max(0, d.app.api.requestRowFirst[tab]))
	d.app.api.requestRowFirst[tab] = first
	return first, min(count, first+capacity)
}

func (d *nativeWindow) paintAPIEditFooter(dc uintptr, r wapi.RECT, first, last, count int, headers bool) {
	px := d.px
	if r.Bottom-r.Top < px(60) {
		return
	}
	label, kind, group := "+ 参数", "api-padd", "params"
	if headers {
		label, kind, group = "+ 请求头", "api-hadd", "headers"
	}
	y := min(r.Bottom-px(28), r.Top+px(30)+int32(max(1, last-first))*px(30))
	width := min(px(82), (r.Right-r.Left)/2)
	add := box(r.Left, y, width, px(26))
	d.toolbarAction(dc, add, label, true, d.hoverIn(add))
	d.hits.addFocus(add, act(kind, "", 0), label)
	if !headers {
		available := r.Right - add.Right
		if first > 0 {
			available -= px(102)
		} else if last < count {
			available -= px(50)
		}
		if available >= px(68) {
			b := box(add.Right, y, px(68), px(26))
			d.toolbarAction(dc, b, "批量粘贴", true, d.hoverIn(b))
			d.hits.addFocus(b, act("api-param-paste", "", 0), "追加多行 键=值 或双列表格")
		}
	}
	pageSize := max(1, last-first)
	for _, button := range []struct {
		label   string
		dir     int
		enabled bool
	}{{"上一组", -1, first > 0}, {"下一组", 1, last < count}} {
		if !button.enabled {
			continue
		}
		x := r.Right - px(50)
		if button.dir < 0 {
			x -= px(52)
		}
		btn := box(max(add.Right, x), y, min(px(48), r.Right-max(add.Right, x)), px(26))
		if btn.Right > btn.Left {
			d.toolbarAction(dc, btn, button.label, true, d.hoverIn(btn))
			d.hits.addFocus(btn, action{kind: "api-edit-page", b: group, n: button.dir * pageSize}, button.label)
		}
	}
}

// The header owns its status budget. Content always keeps the original pane width.
func (d *nativeWindow) paintAPIResponse(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	api := &d.app.api
	resp := api.response
	inner := r
	detHit, detFocus := d.paintResponseTools(dc, r)
	bodyTop := r.Top + px(64)
	if summary := apiAssertSummary(resp); summary != "" && inner.Bottom-bodyTop >= px(60) {
		inner.Bottom -= px(24)
		line := box(r.Left, inner.Bottom, r.Right-r.Left, px(24))
		p.hLine(dc, r.Left, inner.Bottom, r.Right-r.Left, c.Border)
		pass, total, reason := apiAssertTally(resp)
		color := c.Success
		if pass != total {
			color = c.Danger
			summary += " · " + reason
		}
		p.textLeft(dc, inset(line, px(7), 0), p.status, color, summary)
		d.hits.addFocus(line, act("api-reqtab", "", 3), "查看断言结果")
	}
	if summary := api.visibleAPIComparison(); summary != "" && resp != nil && inner.Bottom-bodyTop >= px(90) {
		inner.Bottom -= px(24)
		p.hLine(dc, r.Left, inner.Bottom, r.Right-r.Left, c.Border)
		p.textLeft(dc, inset(box(r.Left, inner.Bottom, r.Right-r.Left, px(24)), px(7), 0), p.status, pal.Text2, summary)
	}
	if api.respFindOpen && resp != nil && !api.pending && inner.Bottom-bodyTop >= px(30) {
		findR := box(inner.Left, bodyTop, inner.Right-inner.Left, px(28))
		d.paintAPIResponseFindBar(dc, findR, pal)
		bodyTop += px(32)
	}
	// 已移除响应区内部状态条（原「就绪 · 暂无响应」），避免与全局状态栏形成双层重复；
	// 正文区域直接铺到卡片底边，与左侧请求卡片及 SQL 结果卡片完全齐平。
	bodyR := d.apiResponseBodyRect(inner, bodyTop)
	switch {
	case api.pending:
		// G-v5：取消入口合并到请求行「取消」，此处只保留状态说明。
		drawEmptyState(dc, p, c, bodyR, "请求进行中", "响应就绪后显示；可在请求行点「取消」中止。")
	case resp == nil || !api.sent:
		hero := bodyR
		hints := bodyR.Bottom-bodyR.Top >= px(260) && bodyR.Right-bodyR.Left >= px(260)
		if hints {
			hero.Bottom -= px(112)
		}
		drawEmptyState(dc, p, c, hero, "等待发送请求", "检查请求参数与环境变量后发送。")
		if hints {
			d.paintEmptyShortcutRows(dc, (hero.Left+hero.Right-px(230))/2, (hero.Top+hero.Bottom)/2+px(44), px(230), [][2]string{
				{"发送请求", "Ctrl + Enter"}, {"新建请求", "Ctrl + N"}, {"保存请求", "Ctrl + S"},
			})
		}
	case resp.err != "":
		drawEmptyState(dc, p, c, bodyR, "请求失败", resp.err)
	case api.respTab == 1:
		d.paintResponseHeaders(dc, bodyR, resp)
	case resp.isBinary:
		d.paintAPIBinaryResponseCard(dc, bodyR, resp)
	case api.respMode == "树形":
		d.paintAPIJSONTree(dc, bodyR)
	default:
		codeR := inset(bodyR, px(8), px(8))
		resp.lineIndex.prepare(d, dc, p, codeR, resp.body, api.respWrap)
		lines := len(resp.lineIndex.starts)
		visible := max(1, int((bodyR.Bottom-bodyR.Top-px(16))/px(18)))
		// 文档变了（重新发送/格式化/压缩）就重算匹配，避免高亮落在旧偏移上。
		if apiFindText(api) != api.respFindDoc {
			d.apiFindRefresh()
		}
		api.respScrollLimit = max(0, lines-visible)
		if api.respFindReveal {
			api.respFindReveal = false
			api.respScroll = apiFindScrollFor(api.respScroll, resp.lineIndex.matchRow(api), visible)
		}
		if api.respScroll > api.respScrollLimit {
			api.respScroll = api.respScrollLimit
		}
		if api.respScroll < 0 {
			api.respScroll = 0
		}
		drawAPIJSONCodeRows(d, dc, p, c, codeR, resp.body, resp.lineIndex.window(api.respScroll, visible+1), 0, api.respScroll, api.respLineNo,
			func(start, end int) []apiCodeRange { return apiFindRowRanges(api, start, end) })
		d.paintResponseScroll(dc, bodyR, visible, lines)
		if resp.truncate {
			note := box(bodyR.Right-px(180), bodyR.Bottom-px(22), px(170), px(18))
			p.roundRect(dc, note, px(9), c.WarningBg)
			p.textCenter(dc, note, p.status, c.Warning, "正文已截断 · 仅预览")
		}
	}
	if detHit.Right > detHit.Left {
		// 详情入口保持响应区最后一个焦点，键盘可预测地到达。
		d.hits.addFocus(detHit, act("api-details", "", 0), detFocus)
	}
}

// paintAPIResponseFindBar 绘制响应正文查找条（搜索框与 SQL 对象浏览器同源）。
func (d *nativeWindow) paintAPIResponseFindBar(dc uintptr, r wapi.RECT, pal wsPalette) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	p, px := d.painter, d.px
	api := &d.app.api
	btnW := px(44)
	gap := px(5)
	prev, next, closeLabel := "上一个", "下一个", "关闭"
	if r.Right-r.Left < px(305) {
		btnW = px(24)
		gap = px(2)
		prev, next, closeLabel = "↑", "↓", "×"
	}
	// 右侧自右向左排：关闭 / 下一个 / 上一个 / Aa / 计数。
	closeR := box(r.Right-btnW, r.Top, btnW, r.Bottom-r.Top)
	x := closeR.Left - gap
	nextR := box(x-btnW, r.Top, btnW, r.Bottom-r.Top)
	x = nextR.Left - gap
	prevR := box(x-btnW, r.Top, btnW, r.Bottom-r.Top)
	x = prevR.Left - gap
	caseW := px(30)
	caseR := box(x-caseW, r.Top, caseW, r.Bottom-r.Top)
	x = caseR.Left - gap
	status := apiFindStatus(api)
	statusW := min(px(52), max(0, x-r.Left-gap-px(54)))
	statusR := box(x-statusW, r.Top, statusW, r.Bottom-r.Top)
	field := box(r.Left, r.Top, max(px(40), statusR.Left-gap-r.Left), r.Bottom-r.Top)

	// 焦点描边由外壳 paintFocusRing 统一绘制，此处只画静态边框（同 paintObjectSearch）。
	aaFillRoundRect(dc, p, field, px(7), pal.Surface3)
	aaStrokeRoundRect(dc, p, field, px(7), pal.BorderStrong, px(1))
	iconR := box(field.Left+px(9), field.Top+(field.Bottom-field.Top-px(13))/2, px(13), px(13))
	v4SearchIcon(dc, iconR, pal.Text3)
	textR := box(iconR.Right+px(6), field.Top, field.Right-iconR.Right-px(10), field.Bottom-field.Top)
	text := api.respFindQuery + d.compositionText("api-resp-find")
	if text == "" {
		p.textLeft(dc, textR, p.status, pal.Text3, "在响应正文中查找…")
	} else {
		visible := objectSearchVisibleTail(dc, p.status, text, textR.Right-textR.Left)
		if d.apiFieldAllSelected(act("api-resp-find", "", 0)) {
			aaFillRoundRect(dc, p, apiFieldSelectionRect(textR, textWidth(dc, p.status, visible), px(3), px), px(3), apiFieldSelectionBg(d.painter.col()))
		}
		p.textLeft(dc, textR, p.status, pal.Text, visible)
	}
	d.hits.addFocus(field, act("api-resp-find", "", 0), "在响应正文中查找")
	api.respFindAnchor = field

	has := len(api.respFindMatches) > 0
	statusColor := pal.Text3
	if api.respFindQuery != "" && !has {
		statusColor = pal.RedHard
	}
	p.textRight(dc, statusR, p.status, statusColor, status)

	d.toolbarAction(dc, caseR, "Aa", true, d.hoverIn(caseR))
	if api.respFindCase {
		p.roundFrame(dc, caseR, px(radiusControl), d.painter.col().Accent, 1)
	}
	d.hits.addFocus(caseR, act("api-resp-find-case", "", 0), "切换大小写敏感")
	d.toolbarAction(dc, prevR, prev, has, d.hoverIn(prevR))
	d.hits.addFocus(prevR, act("api-resp-find-prev", "", 0), "上一个匹配")
	d.toolbarAction(dc, nextR, next, has, d.hoverIn(nextR))
	d.hits.addFocus(nextR, act("api-resp-find-next", "", 0), "下一个匹配")
	d.toolbarAction(dc, closeR, closeLabel, true, d.hoverIn(closeR))
	d.hits.addFocus(closeR, act("api-resp-find-close", "", 0), "关闭查找")
}

// apiAssertSummary 返回断言汇总文本（无断言返回空）。
func apiAssertSummary(resp *apiResponse) string {
	if resp == nil || len(resp.assertResults) == 0 {
		return ""
	}
	pass, total, _ := apiAssertTally(resp)
	return fmt.Sprintf("断言 %d/%d 通过", pass, total)
}

// apiAssertTally 统计通过/总数，并给出首条失败原因。
func apiAssertTally(resp *apiResponse) (pass, total int, firstFail string) {
	if resp == nil {
		return 0, 0, ""
	}
	for _, r := range resp.assertResults {
		total++
		if r.Pass {
			pass++
		} else if firstFail == "" {
			firstFail = r.Reason
		}
	}
	return
}

func (d *nativeWindow) paintResponseHeaders(dc uintptr, r wapi.RECT, resp *apiResponse) {
	p, px := d.painter, d.px
	pal := d.ws()
	// 表头（与请求头表格一致）
	headerH := px(26)
	headFrom, headTo := d.wsTableHeadColors()
	aaFillRectGradient(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), headFrom, headTo)
	p.hLine(dc, r.Left, r.Top+headerH-1, r.Right-r.Left, pal.Border)
	p.textLeft(dc, box(r.Left+px(8), r.Top, (r.Right-r.Left)/2, headerH), p.tableHead, pal.Text3, "键")
	p.textLeft(dc, box(r.Left+(r.Right-r.Left)/2, r.Top, (r.Right-r.Left)/2-px(8), headerH), p.tableHead, pal.Text3, "值")
	y := r.Top + headerH
	for _, h := range resp.headers {
		if y+px(22) > r.Bottom {
			break
		}
		p.textLeft(dc, box(r.Left+px(8), y, (r.Right-r.Left)/2-px(12), px(22)), p.code, pal.Text2, h.key)
		val := h.value
		if h.secret {
			val = maskedValue(val)
		}
		p.textLeft(dc, box(r.Left+(r.Right-r.Left)/2, y, r.Right/2-px(16), px(22)), p.code, pal.Text, val)
		p.hLine(dc, r.Left, y+px(22)-1, r.Right-r.Left, pal.Border)
		y += px(22)
	}
}

func statusCodeColor(c colorToken, code int) uint32 {
	switch {
	case code >= 200 && code < 300:
		return c.Success
	case code >= 300 && code < 400:
		return c.Accent
	case code >= 400:
		return c.Danger
	}
	return c.Muted
}

func errBadgeLabel(resp *apiResponse) string {
	switch resp.errKind {
	case "canceled":
		return "已取消"
	case "timeout":
		return "超时"
	case "cert":
		return "证书校验失败"
	case "network":
		return "网络不可达"
	case "invalid":
		return "配置无效"
	}
	return "请求失败"
}

func (r *apiResponse) bodyBytes() int64 {
	if r.isBinary && r.size > 0 {
		return int64(r.size)
	}
	return int64(len(r.body))
}

func formatBytesI(n int64) string {
	if n < 1024 {
		return fmt.Sprintf("%d B", n)
	}
	if n < 1<<20 {
		return fmt.Sprintf("%.1f KB", float64(n)/1024)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
}

func maskedValue(v string) string {
	if v == "" {
		return ""
	}
	return "••••••"
}

// truncateStr 按 rune 截断字符串并加省略号。
func truncateStr(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	return string(r[:max]) + "…"
}

// drawCodeBlockScroll 绘制可滚动代码块（按行偏移）。
func drawCodeBlockScroll(d *nativeWindow, dc uintptr, p nativePainter, c colorToken, r wapi.RECT, text string, scroll int) {
	lines := splitLines(text)
	y := r.Top
	start := scroll
	if start < 0 {
		start = 0
	}
	if start >= len(lines) {
		start = max(0, len(lines)-1)
	}
	for i := start; i < len(lines); i++ {
		if y+px(20) > r.Bottom {
			break
		}
		p.textLeft(dc, box(r.Left, y, r.Right-r.Left, px(20)), p.code, c.Text, lines[i])
		y += px(20)
	}
}

// drawCodeBlock 绘制代码块（从顶部开始，超出裁剪）。
func drawCodeBlock(d *nativeWindow, dc uintptr, p nativePainter, c colorToken, r wapi.RECT, text string) {
	drawCodeBlockScroll(d, dc, p, c, r, text, 0)
}

// splitLines 按换行拆分文本。
func splitLines(s string) []string {
	return strings.Split(s, "\n")
}

// apiVarKeys 提取文本中引用的变量键（去重，保序）。
func apiVarKeys(text string) []string {
	matches := varRefPattern.FindAllStringSubmatch(text, -1)
	var out []string
	seen := map[string]bool{}
	for _, m := range matches {
		key := strings.TrimSpace(m[1])
		if !seen[key] {
			seen[key] = true
			out = append(out, key)
		}
	}
	return out
}

// apiToolbarRects 计算认证行左侧「超时选择器 + cURL 按钮」的位置。
//
// 关键契约：超时选择器紧贴认证左侧、优先保留；cURL 位于超时左侧，
// 只有在扣除 cURL 后仍有 px(150) 可用空间时才显示——cURL 被撤下不会
// 连带让超时消失（修复窄窗下超时按钮随之消失的缺陷）。
func apiToolbarRects(r, authR wapi.RECT, timeoutText string, measure func(string, int32) int32) (timeoutR, curlR wapi.RECT) {
	const (
		gap           = 6
		timeoutGapMin = 120
		curlGapMin    = 150
	)
	timeoutW := measure(timeoutText, 34)
	if timeoutW < 84 {
		timeoutW = 84
	}
	timeoutR = box(authR.Left-gap-timeoutW, authR.Top, timeoutW, authR.Bottom-authR.Top)
	if timeoutR.Left-r.Left < timeoutGapMin {
		return wapi.RECT{}, wapi.RECT{}
	}
	curlW := max(74, measure("复制 cURL", 22))
	candidate := box(timeoutR.Left-gap-curlW, authR.Top, curlW, authR.Bottom-authR.Top)
	if candidate.Left-r.Left < curlGapMin {
		return timeoutR, wapi.RECT{}
	}
	return timeoutR, candidate
}

func (d *nativeWindow) paintResponseScroll(dc uintptr, bodyR wapi.RECT, visible, lines int) {
	p, px, pal, api := d.painter, d.px, d.ws(), &d.app.api
	if bodyR.Bottom-bodyR.Top < px(34) {
		return
	}
	if api.respScrollLimit > 0 {
		track := box(bodyR.Right-px(8), bodyR.Top+px(4), px(6), bodyR.Bottom-bodyR.Top-px(8))
		aaFillRoundRect(dc, p, track, px(3), pal.Surface3)
		thumbH := max(px(24), int32(int64(track.Bottom-track.Top)*int64(visible)/int64(lines)))
		thumbY := track.Top + int32(int64(track.Bottom-track.Top-thumbH)*int64(api.respScroll)/int64(api.respScrollLimit))
		v4pal := d.v4Panel()
		aaFillRoundRect(dc, p, box(track.Left, thumbY, px(6), thumbH), px(3), v4SlimThumbColor(v4pal, d.app.theme.dark, false, d.hoverIn(track)))
		api.respTravel = max(1, track.Bottom-track.Top-thumbH)
		d.hits.addFocus(track, act("api-resp-sb-v", "", 0), "响应正文滚动")
	}
}
