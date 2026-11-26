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

// apiLayout 计算 API 页三栏矩形。
func (d *nativeWindow) apiLayout(r wapi.RECT) (ctx wapi.RECT, side, req, resp wapi.RECT) {
	px := d.px
	// G-v5 · 原型简化：去掉独立页头，工作区整高给侧栏+两栏（ctx 返回空矩形保持签名）。
	ctx = wapi.RECT{}
	body := r
	if d.app.api.detailsOpen && !d.app.api.authModal {
		body.Right = d.apiDetailsRect(r).Left
	}
	sideW := px(uiV4SidebarAPI)
	if body.Right-body.Left < px(900) {
		sideW = px(uiV4SidebarAPINarrow)
	}
	side = box(body.Left, body.Top, sideW, body.Bottom-body.Top)
	rest := body.Right - side.Right
	gap := px(12)
	half := (rest - gap) / 2
	req = box(side.Right+gap, body.Top, half, body.Bottom-body.Top)
	resp = box(req.Right+gap, body.Top, rest-half-gap-px(12), body.Bottom-body.Top)
	return
}

func (d *nativeWindow) paintAPI(dc uintptr, r wapi.RECT) {
	p, c := d.painter, d.painter.col()
	api := &d.app.api
	p.fillRect(dc, r, c.Canvas)

	_, side, req, resp := d.apiLayout(r)
	d.paintAPISidebar(dc, side)
	d.paintAPIRequest(dc, req)
	d.paintAPIResponse(dc, resp)
	if api.detailsOpen && !api.authModal {
		d.paintAPIDetails(dc, d.apiDetailsRect(r))
	}
}

func (d *nativeWindow) apiDetailsRect(r wapi.RECT) wapi.RECT {
	// G-v5：页头已移除，详情面板覆盖工作区整高右列。
	r.Left = r.Right - min(d.px(300), (r.Right-r.Left)/4)
	return r
}

func (d *nativeWindow) paintAPIDetails(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	p.fillRect(dc, r, c.Rail)
	p.vLine(dc, r.Left, r.Top, r.Bottom-r.Top, c.Border)
	// N02/G117 复核：详情面板覆盖工作区右列，而响应标签行随 body 收窄仍在其左
	// 可见可达，故面板内不再重复收起按钮，保持「单个可发现入口」。
	p.textLeft(dc, box(r.Left+px(14), r.Top, r.Right-r.Left-px(28), px(44)), p.panelTitle, c.Text, "请求详情")
	y := r.Top + px(44)
	p.hLine(dc, r.Left, y, r.Right-r.Left, c.Border)
	y += px(8)
	line := func(label, value string) {
		w := r.Right - r.Left - px(28)
		p.textLeft(dc, box(r.Left+px(14), y, w, px(26)), p.table, c.Muted, label)
		p.textRight(dc, box(r.Left+px(14), y, w, px(26)), p.tableMono, c.Text, value)
		y += px(26)
	}
	api := &d.app.api
	if env := api.activeEnvironment(); env != nil {
		line("环境", env.name)
	}
	line("认证", authStateLabel(api))
	if spec := api.activeRequestSpec(); spec != nil {
		line("请求摘要", apiRequestSummary(*spec))
		if digest := apiHeaderDigest(spec.headers); digest != "" {
			line("头摘要", digest)
		}
	}
	// Present response metadata only. URLs, headers and secret values stay
	// behind their existing masked fields in the main request and response.
	resp := api.response
	if resp == nil || resp.code == 0 || api.pending {
		p.textLeft(dc, box(r.Left+px(14), y, r.Right-r.Left-px(28), px(24)), p.table, c.Muted, "暂无响应计时")
		return
	}
	y += px(8)
	p.hLine(dc, r.Left+px(14), y, r.Right-r.Left-px(28), c.SoftBorder)
	y += px(8)
	line("总耗时", fmt.Sprintf("%d ms", resp.elapsed.Milliseconds()))
	for _, timing := range resp.phases {
		line(timing.label, fmt.Sprintf("%d ms", timing.ms))
	}
	if resp.tls != "" {
		line("TLS", resp.tls)
	}
}

