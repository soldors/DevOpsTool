// Command accessibility demonstrates opt-in read-only accessibility for custom-drawn
// controls using public WinUI APIs only, plus the P36 hierarchical UIA extension,
// read-only virtual table Grid/GridItem metadata, native Edit non-duplication,
// scoped shortcut conflict feedback and high-contrast theme/focus-frame preview.
// Native EDIT accessibility is left to the system and is never re-published by custom
// semantics. Supports -smoke on a private desktop.
package main

import (
	"errors"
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

	exampleWidgetTable host.WidgetID = 0xA110
	exampleWidgetEdit  host.WidgetID = 0xA111
	exampleWidgetHC    host.WidgetID = 0xA112
	exampleWidgetCF    host.WidgetID = 0xA113

	exampleCmdFirst    host.CommandID = 1
	exampleCmdSecond   host.CommandID = 2
	exampleCmdStatus   host.CommandID = 3
	exampleCmdHC       host.CommandID = 4
	exampleCmdConflict host.CommandID = 5
	exampleCmdSave     host.CommandID = 6
	exampleCmdTableRow host.CommandID = 7

	exampleCmdExit host.CommandID = 9

	exampleEditName = "原生编辑框（由系统 UIA 暴露）"
)

type exampleRow struct {
	name  string
	state string
}

var exampleRows = []exampleRow{
	{name: "按钮甲", state: "可用"},
	{name: "表格行乙", state: "可见"},
	{name: "焦点丙", state: "只读语义"},
}

type exampleSource struct{}

func (exampleSource) RowKey(i int) uint64 { return uint64(9001 + i) }
func (exampleSource) CellText(i int, col uint64) string {
	if i < 0 || i >= len(exampleRows) {
		return ""
	}
	if col == 201 {
		return exampleRows[i].name
	}
	return exampleRows[i].state
}

type exampleView struct {
	windowName string
	focusHint  string
	lastActive host.WidgetID
	buttons    int

	rFirst, rSecond, rStatus gfx.Rect
	rEdit, rTable, rHC, rCF  gfx.Rect
	lastTableNodes           []host.AccessibilityTreeNode
	treeScratch              []host.AccessibilityTreeNode

	edit       host.Edit
	table      widget.Table
	tableCols  []widget.Column
	conflict   string
	saveCount  int
	hcEnabled  bool
	lastCanvas gfx.Color

	// Reused scratch slice: host must copy values, never retain this backing array.
	nodeScratch []host.AccessibilityNode
}

func newExampleView() *exampleView {
	return &exampleView{
		windowName:  exampleWindowName,
		nodeScratch: make([]host.AccessibilityNode, 3, 3),
		edit:        host.Edit{Placeholder: "原生输入框"},
		tableCols: []widget.Column{
			{Key: 201, Label: "组件", Width: 140},
			{Key: 202, Label: "状态", Width: 120},
		},
		focusHint: "就绪：Ctrl+S 触发保存演示",
	}
}

func (v *exampleView) Draw(f *host.Frame) {
	c, px := f.Theme, f.Px
	v.lastCanvas = c.PageCanvas
	f.Fill(f.Bounds, c.PageCanvas)
	left, right := f.Px(20), f.Bounds.Right-px(20)
	y := f.Bounds.Top + px(16)

	f.Text(gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + px(26)}, gfx.FontModalTitle, c.Text, "自绘控件只读无障碍", gfx.AlignLeft)
	y += px(42)

	// Original three P20 hit targets keep their exact relative positions and geometry.
	v.rFirst = gfx.Rect{Left: left, Top: y, Right: left + px(132), Bottom: y + px(32)}
	widget.Button(f, exampleWidgetFirst, exampleCmdFirst, v.rFirst, "第一个自绘按钮", widget.Primary)
	y += px(44)

	v.rSecond = gfx.Rect{Left: left, Top: y, Right: left + px(132), Bottom: y + px(32)}
	widget.Button(f, exampleWidgetSecond, exampleCmdSecond, v.rSecond, "第二个自绘按钮", widget.Style(0))
	y += px(52)

	// Custom drawn status row (explicit f.Hit; not a native child HWND). Full width, never occluded.
	v.rStatus = gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + px(28)}
	v.hitStatus(f, v.rStatus)
	widget.Panel(f, v.rStatus, px(6), c.Border, c.CardSurface)
	f.Text(gfx.Rect{Left: v.rStatus.Left + px(10), Top: v.rStatus.Top, Right: v.rStatus.Right - px(8), Bottom: v.rStatus.Bottom}, gfx.FontBody, c.Text, v.focusHint, gfx.AlignLeft)

	// P36 additions below status row (outside the P20 clickable rectangles).
	y += px(38)
	f.Text(gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + px(20)}, gfx.FontBody, c.Muted, "原生 Edit（系统直接暴露，不重复代理）", gfx.AlignLeft)
	y += px(24)
	v.rEdit = gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + px(28)}
	_, _ = f.Edit(exampleWidgetEdit, &v.edit, v.rEdit, f.Bounds)
	y += px(38)

	v.rTable = gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + px(120)}
	v.table.Draw(f, exampleWidgetTable, exampleCmdTableRow, v.rTable, v.tableCols, len(exampleRows), exampleSource{})
	labels := widget.TableAccessibilityLabels{
		RowName: func(viewRow int, _ uint64) string {
			return fmt.Sprintf("示例数据行 %d", viewRow+1)
		},
		CellName: func(viewRow, colPos int, _, _ uint64) string {
			return fmt.Sprintf("示例格 行%d 列%d", viewRow+1, colPos+1)
		},
	}
	v.lastTableNodes = v.table.AccessibilityTreeNodes(exampleWidgetTable, 0, "自绘虚拟表格", true, v.tableCols, len(exampleRows), labels)
	y += px(130)

	v.rHC = gfx.Rect{Left: left, Top: y, Right: left + px(200), Bottom: y + px(32)}
	hcLabel := "开启高对比度预览"
	if v.hcEnabled {
		hcLabel = "关闭高对比度预览"
	}
	widget.Button(f, exampleWidgetHC, exampleCmdHC, v.rHC, hcLabel, widget.Style(0))

	v.rCF = gfx.Rect{Left: left + px(212), Top: y, Right: left + px(412), Bottom: y + px(32)}
	widget.Button(f, exampleWidgetCF, exampleCmdConflict, v.rCF, "演示快捷键冲突", widget.Style(0))
	y += px(42)

	if v.hcEnabled {
		widget.HighContrastFocusFrame(f, v.rHC, true, false, false)
		widget.HighContrastFocusFrame(f, v.rCF, false, true, false)
	}
	f.Text(gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + px(24)}, gfx.FontBody, c.Text, "冲突反馈: "+v.conflict, gfx.AlignLeft)

	// Legacy flat 3-node P20 snapshot (kept unchanged for compatibility).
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

