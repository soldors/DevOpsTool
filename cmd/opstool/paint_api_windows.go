package main

// D27–D38 · API 调试工作区（原型三分栏）：左侧集合树、中间请求编辑（方法/地址/
// 发送/参数-请求头-请求体）、右侧响应（状态/耗时/正文-响应头分页）。
//
// 视图状态全部在 apiState；发送边界见 api_live_windows.go（-live 用 apicfg/httpsvc，
// Demo 用 mockService）。此文件只负责绘制与登记命中动作。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
)

// apiLayout 计算 API 页三栏矩形。请求/响应宽度由可拖拽分栏比例派生。
func (d *nativeWindow) apiLayout(r wapi.RECT) (ctx wapi.RECT, side, req, resp wapi.RECT) {
	px := d.px
	ctx = wapi.RECT{}
	body := d.apiBodyRect(r)
	sideW := px(d.apiSidebarWidth(body, d.app.api.sidebarWidth))
	side = box(body.Left, body.Top, sideW, body.Bottom-body.Top)
	rest := body.Right - side.Right
	gap := px(apiColumnGap)
	usable := max(px(apiRequestMin), rest-gap*2)
	reqW := int32(float64(usable) * d.apiSplitRatio())
	reqW = min(max(reqW, px(apiRequestMin)), max(px(apiRequestMin), usable-px(apiResponseMin)))
	req = box(side.Right+gap, body.Top, reqW, body.Bottom-body.Top)
	resp = box(req.Right+gap, body.Top, body.Right-(req.Right+gap), body.Bottom-body.Top)
	return
}

func (d *nativeWindow) paintAPI(dc uintptr, r wapi.RECT) {
	p, c, pal := d.painter, d.painter.col(), d.ws()
	api := &d.app.api
	d.apiPruneTabs()
	// 外层画布与 SQL 工作区同源（pal.Bg），卡片各自 wsCard。
	p.fillRect(dc, r, pal.Bg)

	side, req, split, resp := d.apiLayoutWithSplit(r)
	d.paintAPISidebar(dc, side)
	// 请求卡片 + 卡片内请求标签栏。
	d.wsCard(dc, req, pal)
	restoreReq := clipRoundRect(dc, req, d.px(10))
	tabH := d.px(apiTabHeight)
	d.paintAPIRequestTabs(dc, box(req.Left, req.Top, req.Right-req.Left, tabH))
	d.paintAPIRequest(dc, box(req.Left, req.Top+tabH, req.Right-req.Left, req.Bottom-req.Top-tabH))
	restoreReq()
	d.paintAPISplitter(dc, split)
	d.paintAPIResponse(dc, resp)
	if api.detailsOpen && !api.authModal {
		d.paintAPIDetails(dc, d.apiDetailsRect(r))
	}
	// 卡片边框最后重描，保证圆角与 1px 边不被内容覆盖（与 SQL 一致）。
	aaStrokeRoundRect(dc, p, req, d.px(10), pal.Border, 1)
	sash := box(side.Right, side.Top, req.Left-side.Right, side.Bottom-side.Top)
	d.paintSQLSplitterHandle(dc, sash, pal, true, d.explorerDragging)
	d.hits.add(sash, act("api-sidebar-resize", "", 0), "拖动调整 API 集合侧栏宽度")
	_ = c
}

func (d *nativeWindow) paintAPISplitter(dc uintptr, split wapi.RECT) {
	if split.Right <= split.Left {
		return
	}
	p := d.painter
	pal := d.ws()
	active := d.hoverIn(split) || d.app.api.apiSplitDrag
	p.fillRect(dc, split, pal.Bg)
	// 与 SQL 侧栏同款：默认浅灰细线（不抢视线），悬停/拖拽才高亮主题蓝。
	cx := (split.Left + split.Right) / 2
	p.vLine(dc, cx, split.Top+d.px(12), split.Bottom-split.Top-d.px(24), apiSplitterLineColor(pal, active))
	// 居中柔和短胶囊拖柄（复用 SQL 分割条手柄：默认弱色，悬停/拖拽变强调色并略加长）。
	d.paintSQLSplitterHandle(dc, split, pal, true, active)
	hit := split
	if hit.Right-hit.Left < d.px(18) {
		mid := (hit.Left + hit.Right) / 2
		hit.Left, hit.Right = mid-d.px(9), mid+d.px(9)
	}
	d.hits.addFocus(hit, act("api-splitter", "", 0), "拖动调整请求/响应比例")
}

func (d *nativeWindow) apiDetailsRect(r wapi.RECT) wapi.RECT {
	// G-v5：页头已移除，详情面板覆盖工作区整高右列。
	r.Left = r.Right - min(d.px(300), (r.Right-r.Left)/4)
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
	line := func(label, value string) {
		w := r.Right - r.Left - px(28)
		p.textLeft(dc, box(r.Left+px(14), y, w, px(26)), p.table, pal.Text2, label)
		p.textRight(dc, box(r.Left+px(14), y, w, px(26)), p.tableMono, pal.Text, value)
		y += px(26)
	}
	api := &d.app.api
	if env := api.activeEnvironment(); env != nil {
		line("环境", env.name)
	}
	line("认证", authStateLabel(api))
	if spec := api.activeRequestSpec(); spec != nil {
		line("请求摘要", apiRequestSummary(*spec))
	}
	// Present response metadata only. URLs, headers and secret values stay
	// behind their existing masked fields in the main request and response.
	resp := api.response
	if resp == nil || resp.code == 0 || api.pending {
		p.textLeft(dc, box(r.Left+px(14), y, r.Right-r.Left-px(28), px(24)), p.table, pal.Text3, "暂无响应计时")
		return
	}
	y += px(8)
	p.hLine(dc, r.Left+px(14), y, r.Right-r.Left-px(28), pal.Border)
	y += px(8)
	line("总耗时", fmt.Sprintf("%d ms", resp.elapsed.Milliseconds()))
	for _, timing := range resp.phases {
		line(timing.label, fmt.Sprintf("%d ms", timing.ms))
	}
	if resp.tls != "" {
		line("TLS", resp.tls)
	}
	_ = c
}

