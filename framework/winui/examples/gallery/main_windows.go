// Command gallery is an interactive reference for the public WinUI packages.
package main

import (
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	buttons host.CommandID = iota + 1
	form
	choice
	table
	navigation
	feedback
	plots
	palette
	textViews
	pages
	theme
	copyCode
	advance
	restart
	toggle
	submit
	less
	more
	search
	cityA
	cityB
	cityC
	cityD
	ascending
	descending
	rows
	scroll
	copyRows
	applyCell
	cancelCell
	home
	inbox
	archive
	closeInbox
	closeArchive
	prevTab
	nextTab
	resetTabs
	notify
	warn
	file
	folder
	message
	date
	gap
	indigo
	blue
	green
	backdropSolid
	backdropMica
	backdropAcrylic
	scrollForm
	opacitySliderCmd
	pagerPrev
	pagerNext
	showLog
	showDiff
	toggleNav
	logRow
	diffRow
)

type gallery struct {
	page                                    host.CommandID
	pageGeneration                          uint64
	dark, locked, cityDesc, reverse, breaks bool
	accent                                  gfx.Accent
	backdrop                                host.Backdrop // requested tab, not the current material
	progress                                int
	toast                                   widget.Feedback
	user, password, notes                   host.Edit
	company, contact, email, address        host.Edit
	formScroll                              widget.ScrollView
	formView                                gfx.Rect
	validationBottom                        int32
	window                                  *host.Window
	opacitySlider                           widget.Slider
	pager                                   widget.Pager
	number                                  widget.NumberEdit
	fields                                  []widget.Field
	city                                    widget.ComboBox
	tabs                                    widget.TabBar
	table                                   widget.Table
	editing                                 uint64
	cell                                    host.Edit
	cityEdits                               map[uint64]string
	cols                                    []widget.Column
	bar                                     widget.ScrollBar
	wheel                                   int
	plot                                    widget.Plot
	textPreview
	editErr error
}

func newGallery() *gallery {
	g := &gallery{page: buttons, progress: 2}
	g.initTextPreview()
	g.user = host.Edit{Placeholder: "输入名称后按回车", Submit: submit}
	g.password = host.Edit{Placeholder: "仅输入演示文本", Password: true, Submit: submit}
	g.number = widget.NumberEdit{Edit: host.Edit{Value: "3", Submit: submit}, Min: 1, Max: 10}
	g.notes = host.Edit{Multiline: true, Placeholder: "支持多行中文输入，回车换行"}
	g.company = host.Edit{Placeholder: "公司或项目名称"}
	g.contact = host.Edit{Placeholder: "联系人"}
	g.email = host.Edit{Placeholder: "name@example.com"}
	g.address = host.Edit{Placeholder: "收货或办公地址"}
	g.opacitySlider = widget.Slider{Min: 128, Max: 255, Step: 1, Value: 255}
	g.pager = widget.Pager{Page: 1, PageSize: 1000}
	g.fields = []widget.Field{{Edit: &g.user, Required: true}, {Edit: &g.number.Edit, Required: true, Validate: g.number.Validate}}
	g.city.Query.Placeholder = "输入城市名后按回车"
	g.table.Selection = &widget.RowSelection{}
	g.cols = []widget.Column{{Key: 1, Label: "编号", Width: 98, Sort: 1}, {Key: 2, Label: "城市", Width: 112}, {Key: 3, Label: "处理进度"}}
	g.resetTabs()
	return g
}

func (g *gallery) resetTabs() {
	g.tabs = widget.TabBar{Active: home, Pages: []widget.PageTab{
		{Command: home, Label: "概览"}, {Command: inbox, Close: closeInbox, Label: "收件箱"}, {Command: archive, Close: closeArchive, Label: "归档"},
	}}
}

func box(l, t, r, b int32) gfx.Rect { return gfx.Rect{Left: l, Top: t, Right: r, Bottom: b} }

