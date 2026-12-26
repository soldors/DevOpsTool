package main

import (
	"fmt"
	"github.com/twgh/xcgui/wapi"
)

func (d *nativeWindow) paintResponseTools(dc uintptr, r wapi.RECT) (wapi.RECT, string) {
	a, p, px, pal := &d.app.api, d.painter, d.px, d.ws()
	w := r.Right - r.Left
	top := r.Top + px(8)
	x := r.Left
	for i, label := range []string{"正文", "响应头"} {
		tw := min(px(56+14*int32(i)), w/3)
		b := box(x, top, tw, px(30))
		if i == a.respTab {
			p.hLine(dc, b.Left+px(6), b.Bottom-1, tw-px(12), pal.Accent)
			p.textCenter(dc, b, p.bodyStrong, pal.Accent, label)
		} else {
			p.textCenter(dc, b, p.body, pal.Text2, label)
		}
		d.hits.addFocus(b, act("api-resptab", "", i), label)
		x = b.Right + px(4)
	}
	has := a.response != nil && a.sent && !a.pending
	if resp := a.response; has {
		right := r.Right
		bw := min(px(76), right-x)
		label, ink := resp.status, statusCodeColor(p.col(), resp.code)
		if resp.err != "" {
			label, ink = errBadgeLabel(resp), p.col().Danger
			bw = min(px(140), right-x)
		} else {
			size := resp.bodyBytes()
			if a.respRawBody != "" {
				size = int64(len(a.respRawBody))
			}
			meta := fmt.Sprintf("%d ms · %s", resp.elapsed.Milliseconds(), formatBytesI(size))
			if resp.charset != "" && resp.charset != "UTF-8" {
				meta += " · " + resp.charset
			}
			mw := textWidth(dc, p.status, meta)
			if mw+px(10)+bw <= right-x {
				p.textRight(dc, box(right-mw, top, mw, px(30)), p.status, pal.Text2, meta)
				right -= mw + px(10)
			}
		}
		if bw > 0 {
			drawMiniBadge(dc, p, p.col(), box(right-bw, top+px(5), bw, px(20)), label, ink)
		}
	}
	p.hLine(dc, r.Left, r.Top+px(40), w, p.col().Border)
	p.hLine(dc, r.Left, r.Top+px(64)-1, w, p.col().SoftBorder)
	y := r.Top + px(41)
	detail, focus := "详情", "响应详情"
	if a.detailsOpen {
		detail, focus = "收起", "收起响应详情"
	}
	a.respHidden = a.respHidden[:0]
	a.respModeAnchor = wapi.RECT{}
	// Priority order for folding is independent of the left-to-right display order.
	type tool struct {
		key, label, tip string
		width           int32
		priority        int
		active          bool
	}
	items := []tool{
		{"api-resp-find-open", "查找", "在响应正文中查找", 44, 0, a.respFindOpen},
		{"api-resp-copy", "复制", "复制响应正文", 44, 1, false},
		{"api-resp-export", "导出", "导出响应正文", 44, 3, false},
		{"api-resp-mode", firstNonEmpty(a.respMode, "原文") + " ▾", "响应展示模式", 74, 2, a.respMode != ""},
		{"api-resp-lineno", "行号", "响应行号", 44, 4, a.respLineNo},
		{"api-resp-wrap", "换行", "响应自动换行", 44, 5, a.respWrap},
	}
	if a.response != nil && a.response.truncate {
		items[2] = tool{"api-resp-export", "导出预览", "仅导出截断预览（非完整响应）", 72, 3, false}
	}
	rightW := min(px(78), w/2)
	available := w - rightW
	visible := 0
	for rank := range items {
		for _, it := range items {
			if it.priority == rank {
				available -= px(it.width)
			}
		}
		if available < 0 {
			break
		}
		visible++
	}
	x = r.Left
	for _, it := range items {
		disabled := !has && it.key != "api-resp-find-open"
		if it.priority >= visible {
			if it.key == "api-resp-mode" {
				for _, m := range d.toolPopupItems(it.key) {
					m.disabled = disabled
					a.respHidden = append(a.respHidden, m)
				}
			} else {
				a.respHidden = append(a.respHidden, toolPopupItem{title: it.label, value: it.key, checked: it.active, disabled: disabled})
			}
			continue
		}
		if it.key == "api-resp-mode" {
			d.drawAPIToolbarSeparator(dc, x, y, y+px(22))
		}
		b := box(x, y, px(it.width), px(22))
		if it.key == "api-resp-mode" {
			a.respModeAnchor = b
		}
		d.drawAPIGhostButton(dc, b, it.label, apiGhostButtonStyle{hover: d.hoverIn(b), active: it.active, disabled: disabled})
		d.hits.addFocus(b, act(it.key, "", 0), it.tip)
		x = b.Right
	}
	det := box(r.Right-rightW, y, rightW*6/10, px(22))
	more := box(det.Right, y, r.Right-det.Right, px(22))
	d.drawAPIGhostButton(dc, det, detail, apiGhostButtonStyle{hover: d.hoverIn(det), active: a.detailsOpen, disabled: !has && !a.detailsOpen})
	d.drawAPIGhostButton(dc, more, "···", apiGhostButtonStyle{hover: d.hoverIn(more)})
	a.respOverflowAnchor = more
	d.hits.addFocus(more, act("api-resp-overflow", "", 0), "更多响应操作")
	return det, focus
}
