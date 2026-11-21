package main

// D16/D17 · API 调试工作区绘制：方法、URL、发送；请求（参数/请求头/请求体）与
// 响应并排；响应状态、耗时、正文、大小与截断提示。

import (
	"fmt"

	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) paintAPI(dc uintptr, r wapi.RECT) {
	p, c, px := d.painter, d.painter.col(), d.px
	api := &d.app.api
	y := d.moduleContext(dc, r, "订单服务 · 健康检查", "REST API · /v1/orders/health")
	// 工具栏
	methodR := box(r.Left+px(20), y+px(10), px(96), px(28))
	drawSelect(dc, p, c, methodR, api.method, api.pending, d.hoverIn(methodR))
	d.hits.addFocus(methodR, act("api-method", "", 0), "HTTP 方法")
	urlR := box(methodR.Right+px(8), y+px(10), r.Right-methodR.Right-px(160), px(28))
	p.roundRect(dc, urlR, px(radiusControl), c.Canvas)
	p.roundFrame(dc, urlR, px(radiusControl), c.Border, 1)
	p.textLeft(dc, box(urlR.Left+px(10), urlR.Top, urlR.Right-urlR.Left-px(18), urlR.Bottom-urlR.Top), p.code, c.Text, api.url)
	d.hits.addFocus(urlR, act("api-url", "", 0), "请求 URL")
	sendR := box(r.Right-px(132), y+px(10), px(112), px(28))
	sendLabel := "发送请求"
	if api.pending {
		sendLabel = "发送中…"
	}
	bg := c.Primary
	if api.pending {
		bg = c.DisabledBg
	}
	p.roundRect(dc, sendR, px(radiusControl), bg)
	drawPlayGlyph(dc, p, box(sendR.Left+px(12), sendR.Top+px(8), px(13), px(13)), cond(api.pending, c.DisabledText, c.PrimaryText))
	p.textLeft(dc, box(sendR.Left+px(30), sendR.Top, sendR.Right-sendR.Left-px(38), sendR.Bottom-sendR.Top), p.bodyStrong, cond(api.pending, c.DisabledText, c.PrimaryText), sendLabel)
	d.hits.addFocus(sendR, act("api-send", "", 0), "发送请求")
	y += px(48)
	p.hLine(dc, r.Left, y, r.Right-r.Left, c.Border)

	// 左右两栏：请求 / 响应
	gap := px(16)
	colW := (r.Right - r.Left - px(40) - gap) / 2
	reqR := box(r.Left+px(20), y+px(12), colW, r.Bottom-y-px(28))
	respR := box(reqR.Right+gap, y+px(12), colW, r.Bottom-y-px(28))
	// 请求
	p.roundRect(dc, reqR, px(radiusPanel), c.Panel)
	p.roundFrame(dc, reqR, px(radiusPanel), c.Border, 1)
	p.textLeft(dc, box(reqR.Left+px(14), reqR.Top+px(8), px(120), px(22)), p.panelTitle, c.Text, "请求")
	p.textLeft(dc, box(reqR.Left+px(80), reqR.Top+px(10), px(160), px(20)), p.status, c.Muted, "变量环境 · 测试")
	// 请求子标签
	tabs := []string{"参数", "请求头", "请求体"}
	tx := reqR.Left + px(14)
	for i, name := range tabs {
		w := textWidth(dc, p.body, name) + px(24)
		tr := box(tx, reqR.Top+px(38), w, px(28))
		if i == api.tab {
			p.roundRect(dc, tr, px(radiusControl), c.Selected)
			p.textCenter(dc, tr, p.bodyStrong, c.Accent, name)
		} else {
			p.textCenter(dc, tr, p.body, c.Muted, name)
		}
		d.hits.add(tr, act("api-tab", "", i), name)
		tx = tr.Right + px(4)
	}
	bodyR := box(reqR.Left+px(14), reqR.Top+px(74), reqR.Right-reqR.Left-px(28), reqR.Bottom-reqR.Top-px(88))
	switch api.tab {
	case 0:
		drawKVField(dc, p, c, bodyR, "region", api.region)
	case 1:
		drawKVField(dc, p, c, bodyR, "Authorization", api.token)
		p.textLeft(dc, box(bodyR.Left, bodyR.Top+px(52), bodyR.Right-bodyR.Left, px(20)), p.code, c.Muted, "Accept: application/json")
	case 2:
		p.roundRect(dc, bodyR, px(radiusControl), c.Canvas)
		p.roundFrame(dc, bodyR, px(radiusControl), c.Border, 1)
		drawCodeBlock(dc, p, c, inset(bodyR, px(10), px(8)), api.body)
	}
	// 响应
	p.roundRect(dc, respR, px(radiusPanel), c.Panel)
	p.roundFrame(dc, respR, px(radiusPanel), c.Border, 1)
	p.textLeft(dc, box(respR.Left+px(14), respR.Top+px(8), px(120), px(22)), p.panelTitle, c.Text, "响应")
	resp := api.response
	if resp != nil {
		if resp.err != "" {
			drawMiniBadge(dc, p, c, box(respR.Right-px(120), respR.Top+px(9), px(106), px(20)), "请求失败", c.Danger)
		} else if resp.status != "" {
			drawMiniBadge(dc, p, c, box(respR.Right-px(150), respR.Top+px(9), px(60), px(20)), resp.status, c.Success)
			p.textLeft(dc, box(respR.Right-px(84), respR.Top+px(9), px(72), px(20)), p.status, c.Muted, fmt.Sprintf("%d ms", resp.elapsed.Milliseconds()))
		}
	}
	respBody := box(respR.Left+px(14), respR.Top+px(44), respR.Right-respR.Left-px(28), respR.Bottom-respR.Top-px(54))
	switch {
	case api.pending:
		drawEmptyState(dc, p, c, respBody, "正在模拟请求", "响应就绪后将在这里显示。")
	case resp == nil || (!api.sent):
		drawEmptyState(dc, p, c, respBody, "等待发送请求", "可先检查请求参数和环境变量。")
	case resp.err != "":
		drawEmptyState(dc, p, c, respBody, "请求失败", resp.err)
	default:
		p.roundRect(dc, respBody, px(radiusControl), c.Canvas)
		p.roundFrame(dc, respBody, px(radiusControl), c.Border, 1)
		drawCodeBlock(dc, p, c, inset(respBody, px(10), px(8)), resp.body)
	}
}

