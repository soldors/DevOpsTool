package main

// api_unified_workspace_windows.go · API 右侧统一工作区（与 SQL 模块同款双卡体系）。
//
// 结构：
//
//	┌ 侧栏卡 ┐  ┌ 统一工作区卡 ─────────────────────────────────┐
//	│ 集合树 │  │ Row1 整行标签栏   [GET 请求1 ×] … [• 默认▾][+ 新建] │
//	│        │  │ Row2 整行地址栏   [GET▾][URL……………][cURL▾][发送][保存] │
//	│        │  │ ─────────── 1px 中性细线 ───────────           │
//	│        │  │ Row3 左右分栏：请求配置 | 分割条 | 响应查看      │
//	└────────┘  └───────────────────────────────────────────────┘
//
// 统一水平内边距 apiWorkPadH(12 @96DPI)：Row1 首个标签、Row2 的 GET▾、
// Row3 首个 Tab 左边缘严格对齐；Row2 保存按钮、Row1 + 新建、Row3 最右控件
// 右边缘严格对齐。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"
)

const (
	apiWorkPadH  = PaneContentPad   // 统一水平内边距（@96 DPI）
	apiWorkGap   = 8                // 地址栏控件间距（@96 DPI）
	apiRow1H     = sessionBarHeight // 整行标签栏高度
	apiRow2H     = 54               // 整行地址栏高度
	apiPaneTabH  = 38               // 分栏内子标签/工具栏行高
	apiPaneSplit = hairlineWidth    // 左右分栏之间的 1px 发丝线（命中热区另算）
	apiAddrSaveW = 68
	apiAddrSendW = 84
	apiAddrMethW = 96
	apiAddrCurlW = 78
)

// apiWorkPad 返回统一水平内边距（物理像素）。
func (d *nativeWindow) apiWorkPad() int32 { return d.px(apiWorkPadH) }

// apiWorkGapPx 返回地址栏控件间距（物理像素）。
func (d *nativeWindow) apiWorkGapPx() int32 { return d.px(apiWorkGap) }

// apiWorkRowInner 返回某功能行的内容区（左右各留统一内边距）。
func (d *nativeWindow) apiWorkRowInner(row wapi.RECT) wapi.RECT {
	pad := d.apiWorkPad()
	return box(row.Left+pad, row.Top, max(0, row.Right-row.Left-2*pad), row.Bottom-row.Top)
}

// apiWorkRect 返回右侧统一工作区卡片矩形（与 SQL 右卡同级）。
func (d *nativeWindow) apiWorkRect(r wapi.RECT) wapi.RECT {
	_, work := d.apiFrameRects(r)
	return work
}

// apiWorkRows 把工作区卡片切成 Row1（标签栏）、Row2（地址栏）、panes（其下分栏区）。
func (d *nativeWindow) apiWorkRows(work wapi.RECT) (row1, row2, panes wapi.RECT) {
	h1, h2 := d.px(apiRow1H), d.px(apiRow2H)
	row1 = box(work.Left, work.Top, work.Right-work.Left, h1)
	row2 = box(work.Left, row1.Bottom, work.Right-work.Left, h2)
	panesTop := row2.Bottom + 1 // 1px 分隔线
	panes = box(work.Left, panesTop, work.Right-work.Left, max(0, work.Bottom-panesTop))
	return
}

// apiFrameRects 返回侧栏卡与统一工作区卡（避免 apiLayout ↔ apiPaneRects 互相递归）。
func (d *nativeWindow) apiFrameRects(r wapi.RECT) (side, work wapi.RECT) {
	body := d.apiBodyRect(r)
	if d.explorerCollapsed {
		return box(body.Left, body.Top, 0, body.Bottom-body.Top), body
	}
	sideW := d.apiSidebarWidth(r, d.app.api.sidebarWidth)
	side = box(body.Left, body.Top, sideW, body.Bottom-body.Top)
	work = box(side.Right, body.Top, max(0, body.Right-side.Right), body.Bottom-body.Top)
	return
}

// apiPaneRects 把分栏区切成 左请求 / 拖拽条 / 右响应。
func (d *nativeWindow) apiPaneRects(r wapi.RECT) (reqPane, split, respPane wapi.RECT) {
	_, work := d.apiFrameRects(r)
	return d.apiPanesFromWork(work)
}

