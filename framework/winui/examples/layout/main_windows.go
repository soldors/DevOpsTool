// Command layout demonstrates composable DIP layouts with Arranger.
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
)

const (
	cmdTheme host.CommandID = iota + 1
	cmdNarrow
	cmdStatus
	cmdSubmit
	cmdSplit
	cmdMore
	cmdSide
	cmdReset
)

var (
	topSpecs   = []widget.CellSpec{{Min: 36}, {Grow: 1}}
	mainSpecs  = []widget.CellSpec{{Min: 132}, {Grow: 1}}
	navSpecs   = []widget.CellSpec{{Min: 34}, {Min: 34}, {Min: 34}, {Min: 34}}
	formRows   = []widget.CellSpec{{Min: 32}, {Min: 32}, {Min: 32}}
	formCols   = []widget.CellSpec{{Min: 64}, {Grow: 1}}
	stackSpecs = []widget.CellSpec{
		{Min: 150, MinY: 28, Align: gfx.AlignRight, VAlign: widget.StackTop},
		{Min: 190, MinY: 24, Align: gfx.AlignLeft, VAlign: widget.StackBottom},
	}
)

type layoutView struct {
	arr      widget.Arranger
	side     widget.Split
	tools    widget.Toolbar
	feedback widget.Feedback
	toolList []widget.Tool
	name     host.Edit
	note     host.Edit

	dark, narrow bool
	status       string
	submitted    string
	lastCmd      host.CommandID
	drags        int
	editErr      error

	// Reused destination slices and the last frame's physical rectangles.
	topRow, mainRow, navRow []gfx.Rect
	grid, stack             []gfx.Rect
	toolBox, sideBox        gfx.Rect
	mainBox, formBox        gfx.Rect
	overlayBox              gfx.Rect
	first, second           gfx.Rect
	statusRect              gfx.Rect
}

func newLayoutView() *layoutView {
	v := &layoutView{
		side:     widget.Split{Fraction: 0.24, MinFirst: 128, MinSecond: 280},
		status:   "就绪",
		toolList: []widget.Tool{{Command: cmdTheme, Label: "浅/深"}, {Command: cmdNarrow, Label: "宽/窄"}, {Command: cmdStatus, Label: "切状态"}, {Command: cmdReset, Label: "重置"}},
	}
	v.name.Placeholder = "名称"
	v.note.Placeholder = "备注"
	return v
}

func (v *layoutView) Draw(f *host.Frame) {
	c := f.Theme
	f.Fill(f.Bounds, c.PageCanvas)

	// Toolbar row and the remaining body share one Column calculation.
	v.topRow = v.arr.Column(f, f.Bounds, v.topRow[:0], widget.Padding{Left: 10, Top: 8, Right: 10, Bottom: 8}, 0, topSpecs)
	v.toolBox, v.sideBox = v.topRow[0], v.topRow[1]
	v.tools.Draw(f, f.ID(1), v.toolBox, cmdMore, v.toolList)

	// Persistent sidebar divider. Its Hit and Cursor are registered once here.
	v.first, v.second = v.arr.SplitPane(f, &v.side, f.ID(2), cmdSplit, v.sideBox, widget.Padding{}, widget.Horizontal)
	v.sideBox = v.first
	v.mainBox = v.second

	f.Fill(v.sideBox, c.SidebarSurface)
	f.Hit(f.ID(40), cmdSide, v.sideBox)
	v.navRow = v.arr.Column(f, v.sideBox, v.navRow[:0], widget.Padding{Left: 8, Top: 8, Right: 8, Bottom: 8}, 6, navSpecs)
	for i, r := range v.navRow {
		cmd := cmdSide
		if i == 0 {
			cmd = cmdReset
		}
		widget.Button(f, f.ID(uint64(20+i)), cmd, r, fmt.Sprintf("导航 %d", i+1), 0)
	}

	v.mainRow = v.arr.Column(f, v.mainBox, v.mainRow[:0], widget.Padding{Left: 10, Top: 10, Right: 10, Bottom: 10}, 8, mainSpecs)
	v.formBox, v.overlayBox = v.mainRow[0], v.mainRow[1]
	f.Fill(v.formBox, c.CardSurface)

	// Grid form: the same rects drive labels, native edits and the button.
	v.grid = v.arr.Grid(f, v.formBox, v.grid[:0], widget.Padding{Left: 10, Top: 8, Right: 10, Bottom: 8}, 6, 10, formRows, formCols)
	f.Text(v.grid[0], gfx.FontBody, c.Muted, "名称", gfx.AlignLeft)
	f.Text(v.grid[2], gfx.FontBody, c.Muted, "备注", gfx.AlignLeft)
	_, err1 := widget.TextFieldIn(f, f.ID(10), &v.name, v.grid[1], v.formBox)
	_, err2 := widget.TextFieldIn(f, f.ID(11), &v.note, v.grid[3], v.formBox)
	if err1 != nil {
		v.editErr = err1
	} else if err2 != nil {
		v.editErr = err2
	} else {
		v.editErr = nil
	}
	widget.Button(f, f.ID(12), cmdSubmit, v.grid[5], "应用", widget.Primary)

	// Stack status overlay: same inner box, aligned layers, explicit hit order.
	v.stack = v.arr.Stack(f, v.overlayBox, v.stack[:0], widget.Padding{}, stackSpecs)
	v.statusRect = v.stack[0]
	f.Fill(v.stack[0], c.AccentSoft)
	f.Hit(f.ID(30), cmdStatus, v.stack[0])
	f.Text(v.stack[0], gfx.FontBody, c.Text, v.status, gfx.AlignCenter)
	f.Fill(v.stack[1], c.Hover)
	f.Text(v.stack[1], gfx.FontSub, c.Muted, "点击状态胶囊切换 · 拖动分隔条调宽", gfx.AlignLeft)
	v.feedback.Draw(f)
}

