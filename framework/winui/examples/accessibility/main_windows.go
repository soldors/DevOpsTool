// Command accessibility demonstrates opt-in read-only accessibility for custom-drawn
// controls using public WinUI APIs only. Native EDIT accessibility is left to the
// system and is never re-published by custom semantics. Supports -smoke on a private desktop.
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
	exampleWindowName = "P20A 自绘无障碍示例窗口"

	exampleWidgetFirst  host.WidgetID = 0xA101
	exampleWidgetSecond host.WidgetID = 0xA102
	exampleWidgetStatus host.WidgetID = 0xA103

	exampleCmdFirst  host.CommandID = 1
	exampleCmdSecond host.CommandID = 2
	exampleCmdStatus host.CommandID = 3

	exampleCmdExit host.CommandID = 9
)

type exampleView struct {
	windowName string
	focusHint  string
	lastActive host.WidgetID
	buttons    int

	rFirst, rSecond, rStatus gfx.Rect

	// Reused scratch slice: host must copy values, never retain this backing array.
	nodeScratch []host.AccessibilityNode
}

func newExampleView() *exampleView {
	return &exampleView{
		windowName:  exampleWindowName,
		nodeScratch: make([]host.AccessibilityNode, 3, 3),
	}
}

func (v *exampleView) Draw(f *host.Frame) {
	c, px := f.Theme, f.Px
	f.Fill(f.Bounds, c.PageCanvas)
	left, right := f.Px(20), f.Bounds.Right-px(20)
	y := f.Bounds.Top + px(16)

	f.Text(gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + px(26)}, gfx.FontModalTitle, c.Text, "自绘控件只读无障碍", gfx.AlignLeft)
	y += px(42)

	// Custom drawn buttons via widget.Button (semantic tokens only).
	v.rFirst = gfx.Rect{Left: left, Top: y, Right: left + px(132), Bottom: y + px(32)}
	widget.Button(f, exampleWidgetFirst, exampleCmdFirst, v.rFirst, "第一个自绘按钮", widget.Primary)
	y += px(44)

	v.rSecond = gfx.Rect{Left: left, Top: y, Right: left + px(132), Bottom: y + px(32)}
	widget.Button(f, exampleWidgetSecond, exampleCmdSecond, v.rSecond, "第二个自绘按钮", widget.Style(0))
	y += px(52)

	// Custom drawn status row (explicit f.Hit; not a native child HWND).
	v.rStatus = gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + px(28)}
	v.hitStatus(f, v.rStatus)
	widget.Panel(f, v.rStatus, px(6), c.Border, c.CardSurface)
	f.Text(gfx.Rect{Left: v.rStatus.Left + px(10), Top: v.rStatus.Top, Right: v.rStatus.Right - px(8), Bottom: v.rStatus.Bottom}, gfx.FontBody, c.Text, v.focusHint, gfx.AlignLeft)

	// Fill reused scratch slice with current-frame geometry and explicit names.
	v.nodeScratch[0] = host.AccessibilityNode{
		ID: exampleWidgetFirst, Role: host.AccessibilityRoleButton,
		Name: "第一个自绘按钮", Enabled: true, Rect: v.rFirst,
	}
	v.nodeScratch[1] = host.AccessibilityNode{
		ID: exampleWidgetSecond, Role: host.AccessibilityRoleButton,
		Name: "第二个自绘按钮", Enabled: true, Rect: v.rSecond,
	}
	v.nodeScratch[2] = host.AccessibilityNode{
		ID: exampleWidgetStatus, Role: host.AccessibilityRoleStatus,
		Name: "自定义状态行", Enabled: true, Rect: v.rStatus,
	}
}

func (v *exampleView) hitStatus(f *host.Frame, r gfx.Rect) {
	f.Hit(exampleWidgetStatus, exampleCmdStatus, r)
}

// AccessibilityContent explicitly enables read-only semantics for this view.
// Names are fixed explicit labels, never derived from business data.
func (v *exampleView) AccessibilityContent() host.AccessibilityContent {
	return host.AccessibilityContent{
		WindowName: v.windowName,
		Enabled:    true,
		Nodes:      v.nodeScratch,
	}
}

func (v *exampleView) Activate(w *host.Window, _ host.WidgetID, c host.CommandID) {
	switch c {
	case exampleCmdFirst:
		v.lastActive = exampleWidgetFirst
		v.focusHint = "已点击第一个按钮"
		v.buttons++
	case exampleCmdSecond:
		v.lastActive = exampleWidgetSecond
		v.focusHint = "已点击第二个按钮"
		v.buttons++
	case exampleCmdStatus:
		v.lastActive = exampleWidgetStatus
		v.focusHint = "已激活状态行"
		v.buttons++
	case exampleCmdExit:
		w.Close()
	default:
		return
	}
	w.Invalidate()
}

func run(smoke bool) error {
	return host.Run(func(a *host.App) error {
		v := newExampleView()
		w, err := a.Open(host.Options{
			Title: "WinUI P20A 无障碍示例", Width: 468, Height: 320,
			MinWidth: 440, MinHeight: 300, Theme: gfx.DefaultTheme(false),
		}, v)
		if err != nil {
			return err
		}
		if smoke {
			defer w.Close()
			if w.Snapshot() == nil {
				return fmt.Errorf("missing initial frame")
			}
			snap, ok := w.AccessibilitySnapshot()
			if !ok || snap.WindowName != exampleWindowName || len(snap.Nodes) != 3 {
				return fmt.Errorf("expected explicit semantic root snapshot, got ok=%v %+v", ok, snap)
			}
			v.Activate(w, exampleWidgetFirst, exampleCmdFirst)
			v.Activate(w, exampleWidgetSecond, exampleCmdSecond)
			if v.buttons != 2 {
				return fmt.Errorf("custom button activation count = %d", v.buttons)
			}
		}
		return nil
	})
}

func main() {
	smoke := flag.Bool("smoke", false, "run private-desktop smoke check and exit")
	flag.Parse()
	if *smoke {
		os.Exit(host.RunChecks(30*time.Second, func() int {
			if err := run(true); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			return 0
		}))
	}
	if err := run(false); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
