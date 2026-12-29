package widget

import (
	"fmt"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

// Pager is the page state for a page of records. Page is one-based; PageSize
// zero or negative means 20.
type Pager struct {
	Page     int
	PageSize int
	Total    int
	Loading  bool
}

func (p *Pager) pageSize() int {
	if p == nil || p.PageSize <= 0 {
		return 20
	}
	return p.PageSize
}

// TotalPages is at least one, including an empty data set.
func (p *Pager) TotalPages() int {
	if p == nil {
		return 0
	}
	if p.Total <= 0 {
		return 1
	}
	return (p.Total + p.pageSize() - 1) / p.pageSize()
}

func (p *Pager) Clamp() {
	if p == nil {
		return
	}
	p.Total = max(0, p.Total)
	if p.PageSize <= 0 {
		p.PageSize = 20
	}
	total := p.TotalPages()
	if p.Page < 1 {
		p.Page = 1
	}
	if p.Page > total {
		p.Page = total
	}
}

func (p *Pager) Offset() int {
	if p == nil {
		return 0
	}
	page := p.Page
	total := p.TotalPages()
	if page < 1 {
		page = 1
	}
	if page > total {
		page = total
	}
	return (page - 1) * p.pageSize()
}

// Handle performs an enabled previous/next command and reports whether Page
// changed. Loading suppresses both directions to prevent duplicate requests.
func (p *Pager) Handle(cmd, prevCmd, nextCmd host.CommandID) bool {
	if p == nil || cmd == 0 || p.Loading {
		return false
	}
	p.Clamp()
	old := p.Page
	switch {
	case cmd == prevCmd && p.Page > 1:
		p.Page--
	case cmd == nextCmd && p.Page < p.TotalPages():
		p.Page++
	default:
		return false
	}
	return p.Page != old
}

// Draw paints the record/page caption on the left and previous/next buttons
// on the right. Narrow widths truncate caption text and shrink button boxes
// without overlapping.
func (p *Pager) Draw(f *host.Frame, id host.WidgetID, prevCmd, nextCmd host.CommandID, r gfx.Rect) {
	if p == nil || f == nil || r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	p.Clamp()
	c := f.Theme
	font := f.Fonts.Font(gfx.FontBody)
	pw, _ := font.MeasureText(f.DC, "上一页")
	nw, _ := font.MeasureText(f.DC, "下一页")
	bwPrev, bwNext := pw+f.Px(26), nw+f.Px(26)
	minBtn := f.Px(44)
	bwPrev, bwNext = max(bwPrev, minBtn), max(bwNext, minBtn)
	gap := f.Px(4)
	width := r.Right - r.Left
	if bwPrev+bwNext+gap > width {
		half := max(0, (width-gap)/2)
		bwPrev, bwNext = min(bwPrev, half), min(bwNext, half)
	}
	buttonY := min(r.Bottom, r.Top+f.Px(30))
	buttonH := buttonY - r.Top
	right := r.Right
	if nextCmd != 0 && bwNext > 0 {
		style := Style(0)
		if p.Loading || p.Page >= p.TotalPages() {
			style = Disabled
		}
		Button(f, host.HashID(id, 2), nextCmd, rect(right-bwNext, r.Top, right, buttonY), "下一页", style)
		right -= bwNext + gap
	}
	if prevCmd != 0 && bwPrev > 0 {
		style := Style(0)
		if p.Loading || p.Page <= 1 {
			style = Disabled
		}
		Button(f, host.HashID(id, 1), prevCmd, rect(right-bwPrev, r.Top, right, buttonY), "上一页", style)
		right -= bwPrev + gap
	}
	caption := fmt.Sprintf("共 %d 条 · 第 %d / %d 页", p.Total, p.Page, p.TotalPages())
	if p.Loading {
		caption += " · 加载中…"
	}
	if right > r.Left+f.Px(4) && buttonH > 0 {
		f.Text(rect(r.Left, r.Top, right-f.Px(4), r.Bottom), gfx.FontSub, c.Muted, caption, gfx.AlignLeft)
	}
}