// apiPanesFromWork 由工作区卡直接推导分栏矩形（不回头调用 apiLayout）。
func (d *nativeWindow) apiPanesFromWork(work wapi.RECT) (reqPane, split, respPane wapi.RECT) {
	px := d.px
	_, _, panes := d.apiWorkRows(work)
	pad := d.apiWorkPad()
	inner := box(panes.Left+pad, panes.Top, max(0, panes.Right-panes.Left-2*pad), panes.Bottom-panes.Top)
	splitW := int32(apiPaneSplit)
	usable := max(0, inner.Right-inner.Left-splitW)
	reqW := int32(float64(usable) * d.apiSplitRatio())
	if usable >= px(apiRequestMin)+px(apiResponseMin) {
		reqW = min(max(reqW, px(apiRequestMin)), usable-px(apiResponseMin))
	}
	reqPane = box(inner.Left, inner.Top, reqW, inner.Bottom-inner.Top)
	split = box(reqPane.Right, inner.Top, splitW, inner.Bottom-inner.Top)
	respPane = box(split.Right, inner.Top, max(0, inner.Right-split.Right), inner.Bottom-inner.Top)
	return
}

// apiRow2Rect 返回给定区域对应工作区卡的整行地址栏矩形。
func (d *nativeWindow) apiPanesRect(r wapi.RECT) wapi.RECT {
	_, work := d.apiFrameRects(r)
	_, _, panes := d.apiWorkRows(work)
	return panes
}

// apiAddrMethodWidth 返回方法下拉宽度：文字 + 左右内边距(≥8) + 箭头。
func (d *nativeWindow) apiAddrMethodWidth(dc uintptr) int32 {
	px := d.px
	tw := textWidth(dc, d.painter.body, strings.ToUpper(strings.TrimSpace(d.app.api.method)))
	// 左内边距 12 + 文字 + 8 间距 + 箭头 12 + 右内边距 12
	w := px(12) + tw + px(8) + px(12) + px(12)
	return max(px(apiAddrMethW), w)
}

// apiAddressBarRects 返回 Row2 五个控件矩形（左→右，含统一 12px 内边距与 8px 间距）。
func (d *nativeWindow) apiAddressBarRects(row2 wapi.RECT, dc uintptr) (methodR, urlR, curlR, sendR, saveR wapi.RECT) {
	px, gap := d.px, d.apiWorkGapPx()
	inner := d.apiWorkRowInner(row2)
	// 垂直居中，控件高 32。
	h := px(32)
	top := row2.Top + (row2.Bottom-row2.Top-h)/2
	methodW := d.apiAddrMethodWidth(dc)
	saveW, sendW, curlW := px(apiAddrSaveW), px(apiAddrSendW), px(apiAddrCurlW)
	avail := inner.Right - inner.Left
	// 渐进降级：先撤 cURL▾（辅助入口），再收窄方法下拉，最后压缩发送/保存，
	// 始终优先保住可编辑 URL（详情抽屉展开等窄场景）。
	need := func() int32 {
		n := methodW + sendW + saveW + 3*gap
		if curlW > 0 {
			n += curlW + gap
		}
		return n
	}
	if avail-need() < px(120) {
		curlW = 0
	}
	if avail-need() < px(120) {
		methodW = min(methodW, px(72))
	}
	if avail-need() < px(90) {
		sendW, saveW = px(64), px(56)
	}
	saveR = box(inner.Right-saveW, top, saveW, h)
	sendR = box(saveR.Left-gap-sendW, top, sendW, h)
	if curlW > 0 {
		curlR = box(sendR.Left-gap-curlW, top, curlW, h)
		urlR = box(methodR.Left, top, 0, h) // 占位，下面重算
	} else {
		curlR = wapi.RECT{}
	}
	methodR = box(inner.Left, top, methodW, h)
	urlRight := sendR.Left - gap
	if curlW > 0 {
		urlRight = curlR.Left - gap
	}
	urlR = box(methodR.Right+gap, top, max(0, urlRight-(methodR.Right+gap)), h)
	return
}

