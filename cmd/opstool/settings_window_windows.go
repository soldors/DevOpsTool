package main

import (
	"fmt"
	"os"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"
)

const settingsClass = "OpsToolSettingsWindow"

var (
	settingsClassOnce sync.Once
	settingsClassOK   bool
	settingsOwners    sync.Map
	settingsGetFocus  = user32.NewProc("GetFocus")
	freeTaskMemory    = windows.NewLazySystemDLL("ole32.dll").NewProc("CoTaskMemFree")
)

var settingsSections = [...]string{"外观", "编辑器", "数据库与查询", "SSH 与 SFTP", "通用", "存储"}

type settingsWindow struct {
	hwnd, returnFocus uintptr
	width, height     int32
	draft             appPreferences
	section           int
	scroll, maxScroll int32
	focus, hover      int
	buttons           []settingsButton
	err               string
	restoreDefaults   bool
}

type settingsButton struct {
	rect wapi.RECT
	fire func()
}

type preferenceChoice struct {
	label    string
	selected bool
	fire     func()
}

type preferenceRow struct {
	title, detail string
	choices       []preferenceChoice
}

func preferenceChoices[T comparable](target *T, values []T, label func(T) string) []preferenceChoice {
	choices := make([]preferenceChoice, 0, len(values))
	for _, value := range values {
		choices = append(choices, preferenceChoice{label(value), *target == value, func() { *target = value }})
	}
	return choices
}

func switchChoices(target *bool) []preferenceChoice {
	return preferenceChoices(target, []bool{false, true}, func(value bool) string {
		return condStr(value, "开启", "关闭")
	})
}

func stringChoices(target *string, values, labels []string) []preferenceChoice {
	return preferenceChoices(target, values, func(value string) string {
		for i, item := range values {
			if item == value {
				return labels[i]
			}
		}
		return value
	})
}

func fontSizeChoices(target *int32) []preferenceChoice {
	return preferenceChoices(target, settingsFontSizes, func(value int32) string { return fmt.Sprint(value) })
}

func ensureSettingsClass(instance uintptr) bool {
	settingsClassOnce.Do(func() {
		name := mustUTF16(settingsClass)
		cursor, _, _ := loadCursor.Call(0, wapi.IDC_ARROW)
		wc := wapi.WNDCLASSEX{
			CbSize: uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})), HInstance: instance,
			LpfnWndProc: syscall.NewCallback(settingsWindowProc), HCursor: cursor,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		settingsClassOK = wapi.RegisterClassEx(&wc) != 0
	})
	return settingsClassOK
}

func (d *nativeWindow) openSettings() {
	if d.hwnd == 0 || d.settings.hwnd != 0 {
		return
	}
	if d.popup != 0 || d.modal.open || d.snippetDlg.open || d.confirm.open || d.app.ssh.prompt.open || d.app.api.authModal {
		return
	}
	if !ensureSettingsClass(d.instance) {
		d.setToast("无法打开设置")
		return
	}
	d.closeThemePopups()
	d.connPickerClose()
	d.clearExplorerTooltip()
	var owner wapi.RECT
	if !wapi.GetWindowRect(d.hwnd, &owner) {
		d.setToast("无法获取主窗口位置")
		return
	}
	work := monitorInfo(d.hwnd).RcWork
	margin := d.px(12)
	w := min(d.px(780), work.Right-work.Left-2*margin)
	h := min(d.px(578), work.Bottom-work.Top-2*margin)
	if w <= 0 || h <= 0 {
		return
	}
	x := max(work.Left+margin, min((owner.Left+owner.Right-w)/2, work.Right-margin-w))
	y := max(work.Top+margin, min((owner.Top+owner.Bottom-h)/2, work.Bottom-margin-h))
	hwnd := wapi.CreateWindowEx(0x00000080 /* WS_EX_TOOLWINDOW */, settingsClass, "OpsTool 设置",
		xcc.WS_POPUP|xcc.WS_CLIPCHILDREN|xcc.WS_SYSMENU, x, y, w, h, d.hwnd, 0, d.instance, 0)
	if hwnd == 0 {
		d.setToast("无法打开设置")
		return
	}
	prefs := d.preferences()
	prefs.Theme = condStr(d.app.theme.dark, "dark", "light")
	focus, _, _ := settingsGetFocus.Call()
	d.settings = settingsWindow{hwnd: hwnd, returnFocus: focus, width: w, height: h, draft: prefs, focus: -1, hover: -1}
	if d.prefsLoadFailed {
		d.settings.err = "设置文件无法读取，可恢复默认后保存。"
	}
	settingsOwners.Store(hwnd, d)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, w, h, d.px(12))
	enableWindow.Call(d.hwnd, 0)
	popupRenderOffscreen(hwnd, w, h, d.paintSettings)
	wapi.ShowWindow(hwnd, xcc.SW_SHOW)
	wapi.UpdateWindow(hwnd)
	wapi.SetFocus(hwnd)
}