// paintAPISidebar 绘制集合与请求列表。
func (d *nativeWindow) paintAPISidebar(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	api := &d.app.api
	p.fillRect(dc, r, c.Rail)
	p.vLine(dc, r.Right-1, r.Top, r.Bottom-r.Top, c.Border)
	// G-v5：环境选择移入侧栏顶部（原页头环境下拉删除）。
	envName := "默认"
	if env := api.activeEnvironment(); env != nil {
		envName = env.name
	}
	envR := box(r.Left+px(10), r.Top+px(10), r.Right-r.Left-px(20), px(28))
	drawSelect(dc, p, c, envR, "环境："+envName, api.pending, d.hoverIn(envR))
	d.hits.addFocus(envR, act("api-env", "", 0), "切换环境")

	p.textLeft(dc, box(r.Left+px(14), r.Top+px(46), r.Right-r.Left-px(40), px(26)), p.panelTitle, c.Text, "集合")
	// 新建集合
	addR := box(r.Right-px(34), r.Top+px(47), px(22), px(22))
	if d.hoverIn(addR) {
		p.roundRect(dc, addR, px(radiusControl), c.Hover)
	}
	drawPlusGlyph(dc, p, addR, c.Muted)
	d.hits.addFocus(addR, act("api-coll-new", "", 0), "新建集合")

	// G83 · 侧栏搜索：过滤集合与请求（呈现层）。
	searchTop := r.Top + px(76)
	searchR := box(r.Left+px(10), searchTop, r.Right-r.Left-px(20), px(28))
	drawSearchField(dc, p, c, searchR, api.sidebarSearch, "搜索集合或请求…")
	d.hits.addFocus(searchR, act("api-sidebar-search", "", 0), "搜索集合或请求")
	viewportTop := searchR.Bottom + px(6)
	viewportBottom := max(viewportTop, r.Bottom-px(6))
	contentHeight := int32(0)
	visibleRefs := apiVisibleRequests(api)
	visibleByCollection := make(map[int][]int)
	for _, ref := range visibleRefs {
		visibleByCollection[ref.Coll] = append(visibleByCollection[ref.Coll], ref.Req)
	}
	for ci := range api.collections {
		if api.sidebarSearch != "" && len(visibleByCollection[ci]) == 0 {
			continue
		}
		contentHeight += px(28)
		if api.collectionExpanded(ci) {
			contentHeight += px(30) * int32(len(visibleByCollection[ci]))
			if ci == api.activeColl && api.sidebarSearch == "" {
				contentHeight += px(28) + px(4)
			}
		}
	}
	api.sidebarScrollLimit = max(0, contentHeight-(viewportBottom-viewportTop))
	api.sidebarScroll = min(api.sidebarScroll, api.sidebarScrollLimit)
	y := viewportTop - api.sidebarScroll
	if saved, _, _ := gdiSaveDC.Call(dc); saved != 0 {
		gdiIntersectClipRect.Call(dc, uintptr(r.Left), uintptr(viewportTop), uintptr(r.Right), uintptr(viewportBottom))
		defer gdiRestoreDC.Call(dc, saved)
	}
	if contentHeight == 0 {
		p.textLeft(dc, box(r.Left+px(14), y+px(4), r.Right-r.Left-px(28), px(24)), p.table, c.Muted, "没有匹配的集合或请求")
		// N08/G202 · 空侧栏（无集合或搜索无结果）仍保留「新建请求」入口。
		nr0 := box(r.Left+px(20), y+px(32), r.Right-r.Left-px(28), px(24))
		if d.hoverIn(nr0) {
			p.roundRect(dc, nr0, px(4), c.Hover)
		}
		drawPlusGlyph(dc, p, box(nr0.Left+px(6), nr0.Top+px(4), px(14), px(14)), c.Muted)
		p.textLeft(dc, box(nr0.Left+px(26), nr0.Top, nr0.Right-nr0.Left-px(30), nr0.Bottom-nr0.Top), p.table, c.Muted, "新建请求")
		d.hits.addFocus(nr0, act("api-req-new", "", 0), "新建请求")
	}
	addVisibleHit := func(rect wapi.RECT, a action, label string) {
		rect.Top = max(rect.Top, viewportTop)
		rect.Bottom = min(rect.Bottom, viewportBottom)
		if rect.Top < rect.Bottom {
			d.hits.addFocus(rect, a, label)
		}
	}

	for ci, coll := range api.collections {
		if api.sidebarSearch != "" && len(visibleByCollection[ci]) == 0 {
			continue // 搜索过滤：未命中的集合整组隐藏
		}
		collH := px(28)
		collR := box(r.Left+px(6), y, r.Right-r.Left-px(12), collH)
		hovered := d.hoverIn(collR)
		if ci == api.activeColl {
			p.roundRect(dc, collR, px(radiusControl), c.Selected)
			p.roundRect(dc, box(collR.Left, collR.Top+px(6), px(3), collH-px(12)), px(2), c.Accent)
		} else if hovered {
			p.roundRect(dc, collR, px(4), c.Hover)
		}
		// 折叠指示：▼ 展开 / ▶ 折叠（点击行右侧的箭头区域切换）。
		expanded := api.collectionExpanded(ci)
		chev := box(collR.Right-px(28), collR.Top, px(28), collH)
		drawChevronIcon(dc, p, inset(chev, px(7), px(7)), expanded, c.Muted)
		drawFolderGlyph(dc, p, box(collR.Left+px(8), collR.Top+px(7), px(14), px(14)), c.Warning)
		p.textLeft(dc, box(collR.Left+px(28), collR.Top, collR.Right-collR.Left-px(44), collH), p.bodyStrong, c.Text, coll.name)
		selectR := collR
		selectR.Right = chev.Left
		addVisibleHit(selectR, act("api-coll", "", ci), coll.name)
		if api.sidebarSearch == "" {
			label := "展开 " + coll.name
			if expanded {
				label = "折叠 " + coll.name
			}
			addVisibleHit(chev, act("api-coll-toggle", coll.id, 0), label)
		}
		y += collH
		if !expanded {
			continue
		}
		for _, ri := range visibleByCollection[ci] {
			req := coll.reqs[ri]
			rr := box(r.Left+px(20), y, r.Right-r.Left-px(28), px(30))
			sel := ci == api.activeColl && ri == api.activeReq
			if sel {
				p.roundRect(dc, rr, px(4), c.Selected)
			} else if d.hoverIn(rr) {
				p.roundRect(dc, rr, px(4), c.Hover)
			}
			methodColor := apiMethodColor(c, req.method)
			p.textLeft(dc, box(rr.Left+px(8), rr.Top, px(44), rr.Bottom-rr.Top), p.status, methodColor, req.method)
			tc := c.Text
			if sel {
				tc = c.Accent
			}
			p.textLeft(dc, box(rr.Left+px(56), rr.Top, rr.Right-rr.Left-px(64), rr.Bottom-rr.Top), p.table, tc, req.name)
			addVisibleHit(rr, act2("api-req", coll.id, req.id), req.name)
			y += px(30)
		}
		if ci != api.activeColl || api.sidebarSearch != "" {
			continue
		}
		// 新建请求
		nr := box(r.Left+px(20), y+px(2), r.Right-r.Left-px(28), px(24))
		if d.hoverIn(nr) {
			p.roundRect(dc, nr, px(4), c.Hover)
		}
		drawPlusGlyph(dc, p, box(nr.Left+px(6), nr.Top+px(4), px(14), px(14)), c.Muted)
		p.textLeft(dc, box(nr.Left+px(26), nr.Top, nr.Right-nr.Left-px(30), nr.Bottom-nr.Top), p.table, c.Muted, "新建请求")
		addVisibleHit(nr, act("api-req-new", "", 0), "新建请求")
		y += px(28)
		y += px(4)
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
	api := &d.app.api
	p.fillRect(dc, r, c.Canvas)
	// 紧凑活动请求行（G-v5：方法/URL/发送或取消/保存 单行，无页头）
	methodR, urlR, sendR, saveR := apiRequestRowRects(r, px)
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
		p.textLeft(dc, textRect, p.code, c.Text, text)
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
	// 保存请求（原页头按钮移入请求行；窄面板不可见时撤下命中）。
	saveEnabled := api.unavailable == "" && api.activeRequestSpec() != nil && saveR.Right > saveR.Left
	if saveR.Right > saveR.Left {
		drawSecondaryButton(dc, p, c, saveR, "保存", saveEnabled, d.hoverIn(saveR))
		if saveEnabled {
			d.hits.addFocus(saveR, act("api-req-save", "", 0), "保存请求")
		}
	}
	dupR := box(saveR.Left-px(72), saveR.Top, px(64), saveR.Bottom-saveR.Top)
	drawSecondaryButton(dc, p, c, dupR, "复制", api.activeRequestSpec() != nil && !api.pending, d.hoverIn(dupR))
	if api.activeRequestSpec() != nil && !api.pending {
		d.hits.addFocus(dupR, act("api-req-duplicate", "", 0), "复制请求")
	}

	// 子标签：参数 / 请求头 / 请求体
	ty := max(methodR.Bottom, urlR.Bottom) + px(10)
	tabs := []string{"参数", "请求头", "请求体"}
	tx := r.Left
	for i, name := range tabs {
		remaining := int32(len(tabs) - i)
		w := min(textWidth(dc, p.body, name)+px(26), (r.Right-tx-px(4)*(remaining-1))/remaining)
		tr := box(tx, ty, w, px(30))
		if i == api.tab {
			p.hLine(dc, tr.Left+px(6), tr.Bottom-px(1), tr.Right-tr.Left-px(12), c.Accent)
			p.textCenter(dc, tr, p.bodyStrong, c.Accent, name)
		} else {
			p.textCenter(dc, tr, p.body, c.Muted, name)
		}
		d.hits.addFocus(tr, act("api-reqtab", "", i), name)
		tx = tr.Right + px(4)
	}
	p.hLine(dc, r.Left, ty+px(30), r.Right-r.Left, c.Border)

	// D34 变量预览 + D35 认证状态条（位于标签下方）。
	infoY := ty + px(34)
	env := api.activeEnvironment()
	resolved, missing := api.resolveAPIVars(api.url)
	if len(missing) > 0 {
		names := strings.Join(missing, ", ")
		// G88：缺失变量 → WarningBg 徽标 + Danger 名称（视觉可辨）。
		p.roundRect(dc, box(r.Left, infoY-px(2), px(74), px(22)), px(radiusControl), c.WarningBg)
		p.textCenter(dc, box(r.Left, infoY-px(2), px(74), px(22)), p.status, c.Warning, "缺失变量")
		p.textLeft(dc, box(r.Left+px(82), infoY, r.Right-r.Left-px(90), px(18)), p.status, c.Danger, names)
	} else if env != nil && len(apiVarKeys(api.url)) > 0 {
		// 已解析：Muted 预览（截断 60）。
		p.textLeft(dc, box(r.Left, infoY, r.Right-r.Left, px(18)), p.status, c.Muted, "已解析预览："+truncateStr(resolved, 60))
	}
	// 认证方式选择（回车循环）。
	authLabel := map[string]string{"none": "无认证", "bearer": "Bearer", "basic": "Basic", "apikey": "API Key"}[api.authStyle]
	authR := box(r.Right-px(120), infoY-px(2), px(120), px(22))
	drawSelect(dc, p, c, authR, "认证："+authLabel, api.pending, d.hoverIn(authR))
	d.hits.addFocus(authR, act("api-auth", "", 0), "认证方式")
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
			p.textLeft(dc, kR, p.code, condU32(kb, c.Accent, c.Text), kv.key)
			p.textLeft(dc, vR, p.code, condU32(vb, c.Accent, c.Muted), kv.value)
			if kb || vb {
				p.roundFrame(dc, box(kR.Left-px(6), yy+px(3), rowR.Right-rowR.Left-px(12), px(24)), px(4), c.Accent, 1)
			}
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
		drawCodeBlock(d, dc, p, c, inset(bodyR, px(10), px(8)), api.body)
		d.hits.addFocus(bodyR, act("api-body", "", 0), "请求体")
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
			if cell.field == "hval" && isProtectedAPIHeader(h) {
				shown = maskedValue(shown)
			}
			p.textLeft(dc, inset(cell.rect, px(8), 0), p.code, c.Text, shown)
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

// paintAPIResponse 绘制右侧响应区。
func (d *nativeWindow) paintAPIResponse(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	api := &d.app.api
	p.fillRect(dc, r, c.Canvas)
	p.roundRect(dc, r, px(radiusPanel), c.Panel)
	p.roundFrame(dc, r, px(radiusPanel), c.Border, 1)
	inner := inset(r, px(14), px(10))
	// 标题 + 状态
	statusY := inner.Top
	if inner.Right-inner.Left < px(250) {
		statusY += px(22)
	}
	p.textLeft(dc, box(inner.Left, inner.Top, px(80), px(22)), p.panelTitle, c.Text, "响应")
	resp := api.response
	if resp != nil && api.sent && !api.pending {
		if resp.err != "" {
			drawMiniBadge(dc, p, c, box(max(inner.Left, inner.Right-px(96)), statusY, min(px(96), inner.Right-inner.Left), px(20)), errBadgeLabel(resp), c.Danger)
		} else {
			statusX := max(inner.Left, inner.Right-px(170))
			drawMiniBadge(dc, p, c, box(statusX, statusY, px(64), px(20)), resp.status, statusCodeColor(c, resp.code))
			p.textLeft(dc, box(statusX+px(70), statusY, inner.Right-statusX-px(70), px(20)), p.status, c.Muted, fmt.Sprintf("%d ms · %s", resp.elapsed.Milliseconds(), formatBytesI(resp.bodyBytes())))
		}
	}
	// 响应子标签（G87：按文本实际宽度排布，与请求编辑区标签一致）
	ty := statusY + px(26)
	detailW := min(px(64), (inner.Right-inner.Left)/3)
	detailLeft := inner.Right - detailW
	tx := inner.Left
	for i, name := range []string{"正文", "响应头"} {
		remaining := int32(2 - i)
		w := min(textWidth(dc, p.body, name)+px(26), (detailLeft-tx-px(4)*remaining)/remaining)
		tr := box(tx, ty, w, px(26))
		if i == api.respTab {
			p.hLine(dc, tr.Left+px(6), tr.Bottom-px(1), tr.Right-tr.Left-px(12), c.Accent)
			p.textCenter(dc, tr, p.bodyStrong, c.Accent, name)
		} else {
			p.textCenter(dc, tr, p.body, c.Muted, name)
		}
		d.hits.addFocus(tr, act("api-resptab", "", i), name)
		tx = tr.Right + px(4)
	}
	// 详情入口（G-v5：单个可发现入口，替代原页头「详情」按钮）。
	detLabel := "详情"
	detFocus := "响应详情"
	if api.detailsOpen {
		detLabel = "收起"
		detFocus = "收起响应详情"
	}
	clearR := box(detailLeft-px(72), ty, px(64), px(26))
	drawSecondaryButton(dc, p, c, clearR, "清空", api.response != nil && !api.pending, d.hoverIn(clearR))
	if api.response != nil && !api.pending {
		d.hits.addFocus(clearR, act("api-response-clear", "", 0), "清空响应")
	}
	if api.compareLine != "" {
		p.textLeft(dc, box(inner.Left, ty+px(28), detailLeft-inner.Left-px(8), px(22)), p.status, c.Muted, api.compareLine)
	}
	detR := box(detailLeft, ty, detailW, px(26))
	drawSecondaryButton(dc, p, c, detR, detLabel, true, d.hoverIn(detR))
	d.hits.addFocus(detR, act("api-details", "", 0), detFocus)

	bodyR := box(inner.Left, ty+px(30), inner.Right-inner.Left, inner.Bottom-(ty+px(30)))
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
		p.roundRect(dc, bodyR, px(radiusControl), c.Canvas)
		p.roundFrame(dc, bodyR, px(radiusControl), c.Border, 1)
		drawCodeBlockScroll(d, dc, p, c, inset(bodyR, px(10), px(8)), resp.body, api.respScroll)
		if resp.truncate {
			note := box(bodyR.Right-px(180), bodyR.Bottom-px(22), px(170), px(18))
			p.roundRect(dc, note, px(9), c.WarningBg)
			p.textCenter(dc, note, p.status, c.Warning, fmt.Sprintf("正文已截断 · %s", formatBytesI(resp.total)))
		}
	}
}

func (d *nativeWindow) paintResponseHeaders(dc uintptr, r wapi.RECT, resp *apiResponse) {
	p, c, px := d.painter, d.painter.col(), d.px
	// 表头（与请求头表格一致）
	headerH := px(26)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), c.Raised)
	p.textLeft(dc, box(r.Left+px(8), r.Top, (r.Right-r.Left)/2, headerH), p.tableHead, c.Muted, "键")
	p.textLeft(dc, box(r.Left+(r.Right-r.Left)/2, r.Top, (r.Right-r.Left)/2-px(8), headerH), p.tableHead, c.Muted, "值")
	y := r.Top + headerH
	for i, h := range resp.headers {
		if y+px(22) > r.Bottom {
			break
		}
		p.textLeft(dc, box(r.Left+px(8), y, (r.Right-r.Left)/2-px(12), px(22)), p.code, c.Muted, h.key)
		val := h.value
		if h.secret {
			val = maskedValue(val)
		}
		p.textLeft(dc, box(r.Left+(r.Right-r.Left)/2, y, r.Right/2-px(16), px(22)), p.code, c.Text, val)
		p.hLine(dc, r.Left, y+px(22)-1, r.Right-r.Left, c.Border)
		_ = i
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
