// Command workspace demonstrates two independent normal windows with explicit
// save, exit, restore and manual recheck using only public WinUI APIs. Layout JSON
// path is explicit via -state (empty path keeps state in memory only and never
// writes user directories). -smoke runs an isolated private-desktop self-check.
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
	wsCmdTogglePage  host.CommandID = 101
	wsCmdSave        host.CommandID = 102
	wsCmdRecheck     host.CommandID = 103
	wsCmdSaveExit    host.CommandID = 104
	wsCmdOpenSecond  host.CommandID = 105
	wsCmdCloseSecond host.CommandID = 106

	wsIDToggle   host.WidgetID = 0x2101
	wsIDSave     host.WidgetID = 0x2102
	wsIDRecheck  host.WidgetID = 0x2103
	wsIDSaveExit host.WidgetID = 0x2104
	wsIDOpenSec  host.WidgetID = 0x2105
	wsIDCloseSec host.WidgetID = 0x2106
)

type workspaceApp struct {
	app        *host.App
	path       string // explicit path only; empty means in-memory state only
	theme      gfx.Theme
	activePage int
	state      workspaceFileState
	mainWin    *host.Window
	secWin     *host.Window
	status     string
	lastSaved  bool
}

type workspaceView struct {
	key    string
	isMain bool
	app    *workspaceApp

	rToggle, rSave, rRecheck, rSaveExit, rOpenSec, rCloseSec gfx.Rect
}

func (v *workspaceView) Draw(f *host.Frame) {
	c := f.Theme
	f.Fill(f.Bounds, c.PageCanvas)
	left := f.Px(20)
	right := f.Bounds.Right - f.Px(20)
	width := right - left
	y := f.Bounds.Top + f.Px(18)

	f.Text(gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + f.Px(26)}, gfx.FontModalTitle, c.Text, v.titleText(), gfx.AlignLeft)
	y += f.Px(36)
	f.Text(gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + f.Px(24)}, gfx.FontBody, c.Muted, fmt.Sprintf("逻辑键：%s（不使用 HWND/标题/序号）", v.key), gfx.AlignLeft)
	y += f.Px(32)
	f.Text(gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + f.Px(24)}, gfx.FontBody, c.Text, v.app.pageLabel(), gfx.AlignLeft)
	y += f.Px(36)

	btnH := f.Px(32)
	step := f.Px(42)
	mkBtn := func(id host.WidgetID, cmd host.CommandID, label string, style widget.Style) gfx.Rect {
		r := gfx.Rect{Left: left, Top: y, Right: left + width, Bottom: y + btnH}
		widget.Button(f, id, cmd, r, label, style)
		y += step
		return r
	}

	if v.isMain {
		v.rToggle = mkBtn(wsIDToggle, wsCmdTogglePage, "切换活动页状态", widget.Primary)
		v.rSave = mkBtn(wsIDSave, wsCmdSave, "保存布局到显式路径/内存", widget.Style(0))
		v.rRecheck = mkBtn(wsIDRecheck, wsCmdRecheck, "手动重检两窗位置", widget.Style(0))
		v.rOpenSec = mkBtn(wsIDOpenSec, wsCmdOpenSecond, "重新打开副窗口", widget.Style(0))
		v.rSaveExit = mkBtn(wsIDSaveExit, wsCmdSaveExit, "保存并退出", widget.Style(0))
	} else {
		v.rCloseSec = mkBtn(wsIDCloseSec, wsCmdCloseSecond, "关闭副窗口（保留主窗口）", widget.Style(0))
	}
	y += f.Px(8)
	f.TextWrapped(gfx.Rect{Left: left, Top: y, Right: right, Bottom: y + f.Px(48)}, gfx.FontBody, c.Muted, v.app.status)
}

func (v *workspaceView) titleText() string {
	if v.isMain {
		return "工作区主窗口（保存 / 恢复 / 重检）"
	}
	return "独立副窗口"
}

func (a *workspaceApp) pageLabel() string {
	if a.activePage == 0 {
		return "活动页状态：第 1 页（概览）"
	}
	return "活动页状态：第 2 页（详情）"
}

func (v *workspaceView) Activate(w *host.Window, _ host.WidgetID, c host.CommandID) {
	switch c {
	case wsCmdTogglePage:
		v.app.activePage = (v.app.activePage + 1) % workspacePageCount
		v.app.invalidateWindows()
	case wsCmdSave:
		err := v.app.saveNow()
		if err != nil {
			v.app.status = "保存失败：" + err.Error()
		} else if v.app.path == "" {
			v.app.status = "已保存到应用内存（未指定 -state 路径）"
		} else {
			v.app.status = "已安全替换保存到显式路径"
		}
		v.app.invalidateWindows()
	case wsCmdRecheck:
		moved := v.app.recheckOpen()
		v.app.status = fmt.Sprintf("手动重检完成，修正窗口数：%d", moved)
		v.app.invalidateWindows()
	case wsCmdSaveExit:
		if err := v.app.saveNow(); err != nil {
			// Keep windows open on failed save so user layout is not lost silently.
			v.app.status = "保存失败，已取消退出以保留布局：" + err.Error()
			v.app.invalidateWindows()
			return
		}
		v.app.closeAll()
	case wsCmdOpenSecond:
		if err := v.app.openSecondary(); err != nil {
			v.app.status = "打开副窗失败：" + err.Error()
		}
		v.app.invalidateWindows()
	case wsCmdCloseSecond:
		if v.app.secWin != nil {
			v.app.secWin.Close()
		}
	}
}