// paintAPISidebar 绘制集合/历史/环境侧栏与集合树。
// 令牌、图标按钮、搜索框、滚动条与页签全部复用 SQL 对象浏览器（v4Panel）。
func (d *nativeWindow) paintAPISidebar(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.v4Panel()
	api := &d.app.api
	p.fillRect(dc, r, pal.Surface)
	p.vLine(dc, r.Right-1, r.Top, r.Bottom-r.Top, pal.Border)

	// 顶部标题栏与 SQL 对象浏览器一致：短蓝竖标 + 标题 + 刷新/新建。
	headerH := px(v4HeaderH)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), pal.Surface2)
	p.hLine(dc, r.Left, r.Top+headerH-1, r.Right-r.Left, pal.Border)
	bar := box(r.Left+px(14), r.Top+(headerH-px(11))/2, px(3), px(11))
	aaFillRoundRect(dc, p, bar, px(2), pal.Accent)
	d.v4TextLeft(dc, box(bar.Right+px(8), r.Top, r.Right-bar.Right-px(124), headerH), p.panelTitle, pal.Text2, "API 集合")
	addR := box(r.Right-px(10)-px(24), r.Top+(headerH-px(24))/2, px(24), px(24))
	refR := box(addR.Left-px(6)-px(24), addR.Top, px(24), px(24))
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

	// 三段式：标题行 → 搜索框 → 集合树（与 SQL 相同的搜索盒与留白）。
	searchR := box(r.Left+px(v4SearchPadH), r.Top+headerH+px(v4SearchPadV),
		r.Right-r.Left-px(2*v4SearchPadH), px(v4SearchH))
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
		p.textCenter(dc, box(content.Left, midY-px(6), content.Right-content.Left, px(20)), p.status, pal.Text3, "没有匹配的集合或请求")
	}
	api.apiHoverName = ""
	for _, node := range treeNodes {
		indent := px(16) * int32(node.depth)
		if node.reqIdx >= 0 {
			coll := api.collections[api.findCollectionIndex(node.collID)]
			req := coll.reqs[node.reqIdx]
			rr := box(content.Left+px(v4IndentBase)+indent, y, content.Right-content.Left-px(v4IndentBase)-indent, px(v4ItemRowH))
			sel := api.activeColl == api.findCollectionIndex(node.collID) && api.activeReq == node.reqIdx
			if sel {
				aaFillRoundRect(dc, p, rr, px(6), pal.AccentSoft)
			} else if d.hoverIn(rr) {
				aaFillRoundRect(dc, p, rr, px(6), pal.Surface3)
			}
			methodColor := apiMethodColor(c, req.method)
			d.v4TextLeft(dc, box(rr.Left+px(8)-api.sidebarScrollX, rr.Top, px(44), rr.Bottom-rr.Top), p.status, methodColor, req.method)
			selectR := rr
			if sel && !api.pending && api.unavailable == "" && rr.Right-rr.Left >= px(130) {
				dupR := box(rr.Right-px(50), rr.Top+px(3), px(46), px(24))
				selectR.Right = dupR.Left - px(2)
				drawSecondaryButton(dc, p, c, dupR, "复制", true, d.hoverIn(dupR))
				addVisibleHit(dupR, act2("api-req-duplicate", coll.id, req.id), "复制请求")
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
		collR := box(content.Left+indent, y, content.Right-content.Left-indent, px(v4TreeRowH))
		hovered := d.hoverIn(collR)
		if ci == api.activeColl && api.activeReq < 0 {
			aaFillRoundRect(dc, p, collR, px(6), pal.AccentSoft)
		} else if hovered {
			aaFillRoundRect(dc, p, collR, px(6), pal.Surface3)
		}
		expanded := api.collectionExpanded(ci)
		chev := box(collR.Left+px(8), collR.Top+(collR.Bottom-collR.Top-px(14))/2, px(14), px(14))
		v4Chevron(dc, chev, expanded, pal.Text3)
		folderR := box(chev.Right+px(7), collR.Top+(collR.Bottom-collR.Top-px(14))/2, px(14), px(14))
		drawFolderGlyph(dc, p, folderR, pal.Orange)
		nameX := folderR.Right + px(7) - api.sidebarScrollX
		nameR := box(nameX, collR.Top, collR.Right-nameX-px(48), collR.Bottom-collR.Top)
		d.v4TextLeft(dc, nameR, p.status, pal.Text, coll.name)
		v4CountPillAt(d, dc, collR, collR.Top+(collR.Bottom-collR.Top-px(16))/2, int64(len(coll.reqs)), pal)
		if hovered && textWidth(dc, p.status, coll.name) > nameR.Right-nameR.Left {
			api.apiHoverName, api.apiHoverRect = coll.name, box(collR.Left, collR.Bottom, r.Right-r.Left-px(16), px(24))
		}
		selectR := box(chev.Right, collR.Top, collR.Right-chev.Right, collR.Bottom)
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
		y += px(v4TreeRowH)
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
	if len(entries) == 0 {
		drawEmptyState(dc, p, c, content, "暂无请求历史", "发送过的请求会保留在当前会话。")
		return
	}
	rowH := px(v4ItemRowH)
	y := content.Top - api.historyScroll
	visible := 0
	for i, e := range entries {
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
	api.historyScrollLimit = max(0, int32(len(entries))*rowH-(content.Bottom-content.Top))
	api.historyScroll = min(max(0, api.historyScroll), api.historyScrollLimit)
	_ = visible
}

// paintAPIEnvTab 绘制「环境」页签：环境列表 + 当前环境的变量表。
// 变量视图来自 buildEnvVarViews（公开可预览、受保护遮蔽、缺失标记）。
func (d *nativeWindow) paintAPIEnvTab(dc uintptr, content wapi.RECT, pal v4Palette) {
	p, c, px := d.painter, d.painter.col(), d.px
	api := &d.app.api
	y := content.Top
	rowH := px(v4ItemRowH)
	for i, env := range api.environments {
		row := box(content.Left, y, content.Right-content.Left, rowH)
		if i == api.activeEnv {
			aaFillRoundRect(dc, p, row, px(6), pal.AccentSoft)
		} else if d.hoverIn(row) {
			aaFillRoundRect(dc, p, row, px(6), pal.Surface3)
		}
		iconR := box(row.Left+px(9), row.Top+(rowH-px(13))/2, px(13), px(13))
		v4DatabaseIcon(dc, iconR, pal.Text3)
		d.v4TextLeft(dc, box(iconR.Right+px(6), row.Top, row.Right-iconR.Right-px(34), rowH), p.status, pal.Text, env.name)
		v4CountPillAt(d, dc, row, row.Top+(rowH-px(16))/2, int64(len(env.vars)), pal)
		d.hits.addFocus(row, act("api-env-pick", "", i), "切换环境 "+env.name)
		y += rowH
	}
	env := api.activeEnvironment()
	if env == nil {
		return
	}
	y += px(6)
	p.hLine(dc, content.Left, y, content.Right-content.Left, pal.Border)
	y += px(6)
	_, missing := api.resolveAPIVars(api.url)
	views := buildEnvVarViews(env, missing)
	if len(views) == 0 {
		p.textLeft(dc, box(content.Left+px(8), y, content.Right-content.Left-px(16), px(22)), p.status, pal.Text3, "该环境暂无变量")
		return
	}
	keyW := (content.Right - content.Left) * 2 / 5
	for _, v := range views {
		if y+px(22) > content.Bottom {
			break
		}
		keyR := box(content.Left+px(8), y, keyW-px(12), px(22))
		d.v4TextLeft(dc, keyR, p.code, pal.Text2, v.key)
		valR := box(content.Left+keyW, y, content.Right-content.Left-keyW-px(8), px(22))
		ink := pal.Text
		if v.secret {
			ink = pal.Orange
		} else if v.missing {
			ink = c.Danger
		}
		d.v4TextLeft(dc, valR, p.code, ink, v.shown)
		if v.missing {
			badge := box(valR.Right-px(40), y+px(2), px(40), px(18))
			drawMiniBadge(dc, p, c, badge, "缺失", c.Danger)
		} else if v.secret {
			badge := box(valR.Right-px(52), y+px(2), px(52), px(18))
			drawMiniBadge(dc, p, c, badge, "受保护", c.Warning)
		}
		y += px(22)
	}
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
	p.fillRect(dc, r, pal.Surface)
	// 紧凑活动请求行（G-v5：方法/URL/发送或取消/保存 单行，无页头）
	methodR, urlR, sendR, saveR := apiRequestRowRects(r, px)
	api.methodAnchor = methodR
	drawSelect(dc, p, c, methodR, api.method, api.pending, d.hoverIn(methodR))
	d.hits.addFocus(methodR, act("api-method", "", 0), "HTTP 方法")
	border := c.Border
	if api.editField == "url" {
		border = c.Accent
	}
	if urlR.Right > urlR.Left {
		p.roundRect(dc, urlR, px(radiusControl), c.Canvas)
		p.roundFrame(dc, urlR, px(radiusControl), border, condI32(api.editField == "url", 2, 1))
		textRect := inset(urlR, px(10), 0)
		d.apiURL = d.measureAPIURL(dc, textRect)
		text := d.apiURL.text
		if preedit := d.compositionText("api-url"); preedit != "" {
			runes := []rune(text)
			offset := min(max(0, int(api.urlCaret)-d.apiURL.start), len(runes))
			text = string(runes[:offset]) + preedit + string(runes[offset:])
		}
		// URL 为空且未进入编辑：显示灰色占位提示。
		if text == "" && api.editField != "url" && d.compositionText("api-url") == "" {
			p.textLeft(dc, textRect, p.code, c.Muted, "输入请求 URL，例如 https://api.example.com/v1/users")
		} else {
			p.textLeft(dc, textRect, p.code, c.Text, text)
		}
		if api.editField == "url" {
			caretRel := int(api.urlCaret) - d.apiURL.start
			caretX := textRect.Left + urlCaretX(dc, p.code, d.apiURL.text, caretRel) + px(1)
			if caretX < urlR.Right-px(8) {
				caretY := (urlR.Top + urlR.Bottom) / 2
				p.vLine(dc, caretX, caretY-px(8), px(16), c.Accent)
			}
		}
		d.hits.addFocus(urlR, act("api-url", "", 0), "请求 URL")
	}
	// 发送或取消：请求进行中同一按钮切换为「取消」，不再重复画取消。
	if api.pending {
		drawSecondaryButton(dc, p, c, sendR, "取消", true, d.hoverIn(sendR))
		d.hits.addFocus(sendR, act("api-cancel", "", 0), "取消请求")
	} else {
		disabled := api.unavailable != ""
		bg := c.Primary
		if disabled {
			bg = c.DisabledBg
		}
		p.roundRect(dc, sendR, px(radiusControl), bg)
		p.textCenter(dc, sendR, p.bodyStrong, cond(disabled, c.DisabledText, c.PrimaryText), "发送")
		if !disabled {
			d.hits.addFocus(sendR, act("api-send", "", 0), "发送请求")
		}
	}
	// 保存请求：始终可点击；字段与基准快照不一致时高亮（点亮）提示有未保存修改。
	dirty := d.apiActiveDirty()
	if saveR.Right > saveR.Left {
		if dirty && api.unavailable == "" {
			p.roundRect(dc, saveR, px(radiusControl), pal.AccentSoft)
			p.roundFrame(dc, saveR, px(radiusControl), pal.Accent, 1)
			p.textCenter(dc, saveR, p.bodyStrong, pal.Accent, "保存")
		} else {
			drawSecondaryButton(dc, p, c, saveR, "保存", api.unavailable == "", d.hoverIn(saveR))
		}
		if api.unavailable == "" && api.activeRequestSpec() != nil {
			d.hits.addFocus(saveR, act("api-req-save", "", 0), "保存请求")
		}
	}

	// 子标签：参数 / 请求头 / 请求体；认证、超时、cURL 并入同一工具基线。
	ty := max(methodR.Bottom, urlR.Bottom) + px(10)
	tabs := []string{"参数", "请求头", "请求体", "断言"}
	authLabel := map[string]string{"none": "无认证", "bearer": "Bearer", "basic": "Basic", "apikey": "API Key"}[api.authStyle]
	// 右侧已带锁头图标，去掉冗余「认证: 」前缀，仅显示方式短名，确保常规宽度完整显示。
	authText := authLabel
	authW := max(px(96), d.apiLightSelectWidth(dc, authText, apiLightIconAuth))
	authR := box(r.Right-authW, ty, authW, px(30))
	// 超时与 cURL 的定位统一走 apiToolbarRects（超时优先保留，cURL 仅在空间不足时撤下）。
	timeoutText := timeoutLabelForSec(apiTimeoutSec(api))
	timeoutR, curlR := apiToolbarRects(r, authR, timeoutText, func(text string, pad int32) int32 {
		return max(px(pad), textWidth(dc, p.body, text)+px(pad))
	})
	// cURL 操作改为轻量无底框文案按钮，消除「导入cURL / cURL」的文案歧义。
	if curlR.Right > curlR.Left {
		d.drawAPIGhostButton(dc, curlR, "复制 cURL", apiGhostButtonStyle{
			hover: d.hoverIn(curlR), disabled: api.pending,
		})
		if !api.pending {
			d.hits.addFocus(curlR, act("api-curl-copy", "", 0), "复制为 cURL（不含受保护头与凭据）")
		}
	}
	// 导入 cURL 文本（生成独立草稿，不自动发送）。
	impBase := curlR
	if impBase.Right <= impBase.Left {
		impBase = timeoutR
	}
	impW := max(px(72), textWidth(dc, p.body, "导入 cURL")+px(16))
	impR := box(impBase.Left-px(4)-impW, ty, impW, px(30))
	if impBase.Right > impBase.Left && impR.Left-r.Left >= px(150) {
		d.drawAPIGhostButton(dc, impR, "导入 cURL", apiGhostButtonStyle{
			hover: d.hoverIn(impR), disabled: api.pending,
		})
		if !api.pending {
			d.hits.addFocus(impR, act("api-curl-import", "", 0), "从 cURL 文本导入为草稿")
		}
	}
	if timeoutR.Right > timeoutR.Left {
		api.timeoutAnchor = timeoutR
		d.drawAPILightSelect(dc, timeoutR, timeoutText, apiLightIconClock, api.pending, d.hoverIn(timeoutR))
		if !api.pending {
			d.hits.addFocus(timeoutR, act("api-timeout", "", 0), "请求超时")
		}
	}
	tx := r.Left
	for i, name := range tabs {
		remaining := int32(len(tabs) - i)
		rightEdge := authR.Left - px(8)
		if timeoutR.Right > timeoutR.Left {
			rightEdge = timeoutR.Left - px(8)
		}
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
	p.hLine(dc, r.Left, ty+px(30), r.Right-r.Left, c.Border)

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
		// G85 · 参数：键/值两列表格（与请求头同构），长值省略，行距 30。
		headerH := px(26)
		p.fillRect(dc, box(bodyR.Left, bodyR.Top, bodyR.Right-bodyR.Left, headerH), c.Raised)
		p.textLeft(dc, box(bodyR.Left+px(8), bodyR.Top, (bodyR.Right-bodyR.Left)/2, headerH), p.tableHead, c.Muted, "键")
		p.textLeft(dc, box(bodyR.Left+(bodyR.Right-bodyR.Left)/2, bodyR.Top, (bodyR.Right-bodyR.Left)/2-px(8), headerH), p.tableHead, c.Muted, "值")
		yy := bodyR.Top + headerH
		params := apiParseParams(api.url)
		first, last := d.apiEditWindow(bodyR, len(params), 0)
		if len(params) == 0 {
			p.textLeft(dc, box(bodyR.Left+px(8), yy, bodyR.Right-bodyR.Left-px(16), px(20)), p.table, c.Muted, "（无查询参数）")
		}
		for pi := first; pi < last; pi++ {
			kv := params[pi]
			rowR := box(bodyR.Left, yy, bodyR.Right-bodyR.Left-px(64), px(30))
			keyW := (rowR.Right - rowR.Left) / 2
			// 长值省略：由 textLeft 按 GDI 裁剪；键列用 code 字体、值列 Muted。
			kR := inset(box(rowR.Left, yy, keyW, px(30)), px(8), 0)
			vR := inset(box(rowR.Left+keyW, yy, rowR.Right-rowR.Left-keyW-px(8), px(30)), px(8), 0)
			kb := api.editField == "pkey" && api.editHeader == pi
			vb := api.editField == "pval" && api.editHeader == pi
			// 键/值单元格统一清晰描边（此前值列无边框看不出可输入），空值显示灰色占位。
			keyBox := box(rowR.Left, yy+px(2), keyW, px(26))
			valBox := box(rowR.Left+keyW, yy+px(2), rowR.Right-rowR.Left-keyW-px(8), px(26))
			p.roundFrame(dc, keyBox, px(4), condU32(kb, c.Accent, c.Border), condI32(kb, 2, 1))
			p.roundFrame(dc, valBox, px(4), condU32(vb, c.Accent, c.Border), condI32(vb, 2, 1))
			kInk := c.Text
			if kv.key == "" {
				kInk = c.Muted
			} else if kb {
				kInk = c.Accent
			}
			vInk := c.Muted
			if kv.value != "" {
				vInk = c.Text
			}
			if vb {
				vInk = c.Accent
			}
			kShown := kv.key
			if kShown == "" {
				kShown = "键"
			}
			vShown := kv.value
			if vShown == "" {
				vShown = "值"
			}
			p.textLeft(dc, kR, p.code, kInk, kShown)
			p.textLeft(dc, vR, p.code, vInk, vShown)
			d.hits.addFocus(kR, act("api-pkey", "", pi), "参数键 "+kv.key)
			d.hits.addFocus(vR, act("api-pval", "", pi), "参数值 "+kv.key)
			delR := box(bodyR.Right-px(58), yy+px(3), px(26), px(24))
			drawSecondaryButton(dc, p, c, delR, "删", true, d.hoverIn(delR))
			d.hits.addFocus(delR, act("api-pdel", "", pi), "删除参数 "+kv.key)
			p.hLine(dc, rowR.Left, yy+px(30)-1, rowR.Right-rowR.Left, c.Border)
			yy += px(30)
		}
		d.paintAPIEditFooter(dc, bodyR, first, last, len(params), false)
	case 1:
		// 请求头：可编辑键值对
		d.paintAPIHeaders(dc, bodyR)
	case 2:
		border := c.Border
		if api.editField == "body" {
			border = c.Accent
		}
		p.roundRect(dc, bodyR, px(radiusControl), c.Canvas)
		p.roundFrame(dc, bodyR, px(radiusControl), border, condI32(api.editField == "body", 2, 1))
		toolH := px(26)
		innerBody := inset(bodyR, px(10), px(8))
		// 体类型下拉（无/JSON/Raw/表单/multipart）。
		typeW := px(92)
		typeR := box(innerBody.Left, innerBody.Top, typeW, px(22))
		api.bodyTypeAnchor = typeR
		drawSelect(dc, p, c, typeR, apiBodyKindLabel(normalizeAPIBodyKind(api.bodyType)), api.pending, d.hoverIn(typeR))
		d.hits.addFocus(typeR, act("api-body-type", "", 0), "请求体类型")
		formatR := box(typeR.Right+px(6), innerBody.Top, px(64), px(22))
		drawSecondaryButton(dc, p, c, formatR, "格式化", true, d.hoverIn(formatR))
		d.hits.addFocus(formatR, act("api-body-format", "", 0), "格式化请求体 JSON")
		minR := box(formatR.Right+px(6), innerBody.Top, px(52), px(22))
		drawSecondaryButton(dc, p, c, minR, "压缩", true, d.hoverIn(minR))
		d.hits.addFocus(minR, act("api-body-minify", "", 0), "压缩请求体 JSON")
		lineR := box(minR.Right+px(6), innerBody.Top, px(52), px(22))
		drawSecondaryButton(dc, p, c, lineR, "行号", api.bodyLineNo, d.hoverIn(lineR))
		d.hits.addFocus(lineR, act("api-body-lineno", "", 0), "请求体行号")
		wrapR := box(lineR.Right+px(6), innerBody.Top, px(52), px(22))
		drawSecondaryButton(dc, p, c, wrapR, "换行", api.bodyWrap, d.hoverIn(wrapR))
		d.hits.addFocus(wrapR, act("api-body-wrap", "", 0), "请求体自动换行")
		codeR := box(innerBody.Left, innerBody.Top+toolH, innerBody.Right-innerBody.Left, innerBody.Bottom-innerBody.Top-toolH)
		drawAPIJSONCodeBlock(d, dc, p, c, codeR, api.body, 0, api.bodyLineNo, api.bodyWrap)
		d.hits.addFocus(codeR, act("api-body", "", 0), "请求体")
	case 3:
		d.paintAPIAsserts(dc, bodyR)
	}
}

// paintAPIHeaders 绘制可编辑请求头列表。
func (d *nativeWindow) paintAPIHeaders(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	api := &d.app.api
	headerH := px(26)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), c.Raised)
	p.textLeft(dc, box(r.Left+px(8), r.Top, (r.Right-r.Left)/2, headerH), p.tableHead, c.Muted, "键")
	p.textLeft(dc, box(r.Left+(r.Right-r.Left)/2, r.Top, (r.Right-r.Left)/2-px(8), headerH), p.tableHead, c.Muted, "值")
	y := r.Top + headerH
	first, last := d.apiEditWindow(r, len(api.headers), 1)
	for i := first; i < last; i++ {
		h := api.headers[i]
		width := r.Right - r.Left - px(36)
		keyR := box(r.Left, y, width/2, px(30))
		valR := box(keyR.Right, y, width-width/2, px(30))
		for _, cell := range []struct {
			rect  wapi.RECT
			field string
			val   string
		}{{keyR, "hkey", h.key}, {valR, "hval", h.value}} {
			border := c.Border
			if api.editField == cell.field && api.editHeader == i {
				border = c.Accent
			}
			p.roundFrame(dc, cell.rect, 0, border, 1)
			shown := cell.val
			ink := c.Text
			if cell.field == "hval" && isProtectedAPIHeader(h) {
				shown = maskedValue(shown)
			}
			if shown == "" {
				// 空值占位（键列「键」、值列「值」），让输入区可辨认。
				if cell.field == "hkey" {
					shown = "键"
				} else {
					shown = "值"
				}
				ink = c.Muted
			}
			p.textLeft(dc, inset(cell.rect, px(8), 0), p.code, ink, shown)
		}
		// G85：受保护头标签（层级明确：遮蔽值 + 显式标记）。
		if isProtectedAPIHeader(h) {
			drawMiniBadge(dc, p, c, box(valR.Right-px(64), valR.Top+px(4), px(58), px(20)), "受保护", c.Warning)
		}
		d.hits.addFocus(keyR, act("api-hkey", "", i), "请求头键")
		d.hits.addFocus(valR, act("api-hval", "", i), "请求头值")
		delR := box(valR.Right+px(4), y+px(3), px(26), px(24))
		drawSecondaryButton(dc, p, c, delR, "删", true, d.hoverIn(delR))
		d.hits.addFocus(delR, act("api-hdel", "", i), "删除请求头")
		y += px(30)
	}
	d.paintAPIEditFooter(dc, r, first, last, len(api.headers), true)
}

func (d *nativeWindow) apiEditWindow(r wapi.RECT, count, tab int) (int, int) {
	space := r.Bottom - r.Top - d.px(60)
	capacity := max(1, int(space/d.px(30)))
	first := min(max(0, count-capacity), max(0, d.app.api.requestRowFirst[tab]))
	d.app.api.requestRowFirst[tab] = first
	return first, min(count, first+capacity)
}

func (d *nativeWindow) paintAPIEditFooter(dc uintptr, r wapi.RECT, first, last, count int, headers bool) {
	p, c, px := d.painter, d.painter.col(), d.px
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
	drawSecondaryButton(dc, p, c, add, label, true, d.hoverIn(add))
	d.hits.addFocus(add, act(kind, "", 0), label)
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
			drawSecondaryButton(dc, p, c, btn, button.label, true, d.hoverIn(btn))
			d.hits.addFocus(btn, action{kind: "api-edit-page", b: group, n: button.dir * pageSize}, button.label)
		}
	}
}