// paintAPIAddressBar 绘制 Row2 整行地址栏：方法、URL、cURL▾、发送、保存。
func (d *nativeWindow) paintAPIAddressBar(dc uintptr, row2 wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	pal := d.ws()
	api := &d.app.api
	methodR, urlR, curlR, sendR, saveR := d.apiAddressBarRects(row2, dc)

	// 方法下拉（内部左右内边距对称，箭头不贴右框）
	api.methodAnchor = methodR
	d.drawAPILightSelect(dc, methodR, strings.ToUpper(strings.TrimSpace(api.method)),
		apiLightIconNone, api.pending, d.hoverIn(methodR))
	if !api.pending {
		d.hits.addFocus(methodR, act("api-method", "", 0), "HTTP 方法")
	}

	// URL 输入（整行自适应拉伸）
	if urlR.Right > urlR.Left {
		border := c.Border
		if api.editField == "url" {
			border = c.Accent
		}
		p.roundRect(dc, urlR, px(6), c.Canvas)
		p.roundFrame(dc, urlR, px(6), border, condI32(api.editField == "url", 2, 1))
		textRect := inset(urlR, px(10), 0)
		d.apiURL = d.measureAPIURL(dc, textRect)
		text := d.apiURL.text
		if preedit := d.compositionText("api-url"); preedit != "" {
			runes := []rune(text)
			offset := min(max(0, int(api.urlCaret)-d.apiURL.start), len(runes))
			text = string(runes[:offset]) + preedit + string(runes[offset:])
		}
		sel := d.apiFieldAllSelected(act("api-url", "", 0)) && text != ""
		if text == "" && api.editField != "url" && d.compositionText("api-url") == "" {
			p.textLeft(dc, textRect, p.code, c.Muted, "输入请求 URL，例如 https://api.example.com/v1/users")
		} else {
			if sel {
				aaFillRoundRect(dc, p, apiFieldSelectionRect(textRect, textWidth(dc, p.code, text), px(5), px), px(3), apiFieldSelectionBg(c))
			}
			p.textLeft(dc, textRect, p.code, c.Text, text)
		}
		if api.editField == "url" && !sel {
			caretRel := int(api.urlCaret) - d.apiURL.start
			caretX := textRect.Left + urlCaretX(dc, p.code, d.apiURL.text, caretRel) + px(1)
			if caretX < urlR.Right-px(8) {
				caretY := (urlR.Top + urlR.Bottom) / 2
				p.vLine(dc, caretX, caretY-px(8), px(16), c.Accent)
			}
		}
		d.hits.addFocus(urlR, act("api-url", "", 0), "请求 URL")
	}

	// cURL ▾ 轻量下拉（合并导入/复制，释放下排宽度）
	api.curlAnchor = curlR
	label := "工具"
	if api.flow != (apiFlow{}) || len(api.fileDrafts[api.fileDraftKey()]) > 0 {
		label = "工具 •"
	}
	if api.pending && api.transferStatus != "" {
		label = api.transferStatus
	}
	d.drawAPILightSelect(dc, curlR, label, apiLightIconNone, api.pending, d.hoverIn(curlR))
	if !api.pending {
		d.hits.addFocus(curlR, act("api-curl-menu", "", 0), "接口联调、文件、Cookie 与 cURL")
	}

	// 发送 / 取消
	if api.pending {
		drawSecondaryButton(dc, p, c, sendR, "取消", true, d.hoverIn(sendR))
		d.hits.addFocus(sendR, act("api-cancel", "", 0), "取消请求")
	} else {
		disabled := api.unavailable != ""
		bg := c.Primary
		if disabled {
			bg = c.DisabledBg
		}
		p.roundRect(dc, sendR, px(6), bg)
		p.textCenter(dc, sendR, p.bodyStrong, cond(disabled, c.DisabledText, c.PrimaryText), "发送")
		if !disabled {
			d.hits.addFocus(sendR, act("api-send", "", 0), "发送请求")
		}
	}

	// 保存（脏时高亮）
	dirty := d.apiActiveDirty()
	hasTarget := api.activeRequestSpec() != nil
	if hasTarget && dirty && api.unavailable == "" {
		p.roundRect(dc, saveR, px(6), pal.AccentSoft)
		p.roundFrame(dc, saveR, px(6), pal.Accent, 1)
		p.textCenter(dc, saveR, p.bodyStrong, pal.Accent, "保存")
	} else {
		d.toolbarAction(dc, saveR, "保存", hasTarget && api.unavailable == "", d.hoverIn(saveR))
	}
	if api.unavailable == "" && hasTarget {
		d.hits.addFocus(saveR, act("api-req-save", "", 0), "保存请求")
	}
}

// apiPaneSplitterRect 返回左右分栏拖拽条（命中用，含 1px 视觉中线）。
func (d *nativeWindow) apiPaneSplitterRect(r wapi.RECT) wapi.RECT {
	_, split, _ := d.apiPaneRects(r)
	return split
}

// toastLevelOf 依据提示文案判定级别：error/warn/info/success。
// 校验、拦截、提醒类文案绝不能使用成功态（绿色对勾）。
func toastLevelOf(msg string) string {
	m := strings.TrimSpace(msg)
	if m == "" {
		return "info"
	}
	for _, word := range []string{"失败", "错误", "异常", "不可用", "拒绝", "无法"} {
		if strings.Contains(m, word) {
			return "error"
		}
	}
	for _, word := range []string{"请先", "请选择", "请填写", "请输入", "请检查", "不能", "已取消", "已断开", "注意"} {
		if strings.Contains(m, word) {
			return "warn"
		}
	}
	for _, word := range []string{"已保存", "已复制", "已导入", "成功", "已删除", "已添加", "已移动", "完成"} {
		if strings.Contains(m, word) {
			return "success"
		}
	}
	return "info"
}

// apiRow2RectOf 返回给定区域对应工作区卡的 Row2（整行地址栏）矩形。
func (d *nativeWindow) apiRow2RectOf(r wapi.RECT) wapi.RECT {
	_, row2, _ := d.apiWorkRows(d.apiWorkRect(r))
	return row2
}