func (v *layoutView) Activate(w *host.Window, _ host.WidgetID, cmd host.CommandID) {
	v.lastCmd = cmd
	switch cmd {
	case cmdTheme:
		v.dark = !v.dark
		if w != nil {
			w.SetTheme(gfx.DefaultTheme(v.dark))
		}
	case cmdNarrow:
		v.narrow = !v.narrow
	case cmdStatus:
		switch v.status {
		case "就绪":
			v.status = "已同步"
		case "已同步":
			v.status = "待复核"
		default:
			v.status = "就绪"
		}
	case cmdSubmit:
		v.submitted = v.name.Value + "|" + v.note.Value
	case cmdReset:
		v.name.Value, v.note.Value = "", ""
		v.submitted = ""
	case cmdMore:
		v.tools.OpenMore(w)
	}
}

func (v *layoutView) Drag(_ host.WidgetID, cmd host.CommandID, pt gfx.Point, start bool) bool {
	if cmd != cmdSplit {
		return false
	}
	v.drags++
	return v.side.Drag(pt, start)
}

func contained(outer, inner gfx.Rect) bool {
	return inner.Left >= outer.Left && inner.Top >= outer.Top && inner.Right <= outer.Right && inner.Bottom <= outer.Bottom &&
		inner.Right > inner.Left && inner.Bottom > inner.Top
}

func disjoint(a, b gfx.Rect) bool {
	return a.Right <= b.Left || b.Right <= a.Left || a.Bottom <= b.Top || b.Bottom <= a.Top
}

func run(smoke bool) error {
	v := newLayoutView()
	return host.Run(func(a *host.App) error {
		w, e := a.Open(host.Options{Title: "WinUI  ·  布局示例", Width: 760, Height: 520, MinWidth: 420, MinHeight: 340, Theme: gfx.DefaultTheme(false)}, v)
		if e != nil {
			return e
		}
		if smoke {
			defer w.Close()
			w.Invalidate()
			img := w.Snapshot()
			if img == nil || len(v.grid) != len(formRows)*len(formCols) || len(v.stack) != len(stackSpecs) {
				return fmt.Errorf("initial layout failed")
			}
			frame := gfx.Rect{Right: int32(img.Rect.Dx()), Bottom: int32(img.Rect.Dy())}
			for i, r := range v.grid {
				if !contained(frame, r) {
					return fmt.Errorf("grid[%d]=%v outside frame %v", i, r, frame)
				}
			}
			for i, r := range v.stack {
				if !contained(frame, r) {
					return fmt.Errorf("stack[%d]=%v outside frame %v", i, r, frame)
				}
			}
			if !disjoint(v.sideBox, v.mainBox) || !disjoint(v.formBox, v.overlayBox) {
				return fmt.Errorf("panes overlap")
			}
			v.name.Value, v.note.Value = "布局输入", "中文备注"
			v.name.RequestFocus()
			w.Invalidate()
			if w.Snapshot() == nil || v.editErr != nil {
				return fmt.Errorf("managed edit failed: %v", v.editErr)
			}
			v.Activate(w, 0, cmdSubmit)
			if v.submitted != "布局输入|中文备注" {
				return fmt.Errorf("form submit failed: %q", v.submitted)
			}
			before := v.side.Fraction
			gripX := (v.sideBox.Right + v.mainBox.Left) / 2
			gripY := (v.sideBox.Top + v.sideBox.Bottom) / 2
			if !v.Drag(0, cmdSplit, gfx.Point{X: gripX, Y: gripY}, true) ||
				!v.Drag(0, cmdSplit, gfx.Point{X: gripX + 40, Y: gripY}, false) {
				return fmt.Errorf("split drag failed")
			}
			if v.side.Fraction == before {
				return fmt.Errorf("split fraction unchanged")
			}
			v.Activate(w, 0, cmdStatus)
			v.Activate(w, 0, cmdTheme)
			v.Activate(w, 0, cmdNarrow)
			w.Invalidate()
			if w.Snapshot() == nil || v.status != "已同步" || !v.dark || !v.narrow {
				return fmt.Errorf("state update failed")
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