func (g *gallery) side(f *host.Frame, b gfx.Rect) {
	px, c := f.Px, f.Theme
	f.Fill(b, c.SidebarSurface)
	f.Fill(box(b.Right-1, b.Top, b.Right, b.Bottom), c.Border)
	l, r, t := b.Left+px(12), b.Right-px(12), b.Top+px(20)
	// Four tiles echo the four panes in a window.
	for i := range int32(4) {
		x, y := l+px(5+13*(i%2)), t+px(3+13*(i/2))
		ink := c.Accent
		if i == 1 {
			ink = c.Success
		}
		widget.Panel(f, box(x, y, x+px(11), y+px(11)), px(3), ink, ink)
	}
	f.Text(box(l+px(40), t, r, t+px(30)), gfx.FontEmptyTitle, c.Text, "WinUI Gallery", gfx.AlignLeft)
	t += px(58)
	for i, p := range catalog {
		row := box(l, t, r, t+px(36))
		s := f.Hit(f.ID(uint64(p.cmd)), p.cmd, row)
		role, ink, num := gfx.FontNav, c.Text, c.Muted
		fill, edge := c.SidebarSurface, c.SidebarSurface
		if s.Hovered || s.Focused {
			fill, edge = c.Hover, c.Hover
		}
		if p.cmd == g.page {
			role, ink, num = gfx.FontNavActive, c.AccentText, c.AccentText
			fill, edge = c.AccentSoft, c.AccentSoft
		}
		if s.Focused {
			edge = c.Accent
		}
		widget.Panel(f, row, px(7), edge, fill)
		f.Text(box(l, t, l+px(40), row.Bottom), gfx.FontTableMono, num, fmt.Sprintf("%02d", i+1), gfx.AlignCenter)
		f.Text(box(l+px(42), t, r, row.Bottom), role, ink, p.label, gfx.AlignLeft)
		t += px(42)
	}
	f.Text(box(l+px(6), b.Bottom-px(42), r, b.Bottom-px(14)), gfx.FontSub, c.Muted, fmt.Sprintf("%d DPI   /   %d%%", f.DPI, f.DPI*100/96), gfx.AlignLeft)
}

func (g *gallery) Draw(f *host.Frame) {
	b, c, px := f.Bounds, f.Theme, f.Px
	if f.Backdrop() == host.BackdropNone {
		f.Fill(b, c.WorkspaceSurface)
	}
	p := catalog[g.page-buttons]
	compact := b.Right-b.Left < px(770) || b.Bottom-b.Top < px(120+42*int32(len(catalog)))
	pad := px(24)
	if compact {
		pad = px(14)
	} else {
		rail := box(b.Left, b.Top, b.Left+px(182), b.Bottom)
		g.side(f, rail)
		b.Left = rail.Right
	}
	l, t, r, z := b.Left+pad, b.Top+pad, b.Right-pad, b.Bottom-pad
	if compact {
		widget.Button(f, f.ID(uint64(pages)), pages, box(l, t, l+px(152), t+px(32)), p.label, widget.Dropdown)
	} else {
		f.Text(box(l, t, r-px(108), t+px(32)), gfx.FontEmptyTitle, c.Text, p.label, gfx.AlignLeft)
	}
	widget.Switch(f, f.ID(uint64(theme)), theme, box(r-px(86), t, r, t+px(32)), "深色", g.dark, false)
	t += px(39)
	if z-t >= px(411) {
		hintInk := c.Muted
		if f.Backdrop() != host.BackdropNone {
			hintInk = c.Text
		}
		f.Text(box(l, t, r, t+px(24)), gfx.FontBody, hintInk, p.hint, gfx.AlignLeft)
		t += px(38)
	}
	// Preserve the entire preview before spending spare height on source.
	previewMin := px(242)
	if g.page == palette {
		// Keep both tab strips, all swatches, status and slider above the code.
		previewMin = px(310)
	}
	codeH := min(px(198), max(px(42), z-t-previewMin))
	split := z - codeH - pad
	widget.Panel(f, box(l, t, r, split), px(10), c.CardBorder, c.CardSurface)
	x, end := l+px(18), r-px(18)
	f.Text(box(x, t+px(6), end, t+px(36)), gfx.FontPanelTitle, c.Text, "交互预览", gfx.AlignLeft)
	f.Text(box(x+px(95), t+px(6), end, t+px(36)), gfx.FontTableMono, c.AccentText, p.api, gfx.AlignRight)
	f.Fill(box(l+1, t+px(42), r-1, t+px(42)+1), c.SoftBorder)
	g.editErr = nil
	f.PushID(uint64(g.page))
	g.preview(f, box(x, t+px(50), end, split-px(10)))
	f.PopID()
	t = z - codeH
	widget.Panel(f, box(l, t, r, z), px(10), c.CardBorder, c.Bar)
	f.Text(box(x, t, end-px(110), t+px(42)), gfx.FontPanelTitle, c.Text, "Go 示例代码", gfx.AlignLeft)
	widget.Button(f, f.ID(uint64(copyCode)), copyCode, box(end-px(88), t+px(6), end, t+px(36)), "复制代码", 0)
	t += px(47)
	lines := strings.Split(p.code, "\n")
	line := min(px(25), max(px(18), (z-t-px(6))/int32(len(lines))))
	for i, s := range lines {
		if t+line > z {
			break
		}
		f.Text(box(x, t, x+px(16), t+line), gfx.FontTableMono, c.Muted, fmt.Sprint(i+1), gfx.AlignRight)
		f.Text(box(x+px(32), t, end, t+line), gfx.FontMono, c.Text, s, gfx.AlignLeft)
		t += line
	}
	g.toast.Draw(f)
}