func (d *nativeWindow) closeSettings() {
	if d.settings.hwnd != 0 {
		wapi.DestroyWindow(d.settings.hwnd)
	}
}

func (d *nativeWindow) finishSettings(hwnd uintptr) {
	releasePopupBuffer(hwnd)
	settingsOwners.Delete(hwnd)
	if d.settings.hwnd != hwnd {
		return
	}
	focus := d.settings.returnFocus
	d.settings = settingsWindow{}
	if d.hwnd != 0 && !d.closed {
		enableWindow.Call(d.hwnd, 1)
		if focus == 0 || !wapi.IsWindow(focus) || !wapi.IsWindowVisible(focus) {
			focus = d.hwnd
		}
		wapi.SetFocus(focus)
		d.invalidate()
	}
}

func (d *nativeWindow) saveSettingsWindow() {
	loadFailed := d.prefsLoadFailed
	if d.settings.restoreDefaults {
		d.prefsLoadFailed = false
	}
	if err := d.applyPreferences(d.settings.draft); err != nil {
		d.prefsLoadFailed = loadFailed
		d.settings.err = "保存失败，请检查设置文件或目录权限。"
		if d.prefsLoadFailed {
			d.settings.err = "设置文件无法读取。请恢复默认后保存。"
		}
		return
	}
	d.closeSettings()
	d.setToast("设置已保存")
}

func (d *nativeWindow) pickDownloadDirectory() {
	label := mustUTF16("选择 SFTP 下载目录")
	var display [windows.MAX_PATH]uint16
	info := wapi.BrowseInfoW{HwndOwner: d.settings.hwnd, PszDisplayName: &display[0],
		LpszTitle: label, UlFlags: wapi.BIF_RETURNONLYFSDIRS}
	pidl := wapi.SHBrowseForFolderW(&info)
	if pidl == 0 {
		return
	}
	defer freeTaskMemory.Call(pidl)
	var dir string
	if wapi.SHGetPathFromIDListW(pidl, &dir) {
		d.settings.draft.SSHDownloadDir = dir
	}
}

func (d *nativeWindow) openSettingsDataDir() {
	dir := d.liveDataDir
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		d.settings.err = "工作区目录不可用"
		return
	}
	if wapi.ShellExecuteW(d.settings.hwnd, "open", dir, "", "", xcc.SW_SHOWNORMAL) <= 32 {
		d.settings.err = "无法在资源管理器中打开目录"
	}
}

func (d *nativeWindow) settingsRows() []preferenceRow {
	p := &d.settings.draft
	fonts := func(target *string) []preferenceChoice {
		return stringChoices(target, preferenceFonts, preferenceFonts)
	}
	switch d.settings.section {
	case 0:
		return []preferenceRow{
			{"主题", "切换工作台和 SQL 编辑器的配色。", stringChoices(&p.Theme, []string{"light", "dark"}, []string{"浅色", "深色"})},
			{"强调色", "用于主按钮、选中状态和焦点。", stringChoices(&p.Accent, []string{"indigo", "blue", "teal"}, []string{"靛紫", "蓝色", "青绿"})},
			{"界面缩放", "以系统 DPI 为基准调整界面文字和控件。", preferenceChoices(&p.Scale, settingsScales, func(v int32) string { return fmt.Sprintf("%d%%", v) })},
			{"列表密度", "调整结果网格、跟踪和审计列表的行高。", stringChoices(&p.Density, []string{"compact", "normal", "spacious"}, []string{"紧凑", "标准", "宽松"})},
		}
	case 1:
		return []preferenceRow{
			{"等宽字体", "应用到所有 SQL 标签。", fonts(&p.EditorFont)},
			{"编辑器字号", "单位为逻辑像素。", fontSizeChoices(&p.EditorSize)},
			{"自动缩进", "按 Enter 时沿用上一行的缩进。", switchChoices(&p.EditorAutoIndent)},
			{"自动换行", "长行按编辑器可见宽度折行。", switchChoices(&p.EditorWrap)},
		}
	case 2:
		return []preferenceRow{
			{"查询预览行数", "从下一次文本查询开始生效，导出使用已返回的数据。", preferenceChoices(&p.QueryRows, queryRowChoices, func(v int) string { return fmt.Sprint(v) })},
			{"执行超时", "适用于后续查询，单位为秒。", preferenceChoices(&p.QueryTimeout, queryTimeoutChoices, func(v int) string { return fmt.Sprint(v) })},
			{"对象树加载", "下一次加载按选定条数分页。", preferenceChoices(&p.ExplorerPage, explorerPageChoices, func(v int) string {
				if v < 0 {
					return "全部"
				}
				return fmt.Sprint(v)
			})},
		}
	case 3:
		dir := p.SSHDownloadDir
		if dir == "" {
			dir = "使用系统默认位置"
		}
		return []preferenceRow{
			{"终端字体", "应用到 SSH 终端输入和输出。", fonts(&p.SSHFont)},
			{"终端字号", "单位为逻辑像素。", fontSizeChoices(&p.SSHSize)},
			{"终端背景", "可独立于应用主题。", stringChoices(&p.SSHBackground, []string{"follow", "dark", "light"}, []string{"跟随应用", "深色", "浅色"})},
			{"本地输出高亮", "为无样式的提示符、错误、告警和成功消息着色。", switchChoices(&p.SSHHighlight)},
			{"SFTP 下载目录", dir, []preferenceChoice{{"选择目录…", false, d.pickDownloadDirectory}, {"使用默认", false, func() { p.SSHDownloadDir = "" }}}},
		}
	case 4:
		return []preferenceRow{
			{"退出前确认", "没有未保存脚本时，退出 OpsTool 也会确认。", switchChoices(&p.ConfirmOnExit)},
		}
	default:
		dir := d.liveDataDir
		if dir == "" {
			dir = "当前窗口使用临时设置"
		}
		return []preferenceRow{
			{"工作区目录", dir, []preferenceChoice{{"打开目录", false, d.openSettingsDataDir}}},
			{"配置文件", "应用偏好保存在工作区的 settings.json。", nil},
			{"审计记录", "从顶部「审计」查看工作区的本地操作记录。", nil},
		}
	}
}

