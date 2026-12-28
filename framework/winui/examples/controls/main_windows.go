// Command controls is an offline work queue with a million virtual records.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	table host.CommandID = iota + 1
	groups
	scroll
	theme
	choose
	copyRow
	locate
	pending
	asc
	desc
	source
	small
	large
)

type desk struct {
	list                                widget.Table
	tree                                widget.Tree
	cols                                []widget.Column
	bar                                 widget.ScrollBar
	feedback                            widget.Feedback
	dark, onlyPending, reverse, compact bool
	wheel                               int
	info                                string
}

func newDesk() *desk {
	d := &desk{info: "右键复制编号，拖动表头分隔线调整列宽"}
	d.cols = []widget.Column{{Key: 1, Label: "工单编号", Width: 145, Sort: 1}, {Key: 2, Label: "所属团队", Width: 120}, {Key: 3, Label: "状态", Width: 112}, {Key: 4, Label: "任务名称", MinWidth: 120}}
	nodes := []widget.TreeNode{{Key: 1, Label: "全部团队", Expanded: true}}
	for i, label := range teams {
		nodes = append(nodes, widget.TreeNode{Key: uint64(i + 2), Label: label, Depth: 1})
	}
	if err := d.tree.Reset(nodes); err != nil {
		panic(err)
	}
	d.tree.Selected = 1
	return d
}

var teams = []string{"设计组", "研发组", "测试组", "交付组"}

func (d *desk) choices() []widget.MenuItem {
	return []widget.MenuItem{{Command: large, Label: "100 万条", Checked: !d.compact}, {Command: small, Label: "1 千条", Checked: d.compact}}
}

// Group and status form a periodic sequence. No row slice or sort is needed.
func (d *desk) sequence() (base, step, total int) {
	base, step, total = 1, 1, 1000000
	if d.compact {
		total = 1000
	}
	if d.tree.Selected > 1 {
		base = int(d.tree.Selected) - 1
		step = 4
		total /= 4
	}
	if d.onlyPending {
		step = 8
		total /= 2
	}
	return
}