func drawKVField(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, key, value string) {
	headerH := px(24)
	p.fillRect(dc, box(r.Left, r.Top, r.Right-r.Left, headerH), c.Raised)
	p.textLeft(dc, box(r.Left+px(8), r.Top, (r.Right-r.Left)/2, headerH), p.tableHead, c.Muted, "键")
	p.textLeft(dc, box(r.Left+(r.Right-r.Left)/2, r.Top, (r.Right-r.Left)/2-px(8), headerH), p.tableHead, c.Muted, "值")
	rowR := box(r.Left, r.Top+headerH, r.Right-r.Left, px(30))
	p.roundRect(dc, rowR, 0, c.Canvas)
	p.roundFrame(dc, rowR, 0, c.Border, 1)
	p.textLeft(dc, box(rowR.Left+px(8), rowR.Top, (r.Right-r.Left)/2-px(8), rowR.Bottom-rowR.Top), p.code, c.Text, key)
	p.textLeft(dc, box(rowR.Left+(r.Right-r.Left)/2, rowR.Top, (r.Right-r.Left)/2-px(12), rowR.Bottom-rowR.Top), p.code, c.Text, value)
}

func drawCodeBlock(dc uintptr, p nativePainter, c colorToken, r wapi.RECT, text string) {
	lines := splitLines(text)
	y := r.Top
	for _, ln := range lines {
		if y+24 > r.Bottom {
			break
		}
		p.textLeft(dc, box(r.Left, y, r.Right-r.Left, px(20)), p.code, c.Text, ln)
		y += px(20)
	}
}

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

var _ = wapi.RECT{}