func (g *gallery) copy(w *host.Window, text string) {
	generation := g.pageGeneration
	done := func(err error) {
		if generation != g.pageGeneration {
			return
		}
		if err != nil {
			g.toast.Toast(w, err.Error(), true)
		} else {
			g.toast.Toast(w, "已复制到剪贴板", false)
		}
	}
	if err := w.CopyText(text, done); err != nil {
		done(err)
	}
}

func (g *gallery) Activate(w *host.Window, id host.WidgetID, cmd host.CommandID) {
	g.window = w
	if cmd >= buttons && cmd < pages {
		if g.page != cmd {
			g.pageGeneration++
			g.toast = widget.Feedback{}
		}
		g.editing = 0
		g.page = cmd
		return
	}
	switch cmd {
	case pages:
		items := make([]widget.MenuItem, len(catalog))
		for i, p := range catalog {
			items[i] = widget.MenuItem{Command: p.cmd, Label: p.label, Checked: g.page == p.cmd}
		}
		widget.OpenMenu(w, id, items)
	case theme:
		g.dark = !g.dark
		w.SetTheme(gfx.NewTheme(g.dark, g.accent))
		w.SetBackdropTint(galleryBackdropTint(g.backdrop, g.dark))
	case copyCode:
		g.copy(w, catalog[g.page-buttons].code)
	default:
		g.interact(w, id, cmd)
	}
}

// galleryBackdropTint 按材质与深浅主题选择底色染色：Mica 保持原生壁纸采样的
// 通透感（0 染色），Acrylic 用主题底色稳定亮/暗桌面上的文字可读性。
func galleryBackdropTint(kind host.Backdrop, dark bool) uint8 {
	if kind != host.BackdropAcrylic {
		// Zero lets WinUI adjust legacy blur and clear it if Mica recovers.
		return 0
	}
	if dark {
		return 168
	}
	return 112
}

func run(smoke bool) error {
	return host.Run(func(a *host.App) error {
		g := newGallery()
		w, err := a.Open(host.Options{Title: "WinUI  ·  控件展示", Width: 980, Height: 686, MinWidth: 540, MinHeight: 542}, g)
		if err != nil {
			return err
		}
		g.window = w
		if !smoke {
			return nil
		}
		defer w.Close()
		for range 2 {
			for _, p := range catalog {
				g.Activate(w, 0, p.cmd)
				w.Invalidate()
				if w.Snapshot() == nil || g.editErr != nil || (g.page == table && g.table.Visible < 1) {
					return fmt.Errorf("gallery %s preview failed (%v)", p.label, g.editErr)
				}
			}
			g.Activate(w, 0, theme)
		}
		return nil
	})
}

func main() {
	smoke := flag.Bool("smoke", false, "check all previews on a private desktop")
	flag.Parse()
	start := func() int {
		if err := run(*smoke); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	}
	if *smoke {
		os.Exit(host.RunChecks(20*time.Second, start))
	}
	os.Exit(start())
}