func (d *desk) total() int { _, _, n := d.sequence(); return n }
func (d *desk) RowKey(i int) uint64 {
	base, step, n := d.sequence()
	if d.reverse {
		i = n - i - 1
	}
	if d.onlyPending && d.tree.Selected == 1 {
		return uint64(1 + i/4*8 + i%4)
	}
	return uint64(base + step*i)
}
func (d *desk) CellText(i int, col uint64) string {
	k := d.RowKey(i)
	switch col {
	case 1:
		return fmt.Sprintf("#%07d", k)
	case 2:
		return teams[(k-1)%4]
	case 3:
		if (k-1)%8 < 4 {
			return "待处理"
		}
		return "已完成"
	default:
		return []string{"校对设计稿", "更新服务配置", "运行回归测试", "准备交付清单"}[(k-1)%4]
	}
}
func box(l, t, r, b int32) gfx.Rect { return gfx.Rect{Left: l, Top: t, Right: r, Bottom: b} }
func (d *desk) Draw(f *host.Frame) {
	b, px, c := f.Bounds, f.Px, f.Theme
	f.Fill(b, c.WorkspaceSurface)
	x, y, r, z := b.Left+px(16), b.Top+px(14), b.Right-px(16), b.Bottom-px(12)
	f.Text(box(x, y, r-px(380), y+px(32)), gfx.FontModalTitle, c.Text, "工单浏览器", gfx.AlignLeft)
	widget.Switch(f, f.ID(9), theme, box(r-px(349), y, r-px(260), y+px(32)), "深色", d.dark, false)
	widget.Button(f, f.ID(10), choose, box(r-px(240), y, r-px(130), y+px(32)), "选择文件", 0)
	widget.Button(f, f.ID(11), locate, box(r-px(118), y, r, y+px(32)), "粘贴并定位", widget.Primary)
	y += px(46)
	widget.Select(f, f.ID(12), source, box(x, y, x+px(128), y+px(32)), d.choices(), "数据量", false)
	widget.CheckBox(f, f.ID(13), pending, box(x+px(148), y, x+px(267), y+px(32)), "仅待处理", d.onlyPending, false)
	widget.Radio(f, f.ID(14), asc, box(x+px(277), y, x+px(365), y+px(32)), "升序", !d.reverse, false)
	widget.Radio(f, f.ID(15), desc, box(x+px(370), y, x+px(459), y+px(32)), "降序", d.reverse, false)
	copyBox := box(r-px(118), y, r, y+px(32))
	style := widget.Style(0)
	if d.list.Selected == 0 {
		style = widget.Disabled
	}
	widget.Button(f, f.ID(16), copyRow, copyBox, "复制编号", style)
	d.feedback.Tooltip(f, f.ID(16), copyBox, "先选中一条工单，再复制编号")
	y += px(46)
	left := x + px(168)
	widget.Panel(f, box(x, y, left-px(12), z-px(42)), px(8), c.Border, c.CardSurface)
	d.tree.Draw(f, f.ID(3), groups, box(x+px(5), y+px(8), left-px(17), z-px(48)))
	total := d.total()
	d.list.Draw(f, f.ID(4), table, box(left, y, r-px(14), z-px(42)), d.cols, total, d)
	d.bar.Draw(f, f.ID(5), scroll, box(r-px(14), y+px(32), r, z-px(42)), total, d.list.Visible, d.list.Offset)
	end := min(total, d.list.Offset+d.list.Visible)
	widget.Progress(f, box(left, z-px(39), r, z-px(35)), float64(end)/float64(total))
	f.Text(box(x, z-px(27), r-px(205), z), gfx.FontSub, c.Muted, d.info, gfx.AlignLeft)
	f.Text(box(r-px(203), z-px(27), r, z), gfx.FontSub, c.Text, fmt.Sprintf("%d – %d / %d", d.list.Offset+1, end, total), gfx.AlignRight)
	d.feedback.Draw(f)
}
func (d *desk) Drag(id host.WidgetID, c host.CommandID, p gfx.Point, start bool) bool {
	if c == scroll {
		d.list.Offset = d.bar.Drag(p.Y, start)
		return true
	}
	return c == table && d.list.Resize(d.cols, id, p.X, start)
}
func (d *desk) Wheel(_ gfx.Point, delta int) {
	d.wheel += delta
	d.list.Offset = max(0, min(d.list.Offset-3*(d.wheel/120), d.total()-d.list.Visible))
	d.wheel %= 120
}
func (d *desk) Context(w *host.Window, id host.WidgetID, c host.CommandID, p gfx.Point) {
	if k := d.list.Row(id); c == table && k != 0 {
		d.list.Selected = k
		widget.OpenContextMenu(w, id, p, []widget.MenuItem{{Command: copyRow, Label: "复制编号"}, {Command: locate, Label: "粘贴并定位"}})
	}
}
func (d *desk) find(s string) bool {
	k, e := strconv.ParseUint(strings.TrimPrefix(strings.TrimSpace(s), "#"), 10, 32)
	if e != nil || k == 0 {
		return false
	}
	lo, hi := 0, d.total()
	for lo < hi {
		mid := (lo + hi) / 2
		v := d.RowKey(mid)
		if v == k {
			d.list.Offset = mid
			d.list.Selected = k
			return true
		}
		if (v < k) != d.reverse {
			lo = mid + 1
		} else {
			hi = mid
		}
	}
	return false
}
func (d *desk) Activate(w *host.Window, id host.WidgetID, c host.CommandID) {
	report := func(e error) {
		if e != nil {
			d.feedback.Toast(w, e.Error(), true)
		}
	}
	switch c {
	case table:
		if key := d.list.Row(id); key != 0 {
			d.list.Selected = key
			return
		}
		if d.list.Header(id) != 1 {
			return
		}
		d.reverse = !d.reverse
	case groups:
		if k := d.tree.Node(id); k != 0 {
			d.tree.Selected = k
			if k == 1 {
				d.tree.Toggle(k)
			}
		}
	case source:
		widget.OpenMenu(w, id, d.choices())
		return
	case small, large:
		d.compact = c == small
	case pending:
		d.onlyPending = !d.onlyPending
	case asc, desc:
		d.reverse = c == desc
	case theme:
		d.dark = !d.dark
		w.SetTheme(gfx.DefaultTheme(d.dark))
		return
	case choose:
		path, ok, err := w.ChooseFile(host.FileDialog{Title: "选择文件以预览文件名"})
		if ok {
			d.info = "已选择 " + filepath.Base(path) + " · 未读取文件内容"
		}
		report(err)
		return
	case copyRow:
		if d.list.Selected != 0 {
			report(w.CopyText(fmt.Sprintf("#%07d", d.list.Selected), func(e error) {
				if e == nil {
					d.feedback.Toast(w, "已复制编号", false)
				} else {
					report(e)
				}
			}))
		}
		return
	case locate:
		report(w.ReadText(func(s string, e error) {
			if e != nil {
				report(e)
			} else if !d.find(s) {
				d.feedback.Toast(w, "当前范围内未找到该编号", true)
			} else {
				w.Invalidate()
			}
		}))
		return
	default:
		return
	}
	d.list.Offset, d.list.Selected = 0, 0
	d.cols[0].Sort = 1
	if d.reverse {
		d.cols[0].Sort = -1
	}
}
func run(smoke bool) error {
	return host.Run(func(a *host.App) error {
		d := newDesk()
		w, e := a.Open(host.Options{Title: "WinUI  ·  离线示例", Width: 920, Height: 594, MinWidth: 740, MinHeight: 400, Theme: gfx.DefaultTheme(false)}, d)
		if e != nil {
			return e
		}
		if smoke {
			defer w.Close()
			if w.Snapshot() == nil || d.list.Visible < 1 || !d.find("#0999999") {
				return fmt.Errorf("initial layout or lookup failed")
			}
			d.Activate(w, 0, theme)
			if w.Snapshot() == nil || d.list.Offset+d.list.Visible != d.total() {
				return fmt.Errorf("tail layout failed")
			}
		}
		return nil
	})
}
func main() {
	smoke := flag.Bool("smoke", false, "check the view on a private desktop")
	flag.Parse()
	start := func() int {
		if e := run(*smoke); e != nil {
			fmt.Fprintln(os.Stderr, e)
			return 1
		}
		return 0
	}
	if *smoke {
		os.Exit(host.RunChecks(20*time.Second, start))
	}
	os.Exit(start())
}
