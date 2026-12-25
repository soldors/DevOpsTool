package main

import (
	"fmt"

	"github.com/twgh/xcgui/wapi"
)

// paintResultSetStrip 在结果页签栏下、网格表头上方绘制多结果集切换条。
// 仅在 result.sets 多于一个时由 paintResults 调用，因此单结果集布局保持不变。
func (d *nativeWindow) paintResultSetStrip(dc uintptr, r wapi.RECT, res *resultSnapshot) {
	p, px := d.painter, d.px
	pal, c := d.ws(), d.painter.col()
	p.fillRect(dc, r, pal.Surface)
	p.hLine(dc, r.Left, r.Bottom-1, r.Right-r.Left, pal.Border)
	x := r.Left + px(10)
	end := r.Right - px(10)
	for i, set := range res.sets {
		if set == nil {
			continue
		}
		label := fmt.Sprintf("结果集 %d (%d行)", i+1, set.eivedRows)
		if set.truncated {
			label += " +"
		}
		w := textWidth(dc, p.status, label) + px(20)
		w = max(px(56), w)
		if x+w > end {
			if x < end {
				p.textLeft(dc, box(x, r.Top, end-x, r.Bottom-r.Top), p.status, pal.Text3, "…")
			}
			break
		}
		rr := box(x, r.Top+px(3), w, px(22))
		active := i == res.activeSet
		if active {
			aaFillRoundRect(dc, p, rr, px(11), pal.AccentSoft)
			aaStrokeRoundRect(dc, p, rr, px(11), pal.Accent, 1)
		} else if d.hoverIn(rr) {
			aaFillRoundRect(dc, p, rr, px(11), c.Hover)
		}
		ink := pal.Text2
		if active {
			ink = pal.Accent
		}
		p.textCenter(dc, rr, p.status, ink, label)
		d.hits.addFocus(rr, act("result-set-select", "", i), fmt.Sprintf("切换到结果集 %d", i+1))
		x += w + px(6)
	}
}