func (a *workspaceApp) invalidateWindows() {
	if a.mainWin != nil {
		a.mainWin.Invalidate()
	}
	if a.secWin != nil {
		a.secWin.Invalidate()
	}
}

func windowOptionsForWorkspaceState(st workspaceFileState, key string, title string, defW, defH int32, theme gfx.Theme) host.Options {
	opts := host.Options{Title: title, Width: defW, Height: defH, Theme: theme}
	if ws, ok := st.Windows[key]; ok {
		if p, okR := ws.RestorePlacement(0, 0); okR {
			// Place a copy in Options.Placement; leave nil on failure so WinUI uses default placement.
			opts.Placement = &p
		}
	}
	return opts
}

func (a *workspaceApp) openSecondary() error {
	if a.secWin != nil {
		// CaptureWindowState returns ok=false once closed (hwnd==0); test with public CaptureWindowState.
		if _, ok := a.secWin.CaptureWindowState(secondaryWindowKey); ok {
			return nil // already open
		}
		a.secWin = nil
	}
	opts := windowOptionsForWorkspaceState(a.state, secondaryWindowKey, "工作区副窗口", 640, 460, a.theme)
	w, err := a.app.Open(opts, &workspaceView{key: secondaryWindowKey, isMain: false, app: a})
	if err != nil {
		return err
	}
	a.secWin = w
	return nil
}

func (a *workspaceApp) openWindows(aApp *host.App) error {
	a.app = aApp
	loaded := a.state
	if a.path != "" {
		st, _ := loadOrDefaultWorkspaceState(a.path)
		loaded = st
	} else if a.state.Windows == nil {
		loaded = defaultWorkspaceState()
	}
	a.state = loaded
	a.activePage = loaded.ActivePage

	mainOpts := windowOptionsForWorkspaceState(loaded, mainWindowKey, "工作区主窗口", 760, 560, a.theme)
	mw, err := a.app.Open(mainOpts, &workspaceView{key: mainWindowKey, isMain: true, app: a})
	if err != nil {
		return err
	}
	a.mainWin = mw
	if err := a.openSecondary(); err != nil {
		mw.Close()
		return err
	}
	return nil
}

// captureNow reads geometry from currently open windows via public API and keeps
// last known state for any window the user closed individually.
func (a *workspaceApp) captureNow() workspaceFileState {
	merged := make(map[string]host.WindowState, len(a.state.Windows)+2)
	for k, v := range a.state.Windows {
		merged[k] = v
	}
	if a.mainWin != nil {
		if st, ok := a.mainWin.CaptureWindowState(mainWindowKey); ok {
			merged[mainWindowKey] = st
		}
	}
	if a.secWin != nil {
		if st, ok := a.secWin.CaptureWindowState(secondaryWindowKey); ok {
			merged[secondaryWindowKey] = st
		}
	}
	a.state = workspaceFileState{Version: workspaceStateVersion, ActivePage: a.activePage, Windows: merged}
	return a.state
}

func (a *workspaceApp) saveNow() error {
	st := a.captureNow()
	if a.path == "" {
		// In-memory only: never write user directories or registry.
		return nil
	}
	return saveWorkspaceState(a.path, st)
}

func (a *workspaceApp) recheckOpen() int {
	moved := 0
	if a.mainWin != nil && a.mainWin.RecheckPlacement(0, 0) {
		moved++
	}
	if a.secWin != nil && a.secWin.RecheckPlacement(0, 0) {
		moved++
	}
	return moved
}

func (a *workspaceApp) closeAll() {
	if a.mainWin != nil {
		a.mainWin.Close()
	}
	if a.secWin != nil {
		a.secWin.Close()
	}
}

func runWorkspace(smoke bool, explicitPath string, dark bool) error {
	return host.Run(func(a *host.App) error {
		theme := gfx.DefaultTheme(dark)
		wa := &workspaceApp{app: a, path: explicitPath, theme: theme, state: defaultWorkspaceState()}
		if err := wa.openWindows(a); err != nil {
			return err
		}
		if smoke {
			// In-memory only in smoke: no file writes at all. Toggle page, capture and close.
			wa.activePage = 1
			st := wa.captureNow()
			if len(st.Windows) != 2 || st.ActivePage != 1 {
				wa.closeAll()
				return errors.New("smoke capture expected two logical windows and active page 1")
			}
			if _, ok := st.Windows[mainWindowKey]; !ok {
				wa.closeAll()
				return errors.New("smoke missing main logical key")
			}
			wa.closeAll()
		}
		return nil
	})
}

func main() {
	statePath := flag.String("state", "", "显式布局 JSON 文件路径（留空则仅保存在内存，不写用户目录）")
	smoke := flag.Bool("smoke", false, "在私有桌面运行自检后退出")
	dark := flag.Bool("dark", false, "使用深色主题")
	flag.Parse()

	if *smoke {
		os.Exit(host.RunChecks(30*time.Second, func() int {
			if err := runWorkspace(true, "", *dark); err != nil {
				fmt.Fprintln(os.Stderr, err)
				return 1
			}
			return 0
		}))
	}
	if err := runWorkspace(false, *statePath, *dark); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