func (d *nativeWindow) paintSettings(dc uintptr) {
	s := &d.settings
	p, c, px := d.painter, d.painter.col(), d.px
	s.buttons = s.buttons[:0]
	width, height := s.width, s.height
	header, footer, nav := px(74), px(66), min(px(172), width/4)
	p.fillRect(dc, box(0, 0, width, height), c.Canvas)
	p.fillRect(dc, box(0, 0, width, header), c.Panel)
	p.fillRect(dc, box(0, header, nav, max(0, height-header-footer)), c.Rail)
	drawCrispHLine(p, dc, 0, header-1, width, c.Border)
	drawCrispVLine(p, dc, nav-1, header, max(0, height-header-footer), c.Border)
	p.textLeft(dc, box(px(24), px(12), width-px(96), px(28)), p.pageTitle, c.Text, "设置")
	p.textLeft(dc, box(px(24), px(40), width-px(96), px(22)), p.table, c.Muted, "工作区偏好")
	button := func(r wapi.RECT, label string, selected, primary bool, click func()) {
		i := len(s.buttons)
		s.buttons = append(s.buttons, settingsButton{r, click})
		bg, fg, border := c.Panel, c.Text, c.Border
		if s.hover == i {
			bg = c.Hover
		}
		if selected {
			bg, fg, border = c.Selected, c.Accent, c.Accent
		}
		if primary {
			bg, fg, border = c.Primary, c.PrimaryText, c.Primary
		}
		aaFillRoundRect(dc, p, r, px(7), bg)
		if s.focus == i {
			border = c.Accent
		}
		aaStrokeRoundRect(dc, p, r, px(7), border, 1)
		p.textCenter(dc, r, p.table, fg, label)
	}
	button(box(width-px(50), px(18), px(28), px(28)), "×", false, false, d.closeSettings)
	step := max(px(24), min(px(41), (height-header-footer-px(24))/int32(len(settingsSections))))
	for i, label := range settingsSections {
		r := box(px(12), header+px(12)+int32(i)*step, nav-px(24), step-px(5))
		if r.Bottom <= height-footer {
			button(r, label, i == s.section, false, func() {
				s.section, s.scroll, s.focus, s.hover = i, 0, -1, -1
			})
		}
	}

	left, right := nav+px(22), width-px(25)
	top, bottom := header+px(46), height-footer-px(8)
	p.textLeft(dc, box(left, header+px(12), right-left, px(26)), p.title, c.Text, settingsSections[s.section])
	rows := d.settingsRows()
	rowH := px(76)
	s.maxScroll = max(0, int32(len(rows))*rowH-(bottom-top))
	s.scroll = max(0, min(s.scroll, s.maxScroll))
	saved, _, _ := gdiSaveDC.Call(dc)
	gdiIntersectClipRect.Call(dc, uintptr(left), uintptr(top), uintptr(right), uintptr(bottom))
	for i, row := range rows {
		y := top + int32(i)*rowH - s.scroll
		p.textLeft(dc, box(left, y, right-left, px(19)), p.bodyStrong, c.Text, row.title)
		p.textLeft(dc, box(left, y+px(19), right-left, px(20)), p.table, c.Muted, row.detail)
		choices := row.choices
		if len(choices) != 0 && y+px(41) >= top && y+px(68) <= bottom {
			gap := px(6)
			chip := min(px(142), (right-left-int32(len(choices)-1)*gap)/int32(len(choices)))
			for j, choice := range choices {
				button(box(left+int32(j)*(chip+gap), y+px(41), chip, px(27)), choice.label, choice.selected, false, choice.fire)
			}
		}
	}
	if saved != 0 {
		gdiRestoreDC.Call(dc, saved)
	}
	if s.maxScroll > 0 && bottom > top {
		track := bottom - top
		thumb := max(px(20), track*track/(track+s.maxScroll))
		p.roundRect(dc, box(right+px(9), top+(track-thumb)*s.scroll/s.maxScroll, px(5), thumb), px(3), c.BorderStrong)
	}
	p.fillRect(dc, box(0, height-footer, width, footer), c.Panel)
	drawCrispHLine(p, dc, 0, height-footer, width, c.Border)
	y := height - footer + px(16)
	button(box(px(17), y, px(104), px(33)), "恢复默认", false, false, func() {
		s.draft = defaultAppPreferences()
		s.restoreDefaults = true
		s.err = ""
	})
	button(box(width-px(187), y, px(76), px(33)), "取消", false, false, d.closeSettings)
	button(box(width-px(103), y, px(84), px(33)), "保存设置", false, true, d.saveSettingsWindow)
	if s.err != "" {
		p.textLeft(dc, box(px(132), y, width-px(326), px(33)), p.table, c.Danger, s.err)
	}
}