// paintAPIResponse 绘制右侧响应区（卡片与 SQL 结果卡同源：wsCard + clipRoundRect）。
func (d *nativeWindow) paintAPIResponse(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	api := &d.app.api
	d.wsCard(dc, r, pal)
	restore := clipRoundRect(dc, r, d.px(10))
	defer restore()
	inner := inset(r, px(14), px(10))
	// 标题 + 状态
	statusY := inner.Top
	d.v4TextLeft(dc, box(inner.Left, inner.Top, px(80), px(22)), p.panelTitle, pal.Text, "响应")
	resp := api.response
	// 元数据（状态码胶囊 + 耗时 + 体积）合并到「响应」标题同一行右侧，移除冗余内部底栏。
	if resp != nil && api.sent && !api.pending {
		if resp.err != "" {
			w := min(px(160), inner.Right-inner.Left-px(56))
			drawMiniBadge(dc, p, c, box(inner.Right-w, inner.Top, w, px(20)), errBadgeLabel(resp), c.Danger)
		} else {
			meta := fmt.Sprintf("%d ms · %s", resp.elapsed.Milliseconds(), formatBytesI(resp.bodyBytes()))
			metaW := textWidth(dc, p.status, meta)
			metaR := box(inner.Right-metaW, inner.Top, metaW, px(22))
			p.textLeft(dc, metaR, p.status, pal.Text2, meta)
			badgeW := px(64)
			badgeR := box(metaR.Left-px(10)-badgeW, inner.Top, badgeW, px(20))
			drawMiniBadge(dc, p, c, badgeR, resp.status, statusCodeColor(c, resp.code))
		}
	}
	// 响应子标签与结果工具栏同一行，右侧按钮优先紧凑排布。
	ty := statusY + px(26)
	detLabel := "详情"
	detFocus := "响应详情"
	if api.detailsOpen {
		detLabel = "收起"
		detFocus = "收起响应详情"
	}
	respButtons := []struct {
		label  string
		kind   string
		focus  string
		active bool
	}{
		{detLabel, "api-details", detFocus, api.detailsOpen},
		{"导出", "api-resp-export", "导出响应正文", false},
		{"复制", "api-resp-copy", "复制响应正文", false},
		{"压缩", "api-resp-minify", "压缩响应 JSON", false},
		{"换行", "api-resp-wrap", "响应自动换行", api.respWrap},
		{"行号", "api-resp-lineno", "响应行号", api.respLineNo},
		{"格式化", "api-resp-format", "格式化响应 JSON", api.respPretty},
		{"查找", "api-resp-find-open", "在响应正文中查找", api.respFindOpen},
	}
	if inner.Right-inner.Left < px(400) {
		// 窄响应区优先收纳低频的换行/行号，保证正文页签与工具条不重叠。
		respButtons = []struct {
			label  string
			kind   string
			focus  string
			active bool
		}{
			{detLabel, "api-details", detFocus, api.detailsOpen},
			{"导出", "api-resp-export", "导出响应正文", false},
			{"复制", "api-resp-copy", "复制响应正文", false},
			{"压缩", "api-resp-minify", "压缩响应 JSON", false},
			{"格式化", "api-resp-format", "格式化响应 JSON", api.respPretty},
			{"查找", "api-resp-find-open", "在响应正文中查找", api.respFindOpen},
		}
	}
	// 响应工具栏：轻量文字按钮 + 竖线分组，替代 8 个等权灰底方块。
	// 分组：查找 / 复制 / 导出 | 格式化 / 压缩 | 行号 / 换行 / 详情。
	groupOf := map[string]int{
		"api-resp-find-open": 0, "api-resp-copy": 0, "api-resp-export": 0,
		"api-resp-format": 1, "api-resp-minify": 1,
		"api-resp-lineno": 2, "api-resp-wrap": 2, "api-details": 2,
	}
	hasResp := resp != nil && api.sent && !api.pending
	sepW := px(9)
	measureSet := func(set []struct {
		label  string
		kind   string
		focus  string
		active bool
	}) (need int32, groups int) {
		for _, btn := range set {
			need += max(px(34), textWidth(dc, p.status, btn.label)+px(14))
		}
		for i := 1; i < len(set); i++ {
			if groupOf[set[i].kind] != groupOf[set[i-1].kind] {
				groups++
			}
		}
		return
	}
	avail := inner.Right - inner.Left - px(120)
	needW, groups := measureSet(respButtons)
	showSeparators := true
	if needW+int32(groups)*sepW > avail {
		// 空间不足：先放弃分组竖线（分组语义仍由顺序体现），不删任何操作入口。
		showSeparators = false
	}
	if needW > avail {
		// 仍然放不下：退到窄窗安全子集（保留查找/复制/导出/格式化/压缩/详情，
		// 仅收缩低频开关行号与换行），绝不丢失「复制」等核心操作。
		safe := respButtons[:0:0]
		for _, btn := range respButtons {
			switch btn.kind {
			case "api-resp-lineno", "api-resp-wrap":
				continue
			default:
				safe = append(safe, btn)
			}
		}
		respButtons = safe
		needW, groups = measureSet(respButtons)
	}
	// 详情抽屉展开致响应区变窄：优先完整保留 查找/复制/详情 三个核心按钮，
	// 其余折叠为溢出菜单 ···，确保最右「详情」完整可见不被裁切。
	showOverflow := false
	if needW > avail || inner.Right-inner.Left < px(360) {
		keep := map[string]bool{"api-resp-find-open": true, "api-resp-copy": true, "api-details": true}
		core := respButtons[:0:0]
		extraCount := 0
		for _, btn := range respButtons {
			if keep[btn.kind] {
				core = append(core, btn)
			} else {
				extraCount++
			}
		}
		if extraCount > 0 {
			respButtons = core
			showOverflow = true
			needW, groups = measureSet(respButtons)
			needW += px(30) // 溢出菜单占位
		}
	}
	sepTotal := int32(0)
	if showSeparators {
		sepTotal = int32(groups) * sepW
	}
	btnW := min(px(52), max(px(30), (avail-sepTotal)/int32(len(respButtons))))
	btnX := inner.Right - btnW
	var detHit wapi.RECT
	prevGroup := -1
	// 从右往左布局，分组竖线画在组之间。
	for i := len(respButtons) - 1; i >= 0; i-- {
		btn := respButtons[i]
		g := groupOf[btn.kind]
		rr := box(btnX, ty, btnW, px(26))
		disabled := !hasResp && btn.kind != "api-resp-find-open"
		d.drawAPIGhostButton(dc, rr, btn.label, apiGhostButtonStyle{
			hover:    d.hoverIn(rr),
			active:   btn.active,
			disabled: disabled,
		})
		if btn.kind == "api-details" {
			detHit = rr
		} else if !disabled {
			d.hits.addFocus(rr, act(btn.kind, "", 0), btn.focus)
		}
		btnX -= btnW
		if showSeparators && i > 0 && groupOf[respButtons[i-1].kind] != g {
			d.drawAPIToolbarSeparator(dc, btnX-sepW/2, ty, ty+px(26))
			btnX -= sepW
		}
		prevGroup = g
	}
	_ = prevGroup
	// 溢出菜单 ···：详情抽屉展开空间不足时，收起导出/格式化/压缩到此菜单。
	if showOverflow {
		ovR := box(btnX, ty, px(30), px(26))
		api.respOverflowAnchor = ovR
		d.drawAPIGhostButton(dc, ovR, "···", apiGhostButtonStyle{hover: d.hoverIn(ovR), disabled: !hasResp})
		if hasResp {
			d.hits.addFocus(ovR, act("api-resp-overflow", "", 0), "更多响应操作")
		}
		btnX -= px(30)
	}
	tabsRight := btnX + btnW - px(2)
	tx := inner.Left
	for i, name := range []string{"正文", "响应头"} {
		remaining := int32(2 - i)
		w := max(px(40), min(textWidth(dc, p.body, name)+px(26), (tabsRight-tx-px(4)*remaining)/remaining))
		tr := box(tx, ty, w, px(26))
		if i == api.respTab {
			p.hLine(dc, tr.Left+px(6), tr.Bottom-px(1), tr.Right-tr.Left-px(12), pal.Accent)
			p.textCenter(dc, tr, p.bodyStrong, pal.Accent, name)
		} else {
			p.textCenter(dc, tr, p.body, pal.Text2, name)
		}
		d.hits.addFocus(tr, act("api-resptab", "", i), name)
		tx = tr.Right + px(4)
	}
	bodyTop := ty + px(30)
	if resp != nil && !api.pending && inner.Right-inner.Left >= px(72) && inner.Bottom-bodyTop >= px(26) {
		clearR := box(inner.Right-px(64), bodyTop, px(64), px(24))
		drawSecondaryButton(dc, p, c, clearR, "清空", true, d.hoverIn(clearR))
		d.hits.addFocus(clearR, act("api-response-clear", "", 0), "清空响应")
		p.textLeft(dc, box(inner.Left, bodyTop, clearR.Left-inner.Left-px(6), px(24)), p.status, pal.Text2, api.visibleAPIComparison())
		bodyTop += px(26)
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
		drawEmptyState(dc, p, c, bodyR, "等待发送请求", "检查请求参数与环境变量后发送。")
	case resp.err != "":
		drawEmptyState(dc, p, c, bodyR, "请求失败", resp.err)
	case api.respTab == 1:
		d.paintResponseHeaders(dc, bodyR, resp)
	default:
		p.roundRect(dc, bodyR, px(radiusControl), pal.Surface)
		p.roundFrame(dc, bodyR, px(radiusControl), pal.Border, 1)
		codeR := inset(bodyR, px(10), px(8))
		rows := apiCodeRows(d, dc, p, codeR, resp.body, api.respWrap)
		lines := len(rows)
		visible := max(1, int((bodyR.Bottom-bodyR.Top-px(16))/px(18)))
		// 文档变了（重新发送/格式化/压缩）就重算匹配，避免高亮落在旧偏移上。
		if apiFindText(api) != api.respFindDoc {
			d.apiFindRefresh()
		}
		api.respScrollLimit = max(0, lines-visible)
		if api.respFindReveal {
			api.respFindReveal = false
			api.respScroll = apiFindScrollFor(api.respScroll, apiFindRevealRow(api, rows), visible)
		}
		if api.respScroll > api.respScrollLimit {
			api.respScroll = api.respScrollLimit
		}
		if api.respScroll < 0 {
			api.respScroll = 0
		}
		drawAPIJSONCodeRows(d, dc, p, c, codeR, resp.body, rows, api.respScroll, api.respLineNo,
			func(start, end int) []apiCodeRange { return apiFindRowRanges(api, start, end) })
		if api.respScrollLimit > 0 {
			track := box(bodyR.Right-px(8), bodyR.Top+px(4), px(6), bodyR.Bottom-bodyR.Top-px(8))
			aaFillRoundRect(dc, p, track, px(3), pal.Surface3)
			thumbH := max(px(24), int32(int64(track.Bottom-track.Top)*int64(visible)/int64(lines)))
			thumbY := track.Top + int32(int64(track.Bottom-track.Top-thumbH)*int64(api.respScroll)/int64(api.respScrollLimit))
			v4pal := d.v4Panel()
			aaFillRoundRect(dc, p, box(track.Left, thumbY, px(6), thumbH), px(3), v4SlimThumbColor(v4pal, d.app.theme.dark, false, d.hoverIn(track)))
			d.hits.addFocus(track, act("api-resp-sb-v", "", 0), "响应正文滚动")
		}
		if resp.truncate {
			note := box(bodyR.Right-px(180), bodyR.Bottom-px(22), px(170), px(18))
			p.roundRect(dc, note, px(9), c.WarningBg)
			p.textCenter(dc, note, p.status, c.Warning, fmt.Sprintf("正文已截断 · %s", formatBytesI(resp.total)))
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
	statusW := px(52)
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
		p.textLeft(dc, textR, p.status, pal.Text, objectSearchVisibleTail(dc, p.status, text, textR.Right-textR.Left))
	}
	d.hits.addFocus(field, act("api-resp-find", "", 0), "在响应正文中查找")
	api.respFindAnchor = field

	has := len(api.respFindMatches) > 0
	statusColor := pal.Text3
	if api.respFindQuery != "" && !has {
		statusColor = pal.RedHard
	}
	p.textRight(dc, statusR, p.status, statusColor, status)

	drawSecondaryButton(dc, p, d.painter.col(), caseR, "Aa", true, d.hoverIn(caseR))
	if api.respFindCase {
		p.roundFrame(dc, caseR, px(radiusControl), d.painter.col().Accent, 1)
	}
	d.hits.addFocus(caseR, act("api-resp-find-case", "", 0), "切换大小写敏感")
	drawSecondaryButton(dc, p, d.painter.col(), prevR, "上一个", has, d.hoverIn(prevR))
	d.hits.addFocus(prevR, act("api-resp-find-prev", "", 0), "上一个匹配")
	drawSecondaryButton(dc, p, d.painter.col(), nextR, "下一个", has, d.hoverIn(nextR))
	d.hits.addFocus(nextR, act("api-resp-find-next", "", 0), "下一个匹配")
	drawSecondaryButton(dc, p, d.painter.col(), closeR, "关闭", true, d.hoverIn(closeR))
	d.hits.addFocus(closeR, act("api-resp-find-close", "", 0), "关闭查找")
}

// paintAPIResponseFooter 绘制响应卡底部统计条（与 SQL wsFooter 同构）。
func (d *nativeWindow) paintAPIResponseFooter(dc uintptr, r wapi.RECT, resp *apiResponse, pal wsPalette) {
	p, px := d.painter, d.px
	p.fillRect(dc, r, pal.Surface2)
	p.hLine(dc, r.Left, r.Top, r.Right-r.Left, pal.Border)
	left := "就绪 · 暂无响应"
	if resp != nil && resp.err == "" {
		left = fmt.Sprintf("%s · %d 行 · %s", resp.status, len(splitLines(resp.body)), formatBytesI(resp.bodyBytes()))
		if resp.truncate {
			left += " · 已截断"
		}
	} else if resp != nil {
		left = errBadgeLabel(resp)
	}
	p.textLeft(dc, box(r.Left+px(12), r.Top, (r.Right-r.Left)/2, r.Bottom-r.Top), p.status, pal.Text3, left)
	if resp != nil && resp.elapsed > 0 {
		p.textRight(dc, box(r.Left+(r.Right-r.Left)/2, r.Top, (r.Right-r.Left)/2-px(12), r.Bottom-r.Top),
			p.status, pal.Text3, fmt.Sprintf("总耗时 %d ms", resp.elapsed.Milliseconds()))
	}
	// 断言汇总（通过/总数），失败在提示条给出原因。
	if s := apiAssertSummary(resp); s != "" {
		pass, total, _ := apiAssertTally(resp)
		cc := d.painter.col()
		col := pal.Text3
		if total > 0 && pass < total {
			col = cc.Danger
		} else if total > 0 {
			col = cc.Primary
		}
		p.textRight(dc, box(r.Left+px(12), r.Top, (r.Right-r.Left)/2-px(12), r.Bottom-r.Top), p.status, col, s)
	}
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

func (r *apiResponse) bodyBytes() int64 { return int64(len(r.body)) }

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

var _ = wapi.RECT{}

// drawCodeBlock 绘制代码块（从顶部开始，超出裁剪）。
func drawCodeBlock(d *nativeWindow, dc uintptr, p nativePainter, c colorToken, r wapi.RECT, text string) {
	drawCodeBlockScroll(d, dc, p, c, r, text, 0)
}

// splitLines 按换行拆分文本。
func splitLines(s string) []string {
	out := []string{}
	cur := ""
	for _, ch := range s {
		if ch == '\n' {
			out = append(out, cur)
			cur = ""
			continue
		}
		cur += string(ch)
	}
	out = append(out, cur)
	return out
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