// AccessibilityContent explicitly enables read-only legacy flat semantics for this view.
// Names are fixed explicit labels, never derived from business data.
func (v *exampleView) AccessibilityContent() host.AccessibilityContent {
	return host.AccessibilityContent{
		WindowName: v.windowName,
		Enabled:    true,
		Nodes:      v.nodeScratch,
	}
}

// AccessibilityTree implements the optional P36 AccessibilityTreeView extension:
// custom-drawn buttons, status, group and table (Grid/GridItem) only. The native Edit
// HWND is omitted here (and host also filters native child IDs defensively).
func (v *exampleView) AccessibilityTree() host.AccessibilityTreeContent {
	groupRect := gfx.Rect{Left: v.rFirst.Left, Top: v.rFirst.Top - 4, Right: v.rStatus.Right, Bottom: v.rStatus.Bottom + 4}
	nodes := []host.AccessibilityTreeNode{
		{ID: exampleWidgetGroupID, ParentID: 0, Role: host.AccessibilityRoleGroup, Name: "自绘操作分组", Enabled: true, Rect: groupRect},
		{ID: exampleWidgetFirst, ParentID: exampleWidgetGroupID, Role: host.AccessibilityRoleButton, Name: "第一个自绘按钮", Enabled: true, Focusable: true, Rect: v.rFirst},
		{ID: exampleWidgetSecond, ParentID: exampleWidgetGroupID, Role: host.AccessibilityRoleButton, Name: "第二个自绘按钮", Enabled: true, Focusable: true, Rect: v.rSecond},
		{ID: exampleWidgetStatus, ParentID: exampleWidgetGroupID, Role: host.AccessibilityRoleStatus, Name: "自定义状态行", Enabled: true, Focusable: true, Rect: v.rStatus},
	}
	nodes = append(nodes, v.lastTableNodes...)
	return host.AccessibilityTreeContent{Enabled: true, Nodes: nodes}
}

const exampleWidgetGroupID host.WidgetID = 0xA120

const (
	hcDemoCanvas uint32 = 16
	hcDemoText   uint32 = 244
	hcDemoPanel  uint32 = 30
	hcDemoAccent uint32 = 16763904 // bright yellow accent
	hcDemoGray   uint32 = 170
	hcDemoDanger uint32 = 16733986
)

// demoHighContrastPalette returns explicit demo palette colors via uint32 constants
// (no raw hex color literals or literal gfx.Color calls in example UI code).
func demoHighContrastPalette() gfx.HighContrastPalette {
	return gfx.HighContrastPalette{
		Canvas:        gfx.Color(hcDemoCanvas),
		Text:          gfx.Color(hcDemoText),
		Panel:         gfx.Color(hcDemoPanel),
		Highlight:     gfx.Color(hcDemoAccent),
		HighlightText: gfx.Color(hcDemoCanvas),
		ButtonText:    gfx.Color(hcDemoText),
		GrayText:      gfx.Color(hcDemoGray),
		Danger:        gfx.Color(hcDemoDanger),
	}
}

func ShortcutComboUpperS() host.ShortcutCombo {
	return host.ShortcutCombo{Key: 'S', Ctrl: true}
}