func (s *settingsWindow) findButton(x, y int32) int {
	for i, item := range s.buttons {
		if inside(item.rect, x, y) {
			return i
		}
	}
	return -1
}

func (s *settingsWindow) changeScroll(amount int32) {
	s.scroll = max(0, min(s.maxScroll, s.scroll+amount))
	s.focus, s.hover = -1, -1
}

func settingsWindowProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	owner, found := settingsOwners.Load(hwnd)
	if !found {
		return wapi.DefWindowProc(hwnd, msg, wParam, lParam)
	}
	d := owner.(*nativeWindow)
	s := &d.settings
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case wapi.WM_PAINT:
		var ps paintStruct
		dc, _, _ := beginPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 {
			popupPaintBuffered(hwnd, dc, s.width, s.height, d.paintSettings)
		}
		endPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wapi.WM_MOUSEMOVE:
		i := s.findButton(int32(int16(lParam)), int32(int16(lParam>>16)))
		if i != s.hover {
			s.hover = i
			invalidate(hwnd)
		}
		return 0
	case wapi.WM_LBUTTONUP:
		if i := s.findButton(int32(int16(lParam)), int32(int16(lParam>>16))); i >= 0 {
			s.focus = i
			s.buttons[i].fire()
			if d.settings.hwnd == hwnd {
				invalidate(hwnd)
			}
		}
		return 0
	case 0x020A: // WM_MOUSEWHEEL
		s.changeScroll(-int32(int16(wParam>>16)) * d.px(48) / 120)
		invalidate(hwnd)
		return 0
	case wmKeyDown:
		switch wParam {
		case vkEscape:
			d.closeSettings()
			return 0
		case vkTabKey:
			if n := len(s.buttons); n > 0 {
				if shiftDown() {
					if s.focus < 0 {
						s.focus = 0
					}
					s.focus = (s.focus + n - 1) % n
				} else {
					s.focus = (s.focus + 1) % n
				}
			}
		case vkReturn, 0x20: // Space
			if s.focus >= 0 && s.focus < len(s.buttons) {
				s.buttons[s.focus].fire()
			}
		case 0x21: // Page Up
			s.changeScroll(-d.px(152))
		case 0x22: // Page Down
			s.changeScroll(d.px(152))
		default:
			return wapi.DefWindowProc(hwnd, msg, wParam, lParam)
		}
		if d.settings.hwnd == hwnd {
			invalidate(hwnd)
		}
		return 0
	case wmClose:
		d.closeSettings()
		return 0
	case wapi.WM_DESTROY:
		d.finishSettings(hwnd)
		return 0
	}
	return wapi.DefWindowProc(hwnd, msg, wParam, lParam)
}