func detectDemoConflict(w *host.Window, v *exampleView) string {
	v.conflict = ""
	_ = w.RegisterShortcut(host.ShortcutBinding{
		Scope: host.ShortcutScopeWindow, Combo: host.ShortcutCombo{Key: host.ShortcutLetter('s'), Ctrl: true},
		Target: exampleWidgetFirst, Command: exampleCmdSave, Label: "保存演示",
	})
	err := w.RegisterShortcut(host.ShortcutBinding{
		Scope: host.ShortcutScopeWindow, Combo: ShortcutComboUpperS(),
		Target: exampleWidgetSecond, Command: exampleCmdSecond, Label: "重复保存命令",
	})
	var scErr *host.ShortcutConflictError
	if errors.As(err, &scErr) {
		v.conflict = scErr.Error()
	} else if err != nil {
		v.conflict = err.Error()
	} else {
		v.conflict = "未发生冲突（异常）"
	}
	// Same combo in overlay scope does NOT conflict.
	_ = w.RegisterShortcut(host.ShortcutBinding{
		Scope: host.ShortcutScopeOverlay, Combo: host.ShortcutCombo{Key: 'S', Ctrl: true},
		Target: exampleWidgetFirst, Command: exampleCmdFirst, Label: "浮层内独立快捷键",
	})
	return v.conflict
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
	case exampleCmdSave:
		v.saveCount++
		v.focusHint = fmt.Sprintf("快捷键 Ctrl+S 已触发保存演示 (%d 次)", v.saveCount)
	case exampleCmdHC:
		v.hcEnabled = !v.hcEnabled
		if v.hcEnabled {
			w.SetHighContrastQueryFunc(func() (gfx.HighContrastPalette, bool, bool) {
				return demoHighContrastPalette(), true, true
			})
			w.EnableHighContrast(gfx.DefaultTheme(false))
			v.focusHint = "已开启高对比度预览（注入演示调色板，不改系统设置）"
		} else {
			w.DisableHighContrast()
			v.focusHint = "已关闭高对比度预览，恢复默认浅色主题"
		}
	case exampleCmdConflict:
		detectDemoConflict(w, v)
		v.focusHint = "已检测同作用域快捷键冲突"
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
			Title: "WinUI P36 无障碍与键盘示例", Width: 600, Height: 660,
			MinWidth: 440, MinHeight: 300, Theme: gfx.DefaultTheme(false),
		}, v)
		if err != nil {
			return err
		}
		detectDemoConflict(w, v)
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
			// Hierarchical tree: has group, 3 buttons/status and table with Grid metadata; no native Edit ID.
			w.Invalidate()
			win32UpdateForSmoke(w)
			tc := v.AccessibilityTree()
			if !tc.Enabled || len(tc.Nodes) < 5 {
				return fmt.Errorf("expected hierarchical accessibility tree nodes, got %d", len(tc.Nodes))
			}
			hasGrid, hasEditID := false, false
			for _, n := range tc.Nodes {
				if n.ID == exampleWidgetEdit {
					hasEditID = true
				}
				if n.Grid != nil && n.Grid.RowCount == len(exampleRows) && n.Grid.ColumnCount == 2 {
					hasGrid = true
				}
			}
			if !hasGrid || hasEditID {
				return fmt.Errorf("tree Grid metadata or native Edit exclusion failed: grid=%v editPresent=%v", hasGrid, hasEditID)
			}
			if v.conflict == "" {
				return fmt.Errorf("shortcut conflict feedback missing")
			}
			var scErr *host.ShortcutConflictError
			probe := w.RegisterShortcut(host.ShortcutBinding{
				Scope: host.ShortcutScopeWindow, Combo: ShortcutComboUpperS(),
				Target: exampleWidgetThirdProbe, Command: exampleCmdStatus,
			})
			if !errors.As(probe, &scErr) {
				return fmt.Errorf("expected ShortcutConflictError on window scope, got %v", probe)
			}
			// High contrast preview on -> off restores base theme.
			hcCanvas := gfx.HighContrastTheme(gfx.DefaultTheme(false), demoHighContrastPalette()).PageCanvas
			v.Activate(w, exampleWidgetHC, exampleCmdHC)
			win32UpdateForSmoke(w)
			if v.lastCanvas != hcCanvas {
				return fmt.Errorf("high contrast preview canvas mismatch: got %x want %x", uint32(v.lastCanvas), uint32(hcCanvas))
			}
			v.Activate(w, exampleWidgetHC, exampleCmdHC)
			win32UpdateForSmoke(w)
			if v.lastCanvas != gfx.DefaultTheme(false).PageCanvas {
				return fmt.Errorf("high contrast preview did not restore default theme")
			}
		}
		return nil
	})
}

const exampleWidgetThirdProbe host.WidgetID = 0xA199

func win32UpdateForSmoke(w *host.Window) {
	w.Invalidate()
	w.Snapshot() // Snapshot triggers win32.Update on UI thread and copies latest frame.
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
