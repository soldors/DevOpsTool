package main

// settings_modal_windows.go · 设置模态窗：全窗口分层遮罩 + GDI+ 设置卡片。
//
// 单窗口 WS_POPUP + WS_EX_LAYERED：整块客户区一次性 UpdateLayeredWindow 提交，
// 背后像素按主题填充半透明暗色，卡片区域保持完全不透明。没有 WS_CHILD 分层，
// 因此 Win7 也不会黑块或穿透。

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"
)

type settingsHit struct {
	id    string
	kind  string
	value string
	rect  wapi.RECT
}

type settingsModalState struct {
	hwnd             uintptr
	prevFocus        uintptr
	open             bool
	working          AppSettings
	oracleCandidates []string
	page             int
	hoverID          string
	focusID          string
	// 字体下拉：编辑器页点击字体框展开，选择后收起。
	fontMenuOpen  bool
	fontMenuItems []string
	fontMenuRect  wapi.RECT
	// 字体触发框（每帧绘制时记录，浮层据此定位）。
	fontTriggerRect wapi.RECT
	// dropdown 是设置窗内唯一的自绘下拉浮层（同一时刻最多一个）。
	dropdown       settingsDropdown
	resetArmed     bool
	resetAt        time.Time
	toast          string
	toastAt        time.Time
	width          int32
	height         int32
	originX        int32
	originY        int32
	card           wapi.RECT
	hits           []settingsHit
	tracking       bool
	previewFont    uintptr
	previewFontKey string
	scroll         int32
	content        wapi.RECT
	scrollbar      SlimScrollBarCore
}

const (
	settingsLayeredStyle = 0x00080000 // WS_EX_LAYERED
	settingsToolStyle    = 0x00000080 // WS_EX_TOOLWINDOW
)

// settingsWindowExStyle 绝不能包含 WS_EX_TOPMOST：设置窗与遮罩是 mainHWND 的
// owned popup，外部资源管理器/文件夹选择器进入前台时必须自然盖过设置窗。
func settingsWindowExStyle() xcc.WS_EX_ { return xcc.WS_EX_(settingsLayeredStyle | settingsToolStyle) }

var (
	settingsClassOnce sync.Once
	settingsClassOK   bool
	settingsClassName = "OpsToolSettingsV41"
	settingsOwners    sync.Map
	settingsRegister  = user32.NewProc("RegisterClassExW")
	settingsEnable    = user32.NewProc("EnableWindow")
	settingsSetFore   = user32.NewProc("SetForegroundWindow")
	settingsGetFocus  = user32.NewProc("GetFocus")
	settingsUpdateULW = user32.NewProc("UpdateLayeredWindow")
	settingsGetClient = user32.NewProc("GetClientRect")
)

type settingsBlend struct {
	BlendOp             byte
	BlendFlags          byte
	SourceConstantAlpha byte
	AlphaFormat         byte
}

type settingsSize struct{ CX, CY int32 }

func ensureSettingsClass(instance uintptr) bool {
	settingsClassOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(settingsClassName)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0,
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(settingsWindowProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := settingsRegister.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			settingsClassOK = true
		}
	})
	return settingsClassOK
}

// openSettings 打开设置模态窗并拍下当前配置快照。
func (d *nativeWindow) openSettings() {
	if d == nil || d.app == nil || d.hwnd == 0 {
		return
	}
	if d.settingsDlg.open {
		if d.settingsDlg.hwnd != 0 {
			wapi.SetFocus(d.settingsDlg.hwnd)
		}
		return
	}
	d.ensureMainWindowVisibleForModal()
	d.closeModal()
	d.clearToast()
	if !ensureSettingsClass(d.instance) {
		return
	}
	d.closeToolPopup()
	d.closeContextMenu()
	d.closeConfirm()
	// 打开设置前隐藏/销毁 SSH 查找与 SFTP 路径输入子窗，避免遮挡与残留。
	if sess := d.app.ssh.activeSession(); sess != nil {
		sess.sftpPathEditing = false
	}
	d.destroySSHTermFindEdit()
	d.destroySFTPPathEdit()
	initial := d.app.settings.normalized()
	if d.live != nil {
		initial.AllowMultipleInstances = loadSettingsFile(settingsPath()).AllowMultipleInstances
		d.app.settings.AllowMultipleInstances = initial.AllowMultipleInstances
	}
	var client wapi.RECT
	settingsGetClient.Call(d.hwnd, uintptr(unsafe.Pointer(&client)))
	pt := wapi.POINT{}
	wapi.ClientToScreen(d.hwnd, &pt)
	cw, ch := client.Right-client.Left, client.Bottom-client.Top
	if cw <= 0 || ch <= 0 {
		return
	}
	pt.X, pt.Y = clampRectToMonitorWork(d.hwnd, pt.X, pt.Y, cw, ch)
	d.settingsDlg = settingsModalState{
		open: true, working: initial, page: 0,
		width: cw, height: ch, originX: pt.X, originY: pt.Y,
	}
	for _, c := range d.app.tracer.oci.rows {
		if name := oracleProgramName(c.name); name != "" && !slices.ContainsFunc(d.settingsDlg.oracleCandidates, func(v string) bool { return strings.EqualFold(v, name) }) {
			d.settingsDlg.oracleCandidates = append(d.settingsDlg.oracleCandidates, name)
		}
	}
	if focus, _, _ := settingsGetFocus.Call(); focus != 0 {
		d.settingsDlg.prevFocus = focus
	}
	hwnd := wapi.CreateWindowEx(settingsWindowExStyle(), settingsClassName, "",
		0x80000000, pt.X, pt.Y, cw, ch, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		d.settingsDlg = settingsModalState{}
		return
	}
	d.settingsDlg.hwnd = hwnd
	disableWindowTransitions(hwnd)
	settingsOwners.Store(hwnd, d)
	settingsEnable.Call(d.hwnd, 0)
	// 设置窗走 UpdateLayeredWindow（自带完整离屏缓冲），首帧不会闪白；
	// 这里保持"先渲染再显示"的顺序即可。
	d.settingsModalRender()
	showWindowNative.Call(hwnd, 5) // SW_SHOW
	settingsSetFore.Call(hwnd)
	wapi.SetFocus(hwnd)
}

// closeSettings 关闭设置窗，保留每次点击已保存的配置。
func (d *nativeWindow) closeSettings() {
	if d == nil || !d.settingsDlg.open {
		return
	}
	hwnd := d.settingsDlg.hwnd
	prevFocus := d.settingsDlg.prevFocus
	d.settingsDlg.open = false
	if d.settingsDlg.previewFont != 0 {
		deleteObject.Call(d.settingsDlg.previewFont)
	}
	d.settingsDlg = settingsModalState{}
	// 铁律：先恢复主窗使能/前台/Z 序，再销毁设置窗。
	d.restoreMainWindowBeforeDestroy()
	if hwnd != 0 {
		settingsOwners.Delete(hwnd)
		showWindowNative.Call(hwnd, 0)
		destroyWindowW.Call(hwnd)
		releasePopupBuffer(hwnd)
	}
	if d.hwnd != 0 {
		if prevFocus != 0 {
			wapi.SetFocus(prevFocus)
		} else {
			wapi.SetFocus(d.hwnd)
		}
	}
	d.reassertMainWindowAfterDestroy()
	d.invalidate()
}

const settingsBufferTimer = 0x5342

var settingsSetTimer = user32.NewProc("SetTimer")
var settingsKillTimer = user32.NewProc("KillTimer")

func (d *nativeWindow) settingsModalRender() {
	s := &d.settingsDlg
	if !s.open || s.hwnd == 0 || s.width <= 0 || s.height <= 0 {
		return
	}
	buf := popupBackBuffer(s.hwnd, s.width, s.height)
	if buf == nil {
		return
	}
	d.settingsModalPaint(buf.mem, s.width, s.height)
	applySettingsAlpha(buf, s.card, bool(d.app.theme.dark), s.width, s.height)
	dst := wapi.POINT{X: s.originX, Y: s.originY}
	size := settingsSize{CX: s.width, CY: s.height}
	src := wapi.POINT{}
	blend := settingsBlend{SourceConstantAlpha: 255, AlphaFormat: 1}
	settingsUpdateULW.Call(s.hwnd, 0, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&size)),
		buf.mem, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 0x00000002)
	// Reuse the DIB during rapid hover changes. Windows retains the last
	// submitted frame, so idle settings dialogs need no backing store.
	if id, _, _ := settingsSetTimer.Call(s.hwnd, settingsBufferTimer, 750, 0); id == 0 {
		releasePopupBuffer(s.hwnd)
	}
}

func applySettingsAlpha(buf *popupBuffer, card wapi.RECT, dark bool, w, h int32) {
	if buf == nil {
		return
	}
	pixels := popupPixels(buf)
	if len(pixels) == 0 {
		return
	}
	radius := int32(10 * max(1, w) / 760)
	DrawSoftShadow(pixels, w, h, card, radius, gDPI, dark)
	for y := max(0, card.Top); y < min(h, card.Bottom); y++ {
		for x := max(0, card.Left); x < min(w, card.Right); x++ {
			if insideRoundRect(card, x, y, radius) {
				pixels[y*w+x] |= 0xFF000000
			}
		}
	}
}

func max32(a, b int32) int32 {
	if a > b {
		return a
	}
	return b
}

func insideRect(r wapi.RECT, x, y int32) bool {
	return x >= r.Left && x < r.Right && y >= r.Top && y < r.Bottom
}

func insideRoundRect(r wapi.RECT, x, y, radius int32) bool {
	if !insideRect(r, x, y) {
		return false
	}
	if radius <= 0 {
		return true
	}
	// 只在四个角做圆角判断。
	cx := min32(max32(x, r.Left+radius), r.Right-radius)
	cy := min32(max32(y, r.Top+radius), r.Bottom-radius)
	dx, dy := int32(0), int32(0)
	if x < r.Left+radius {
		dx = r.Left + radius - x
	} else if x >= r.Right-radius {
		dx = x - (r.Right - radius - 1)
	}
	if y < r.Top+radius {
		dy = r.Top + radius - y
	} else if y >= r.Bottom-radius {
		dy = y - (r.Bottom - radius - 1)
	}
	if dx == 0 || dy == 0 {
		return true
	}
	return dx*dx+dy*dy <= radius*radius && cx >= 0 && cy >= 0
}

func min32(a, b int32) int32 {
	if a < b {
		return a
	}
	return b
}

func (d *nativeWindow) settingsModalHitAt(x, y int32) settingsHit {
	s := &d.settingsDlg
	for i := len(s.hits) - 1; i >= 0; i-- {
		h := s.hits[i]
		if !insideRect(h.rect, x, y) {
			continue
		}
		switch h.kind {
		case "seg", "toggle", "choice", "font", "font-item", "path":
			if !insideRect(s.content, x, y) {
				continue
			}
		}
		return h
	}
	return settingsHit{}
}

func (d *nativeWindow) settingsModalSetHover(x, y int32) {
	s := &d.settingsDlg
	if s.dropdown.open {
		return
	}
	hit := d.settingsModalHitAt(x, y)
	id := ""
	if hit.id != "" {
		id = hit.id
	}
	if id == s.hoverID {
		return
	}
	s.hoverID = id
	d.settingsModalRender()
}

func (d *nativeWindow) settingsModalClick(x, y int32) {
	// Overlay 优先：存在展开的下拉浮层时，点击一律由浮层处理并消费，
	// 绝不派发到底层控件（字号/Tab 缩进/开关/Footer 按钮）。
	if d.settingsDropdownOpen() {
		d.settingsDropdownMouseDown(x, y)
		return
	}
	hit := d.settingsModalHitAt(x, y)
	// 字体下拉已展开时：点击面板外/字体框外先收起，再照常处理这次点击；
	// 点击面板项与字体框本身交给下面的分支（选择/收起）。
	if d.settingsDlg.fontMenuOpen && hit.id != "font" && hit.kind != "font-item" {
		d.settingsDlg.fontMenuOpen = false
		d.settingsDlg.fontMenuItems = nil
		d.settingsModalRender()
	}
	if hit.id == "" {
		return
	}
	switch hit.kind {
	case "close":
		d.closeSettings()
	case "nav":
		if n := settingsPageFromID(hit.id); n >= 0 {
			d.settingsDlg.page = n
			d.settingsDlg.dropdown = settingsDropdown{}
			d.settingsDlg.fontMenuOpen = false
			d.settingsDlg.fontMenuItems = nil
			d.settingsDlg.scroll = 0
			d.settingsDlg.resetArmed = false
			d.settingsModalRender()
		}
	case "footer":
		switch hit.value {
		case "ok":
			d.closeSettings()
		case "reset":
			d.settingsModalResetPage()
		}
	case "seg":
		d.settingsModalSegment(hit)
	case "toggle":
		d.settingsModalToggle(hit.value)
	case "choice":
		s := &d.settingsDlg
		opts, selected := sshDropdownOptions(hit.id, s.working)
		s.dropdown = settingsDropdown{open: true, kind: hit.id, anchor: hit.rect, hover: -1, options: opts}
		s.fontMenuItems = make([]string, len(opts))
		for i, o := range opts {
			s.fontMenuItems[i] = o.label
			if strings.EqualFold(o.value, selected) {
				s.dropdown.scroll = int32(i) * d.px(28)
			}
		}
		d.settingsModalRender()
	case "font":
		// 点击字体框：展开/收起下拉（浮层），绝不再"点一下换一个字体"。
		s := &d.settingsDlg
		if s.dropdown.open {
			d.settingsDropdownClose()
			return
		}
		s.fontMenuItems = editorFontCandidates(s.working.EditorFont)
		s.fontMenuOpen = true
		s.dropdown = settingsDropdown{open: true, kind: "font", anchor: hit.rect, hover: -1,
			rowH: d.px(28), padY: d.px(4)}
		// 展开时把当前选中字体滚入可视区（几何在绘制时最终确定）。
		for i, name := range s.fontMenuItems {
			if strings.EqualFold(name, s.working.EditorFont) {
				s.dropdown.scroll = int32(i) * d.px(28)
				break
			}
		}
		d.settingsModalRender()
	case "font-item":
		s := &d.settingsDlg
		prev := s.working.EditorFont
		s.working.EditorFont = hit.value
		s.fontMenuOpen = false
		s.fontMenuItems = nil
		s.resetArmed = false
		if !strings.EqualFold(prev, hit.value) {
			d.settingsModalCommit()
		}
		d.settingsModalRender()
	case "path":
		if strings.HasPrefix(hit.id, "oracle:") {
			d.settingsOracleAction(hit.id)
			return
		}
		d.settingsModalPath(hit.value, hit.id)
	}
}

func settingsPageFromID(id string) int {
	switch id {
	case "nav:appearance":
		return 0
	case "nav:editor":
		return 1
	case "nav:query":
		return 2
	case "nav:ssh":
		return 3
	case "nav:oracle":
		return 5
	case "nav:general":
		return 4
	}
	return -1
}

func (d *nativeWindow) settingsModalSegment(hit settingsHit) {
	parts := strings.SplitN(hit.id, ":", 3)
	if len(parts) < 3 {
		return
	}
	group, value := parts[1], parts[2]
	s := &d.settingsDlg
	switch group {
	case "oracleprogram":
		s.working.LocalOracle.Mode = value
	case "theme":
		if value == "dark" {
			s.working.Theme = "dark"
		} else {
			s.working.Theme = "light"
		}
	case "accent":
		s.working.Accent = AccentMode(value)
	case "scale":
		s.working.UIScale = atoiSmall(value, 100)
	case "render":
		s.working.FontRendering = FontRenderingMode(value)
	case "fontsize":
		s.working.EditorFontSize = atoiSmall(value, 13)
	case "tab":
		s.working.TabWidth = atoiSmall(value, 2)
	case "timeout":
		s.working.TimeoutSec = settingsParseTimeoutSec(value)
	case "maxrows":
		s.working.MaxRows = atoiSmall(value, 5000)
	case "readonly":
		s.working.ReadOnlyPolicy = ReadOnlyPolicy(value)
	case "sshmonitor":
		s.working.SSHRemoteMonitorIntervalSec = atoiSmall(value, 3)
	case "sshlogformat":
		s.working.SSHLogRawANSI = value == "raw"
	case "termtheme":
		s.working.SSHTermTheme = value
	case "termfont":
		s.working.SSHTermFont = value
	case "termsize":
		s.working.SSHTermFontSize = atoiSmall(value, 13)
	case "blurcursor":
		s.working.SSHBlurCursorStyle = value
	case "cursor":
		s.working.SSHCursorStyle = value
	case "scrollback":
		s.working.SSHScrollbackLines = atoiSmall(value, 10000)
	case "keepalive":
		s.working.SSHKeepaliveSec = atoiSmall(value, sshKeepaliveDefaultSec)
	default:
		return
	}
	s.resetArmed = false
	d.settingsModalCommit()
}

func (d *nativeWindow) settingsModalToggle(id string) {
	s := &d.settingsDlg
	switch id {
	case "autocomplete":
		s.working.AutoComplete = !s.working.AutoComplete
	case "linenumbers":
		s.working.ShowLineNumbers = !s.working.ShowLineNumbers
	case "wordwrap":
		s.working.WordWrap = !s.working.WordWrap
	case "closeconfirm":
		s.working.CloseConfirm = !s.working.CloseConfirm
	case "multiinstance":
		s.working.AllowMultipleInstances = !s.working.AllowMultipleInstances
	case "oracleself":
		s.working.LocalOracle.ShowSelf = !s.working.LocalOracle.ShowSelf
	case "oraclelocal":
		s.working.LocalOracle.Disabled = !s.working.LocalOracle.Disabled
	case "sshreconnect":
		s.working.SSHAutoReconnect = !s.working.SSHAutoReconnect
	case "sshremotemonitor":
		s.working.SSHRemoteMonitor = !s.working.SSHRemoteMonitor
	case "sshlogauto":
		s.working.SSHLogAutoRecord = !s.working.SSHLogAutoRecord
	case "sshhighlight":
		s.working.SSHKeywordHighlight = !s.working.SSHKeywordHighlight
	case "sshtermcolor":
		s.working.SSHTermColor = !s.working.SSHTermColor
	default:
		return
	}
	s.resetArmed = false
	d.settingsModalCommit()
}

// editorFontCandidates 返回字体下拉的候选族：
// 优先常用等宽族（按偏好顺序），其次是系统中其它等宽/代码字体；当前字体永远在列表内。
// 已安装字体集合由 EnumFontFamiliesExW 枚举（见 font_windows.go），空集合时退回偏好列表。
func editorFontCandidates(current string) []string {
	preferred := []string{
		"Cascadia Mono", "Cascadia Code", "Consolas", "JetBrains Mono", "Fira Code",
		"Source Code Pro", "IBM Plex Mono", "DejaVu Sans Mono", "Lucida Console", "Courier New",
	}
	installed := loadInstalledFonts()
	seen := map[string]bool{}
	out := make([]string, 0, len(preferred)+4)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[strings.ToLower(name)] {
			return
		}
		seen[strings.ToLower(name)] = true
		out = append(out, name)
	}
	// 当前字体排最前：用户永远能看到自己的选择，即使系统未安装（会显示回退提示）。
	if strings.TrimSpace(current) != "" {
		add(current)
	}
	if len(installed) == 0 {
		for _, name := range preferred {
			add(name)
		}
	} else {
		for _, name := range preferred {
			if installed[strings.ToLower(name)] {
				add(name)
			}
		}
		// 其它看起来是等宽/代码字体的族，按名称排序后追加。
		var extra []string
		for lower := range installed {
			if strings.Contains(lower, "mono") || strings.Contains(lower, "code") ||
				strings.Contains(lower, "consol") || strings.Contains(lower, "courier") {
				extra = append(extra, lower)
			}
		}
		sort.Strings(extra)
		for _, lower := range extra {
			add(displayFontName(lower))
		}
	}
	if len(out) > 12 {
		out = out[:12]
	}
	return out
}

// displayFontName 把枚举得到的小写族名恢复成常见大小写形式（仅用于展示）。
func displayFontName(lower string) string {
	words := strings.Fields(lower)
	for i, w := range words {
		if w == "" {
			continue
		}
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

func (d *nativeWindow) settingsModalPath(kind, id string) {
	switch id {
	case "path:workspace:open":
		dir := d.workspaceSettingsDir()
		_ = os.MkdirAll(dir, 0o755)
		wapi.ShellExecuteW(d.settingsDlg.hwnd, "open", dir, "", "", 1)
	case "path:workspace:copy":
		d.settingsModalCopyPath(d.workspaceSettingsDir())
	case "path:settings:open":
		p := settingsPath()
		if p == "" {
			return
		}
		_ = os.MkdirAll(filepath.Dir(p), 0o755)
		if _, err := os.Stat(p); err != nil {
			wapi.ShellExecuteW(d.settingsDlg.hwnd, "open", filepath.Dir(p), "", "", 1)
			return
		}
		cmd := exec.Command("explorer.exe", "/select,", p)
		_ = cmd.Start()
	case "path:settings:copy":
		d.settingsModalCopyPath(settingsPath())
	case "path:audit:open":
		dir := d.workbenchDir()
		_ = os.MkdirAll(dir, 0o755)
		wapi.ShellExecuteW(d.settingsDlg.hwnd, "open", dir, "", "", 1)
	case "path:audit:copy":
		d.settingsModalCopyPath(d.workbenchDir())
	case "path:download:open":
		dir := d.settingsDownloadDir()
		_ = os.MkdirAll(dir, 0o755)
		wapi.ShellExecuteW(d.settingsDlg.hwnd, "open", dir, "", "", 1)
	case "path:download:copy":
		d.settingsModalCopyPath(d.settingsDownloadDir())
	case "path:download:select":
		if dir, ok := settingsPickFolder(d.settingsDlg.hwnd, d.settingsDownloadDir()); ok && dir != "" {
			d.settingsDlg.working.DownloadDir = dir
			d.settingsDlg.resetArmed = false
			if d.settingsModalCommit() {
				d.settingsModalToast("已更新下载目录")
			}
		}
	case "path:download:reset":
		d.settingsDlg.working.DownloadDir = defaultSettings().DownloadDir
		d.settingsDlg.resetArmed = false
		if d.settingsModalCommit() {
			d.settingsModalToast("下载目录已恢复默认")
		}
	case "path:sshlog:open":
		dir := d.settingsSSHLogDir()
		_ = os.MkdirAll(dir, 0o755)
		wapi.ShellExecuteW(d.settingsDlg.hwnd, "open", dir, "", "", 1)
	case "path:sshlog:copy":
		d.settingsModalCopyPath(d.settingsSSHLogDir())
	}
	_ = kind
}

func (d *nativeWindow) settingsModalCopyPath(path string) {
	if path == "" {
		return
	}
	if clipboardWriter(d.settingsDlg.hwnd, path) {
		d.settingsModalToast("已复制路径")
	} else {
		d.settingsModalToast("无法写入剪贴板")
	}
}

func (d *nativeWindow) settingsModalScrollTo(pos int64) {
	s := &d.settingsDlg
	s.scroll = max32(0, int32(pos))
	d.settingsModalRender()
}

func (d *nativeWindow) settingsModalScroll(delta int32) {
	s := &d.settingsDlg
	if !s.open || delta == 0 {
		return
	}
	// 使用最近绘制时按实际字体、换行和 DPI 测得的滚动范围。
	maxScroll := int32(s.scrollbar.MaxPos)
	step := d.px(54) * delta / 120
	if step == 0 {
		step = delta
	}
	s.scroll = max32(0, min32(s.scroll-step, maxScroll))
	d.settingsModalRender()
}

// settingsModalCommit publishes settings only after the file is saved.
func (d *nativeWindow) settingsModalCommit() bool {
	state := &d.settingsDlg
	if !state.open {
		return false
	}
	applied := state.working.normalized()
	if applied == d.app.settings {
		state.working = applied
		d.settingsModalRender()
		return true
	}
	if err := saveSettingsChanges(d.app.settings, applied); err != nil {
		state.working = d.app.settings
		d.settingsModalToast("保存设置失败")
		return false
	}
	policyChanged := d.app.settings.ReadOnlyPolicy != applied.ReadOnlyPolicy
	if policyChanged {
		for _, tab := range d.app.sessions {
			tab.readOnlyOverride = false
		}
	}
	state.working = applied
	d.applyLoadedSettings(applied)
	if policyChanged {
		d.refreshConnectionStatusBar()
	}
	d.invalidate()
	d.settingsModalRender()
	return true
}

func (d *nativeWindow) settingsModalResetPage() {
	s := &d.settingsDlg
	now := time.Now()
	if !s.resetArmed || now.Sub(s.resetAt) > 3*time.Second {
		s.resetArmed, s.resetAt = true, now
		d.settingsModalToast("再次点击确认恢复本页默认")
		d.settingsModalRender()
		time.AfterFunc(3*time.Second, func() {
			d.postToUI(func() {
				if d.settingsDlg.open && d.settingsDlg.resetArmed && time.Since(d.settingsDlg.resetAt) >= 3*time.Second {
					d.settingsDlg.resetArmed = false
					d.settingsModalRender()
				}
			})
		})
		return
	}
	s.working = defaultSettingsForPage(s.page, s.working)
	s.resetArmed = false
	if d.settingsModalCommit() {
		d.settingsModalToast("本页已恢复默认")
	}
}

func (d *nativeWindow) settingsModalToast(msg string) {
	s := &d.settingsDlg
	s.toast, s.toastAt = msg, time.Now()
	d.settingsModalRender()
	time.AfterFunc(1800*time.Millisecond, func() {
		d.postToUI(func() {
			if d.settingsDlg.open && time.Since(d.settingsDlg.toastAt) >= 1800*time.Millisecond {
				d.settingsDlg.toast = ""
				d.settingsModalRender()
			}
		})
	})
}

func defaultSettingsForPage(page int, base AppSettings) AppSettings {
	def := defaultSettings()
	s := base
	switch page {
	case 0:
		s.Theme, s.Accent, s.UIScale, s.FontRendering = def.Theme, def.Accent, def.UIScale, def.FontRendering
	case 1:
		s.EditorFont, s.EditorFontSize, s.TabWidth = def.EditorFont, def.EditorFontSize, def.TabWidth
		s.ShowLineNumbers, s.AutoComplete, s.WordWrap = def.ShowLineNumbers, def.AutoComplete, def.WordWrap
	case 2:
		s.TimeoutSec, s.MaxRows, s.ReadOnlyPolicy = def.TimeoutSec, def.MaxRows, def.ReadOnlyPolicy
	case 3:
		s.DownloadDir, s.SSHAutoReconnect = def.DownloadDir, def.SSHAutoReconnect
		s.SSHRemoteMonitor, s.SSHRemoteMonitorIntervalSec = def.SSHRemoteMonitor, def.SSHRemoteMonitorIntervalSec
		s.SSHLogAutoRecord, s.SSHLogRawANSI, s.SSHLogDir = def.SSHLogAutoRecord, def.SSHLogRawANSI, def.SSHLogDir
		s.SSHTermTheme, s.SSHTermFont, s.SSHTermFontSize = def.SSHTermTheme, def.SSHTermFont, def.SSHTermFontSize
		s.SSHBlurCursorStyle = def.SSHBlurCursorStyle
		s.SSHCursorStyle, s.SSHScrollbackLines, s.SSHKeywordHighlight = def.SSHCursorStyle, def.SSHScrollbackLines, def.SSHKeywordHighlight
		s.SSHTermColor = def.SSHTermColor
		s.SSHKeepaliveSec = def.SSHKeepaliveSec
	case 5:
		s.LocalOracle = def.LocalOracle
	case 4:
		s.CloseConfirm = def.CloseConfirm
		s.AllowMultipleInstances = def.AllowMultipleInstances
	}
	return s.normalized()
}

func atoiSmall(s string, fallback int) int {
	n := 0
	for _, r := range s {
		if r < '0' || r > '9' {
			return fallback
		}
		n = n*10 + int(r-'0')
	}
	if s == "" {
		return fallback
	}
	return n
}

func settingsWindowProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := settingsOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0113: // WM_TIMER
		if wParam == settingsBufferTimer {
			settingsKillTimer.Call(hwnd, settingsBufferTimer)
			releasePopupBuffer(hwnd)
			return 0
		}
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT：分层窗口内容由 UpdateLayeredWindow 提交
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := beginPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		_ = dc
		endPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x020A: // WM_MOUSEWHEEL
		if d != nil {
			delta := int32(int16((wParam >> 16) & 0xFFFF))
			// Overlay 优先：展开期间滚轮只滚动下拉列表，绝不滚动父页面。
			if d.settingsDropdownWheel(delta) {
				return 0
			}
			d.settingsModalScroll(delta)
		}
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if d.settingsDlg.scrollbar.Dragging {
				if changed, pos := d.settingsDlg.scrollbar.OnMouseMove(int(x), int(y)); changed {
					d.settingsModalScrollTo(pos)
				}
				return 0
			}
			if !d.settingsDlg.tracking {
				trackPopupLeave(hwnd)
				d.settingsDlg.tracking = true
			}
			// Overlay 优先：展开期间只更新面板内高亮，不打扰底层控件。
			if d.settingsDropdownMoveOver(x, y) {
				return 0
			}
			d.settingsModalSetHover(x, y)
		}
		return 0
	case 0x0201: // WM_LBUTTONDOWN
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			// Overlay 优先：展开期间任何按下都由下拉面板处理并消费。
			if d.settingsDropdownMouseDown(x, y) {
				return 0
			}
			if d.settingsDlg.scrollbar.OnMouseDown(int(x), int(y)) {
				d.settingsModalScrollTo(d.settingsDlg.scrollbar.Pos)
				return 0
			}
		}
		return 0
	case 0x02A3: // WM_MOUSELEAVE
		if d != nil {
			d.settingsDlg.tracking = false
			if d.settingsDlg.hoverID != "" {
				d.settingsDlg.hoverID = ""
				d.settingsModalRender()
			}
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if d != nil {
			if d.settingsDlg.dropdown.swallowUp {
				d.settingsDlg.dropdown.swallowUp = false
				return 0
			}
			if d.settingsDlg.dropdown.open {
				return 0
			}
			if d.settingsDlg.scrollbar.Dragging {
				d.settingsDlg.scrollbar.OnMouseUp()
				return 0
			}
			d.settingsModalClick(int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF)))
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if d != nil && d.settingsDropdownKey(wParam) {
			return 0
		}
		if d != nil && wParam == vkEscape {
			d.settingsModalEscape()
			return 0
		}
		if d != nil && wParam == vkReturn {
			d.closeSettings()
			return 0
		}
	case 0x0010: // WM_CLOSE
		if d != nil {
			d.closeSettings()
			return 0
		}
		destroyWindowW.Call(hwnd)
		return 0
	case 0x0002: // WM_DESTROY
		settingsOwners.Delete(hwnd)
		releasePopupBuffer(hwnd)
		if d != nil && d.settingsDlg.hwnd == hwnd {
			if d.settingsDlg.previewFont != 0 {
				deleteObject.Call(d.settingsDlg.previewFont)
			}
			d.settingsDlg = settingsModalState{}
			if d.hwnd != 0 {
				settingsEnable.Call(d.hwnd, 1)
			}
		}
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

// settingsParseTimeoutSec 解析"执行超时"分段值：负数（-1）表示不限。
// atoiSmall 只接受纯数字，会把 -1 回落成默认值，因此这里单独解析。
func settingsParseTimeoutSec(v string) int {
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return 30
	}
	if n < 0 {
		return -1
	}
	switch n {
	case 30, 60, 120, 300, 600:
		return n
	}
	return 30
}

// settingsModalEscape 处理 Esc：存在展开的下拉浮层时只收起浮层，否则关闭设置窗口。
func (d *nativeWindow) settingsModalEscape() {
	if d == nil {
		return
	}
	if d.settingsDropdownOpen() || d.settingsDlg.fontMenuOpen {
		d.settingsDropdownClose()
		return
	}
	d.closeSettings()
}

func sshDropdownOptions(id string, w AppSettings) ([]settingsOption, string) {
	if id == "termtheme" {
		return []settingsOption{{"跟随应用", "follow"}, {"One Dark", "one-dark"}, {"Dracula", "dracula"}, {"Tokyo Night", "tokyo-night"}, {"Solarized Dark", "solarized-dark"}, {"浅色", "light-classic"}}, w.SSHTermTheme
	}
	opts := []settingsOption{{"跟随编辑器", ""}}
	for _, name := range editorFontCandidates(w.SSHTermFont) {
		opts = append(opts, settingsOption{name, name})
	}
	return opts, w.SSHTermFont
}

func (s *settingsModalState) dropdownSelected(i int) bool {
	if s.dropdown.options == nil {
		return strings.EqualFold(s.fontMenuItems[i], s.working.EditorFont)
	}
	value := s.working.SSHTermFont
	if s.dropdown.kind == "termtheme" {
		value = s.working.SSHTermTheme
	}
	return strings.EqualFold(s.dropdown.options[i].value, value)
}

// settingsDropdown owns the single overlay shared by editor and SSH settings.
type settingsDropdown struct {
	options   []settingsOption
	open      bool
	kind      string
	anchor    wapi.RECT
	rect      wapi.RECT
	rowH      int32
	padY      int32
	scroll    int32
	maxScroll int32
	hover     int  // 高亮项下标；-1 表示无
	swallowUp bool // 已消费按下：吞掉随后的抬起，避免二次派发
	scrollbar SlimScrollBarCore
}

// settingsDropdownOpen 返回当前是否有展开的下拉浮层。
func (d *nativeWindow) settingsDropdownOpen() bool {
	return d != nil && d.settingsDlg.dropdown.open
}

// settingsDropdownClose 收起浮层（不改变任何配置值）。
func (d *nativeWindow) settingsDropdownClose() {
	s := &d.settingsDlg
	if !s.dropdown.open && !s.fontMenuOpen {
		return
	}
	s.dropdown = settingsDropdown{}
	s.fontMenuOpen = false
	s.fontMenuItems = nil
	if strings.HasPrefix(s.hoverID, "font:") {
		s.hoverID = ""
	}
	d.settingsModalRender()
}

// settingsDropdownItemAt 返回面板内某点对应的选项下标（-1 表示不在任何选项上）。
func (d *nativeWindow) settingsDropdownItemAt(x, y int32) int {
	s := &d.settingsDlg
	dd := s.dropdown
	if !dd.open || len(s.fontMenuItems) == 0 {
		return -1
	}
	inner := box(dd.rect.Left, dd.rect.Top+dd.padY, dd.rect.Right-dd.rect.Left, dd.rect.Bottom-dd.rect.Top-2*dd.padY)
	if !insideRect(inner, x, y) || (dd.options != nil && dd.maxScroll > 0 && x >= dd.rect.Right-d.px(12)) {
		return -1
	}
	idx := int((y - inner.Top + dd.scroll) / max32(1, dd.rowH))
	if idx < 0 || idx >= len(s.fontMenuItems) {
		return -1
	}
	return idx
}

// settingsDropdownScrollBy 在面板内滚动（steps>0 向下）。
func (d *nativeWindow) settingsDropdownScrollBy(steps int32) {
	s := &d.settingsDlg
	dd := &s.dropdown
	if !dd.open || dd.maxScroll <= 0 {
		return
	}
	next := dd.scroll + steps*dd.rowH
	dd.scroll = max32(0, min32(dirClampMax(dd.maxScroll), next))
	dd.hover = -1
	s.hoverID = ""
	d.settingsModalRender()
}

func dirClampMax(v int32) int32 { return v }

// settingsDropdownApply 选中当前高亮项并收起。
func (d *nativeWindow) settingsDropdownApply(index int) bool {
	s := &d.settingsDlg
	if !ddIndexValid(index, len(s.fontMenuItems)) {
		return false
	}
	if s.dropdown.options != nil {
		group, value := s.dropdown.kind, s.dropdown.options[index].value
		d.settingsDropdownClose()
		d.settingsModalSegment(settingsHit{id: "seg:" + group + ":" + value})
		return true
	}
	name := s.fontMenuItems[index]
	if !strings.EqualFold(name, s.working.EditorFont) {
		s.working.EditorFont = name
		s.resetArmed = false
		d.settingsDropdownClose()
		d.settingsModalCommit()
		d.settingsModalRender()
		return true
	}
	d.settingsDropdownClose()
	return true
}

func ddIndexValid(i, n int) bool { return i >= 0 && i < n }

// settingsDropdownMove 移动高亮项（delta=-1 上移）。
func (d *nativeWindow) settingsDropdownMove(delta int) {
	s := &d.settingsDlg
	n := len(s.fontMenuItems)
	if !s.dropdown.open || n == 0 {
		return
	}
	next := s.dropdown.hover
	if !ddIndexValid(next, n) {
		// 从当前选中项开始，找不到则从头/尾。
		next = 0
		for i := range s.fontMenuItems {
			if s.dropdownSelected(i) {
				next = i
			}
		}
	}
	next += delta
	if next < 0 {
		next = 0
	}
	if next >= n {
		next = n - 1
	}
	s.dropdown.hover = next
	// 保证高亮项可见。
	if s.dropdown.rowH > 0 {
		viewH := s.dropdown.rect.Bottom - s.dropdown.rect.Top - 2*s.dropdown.padY
		top := int32(next) * s.dropdown.rowH
		if top < s.dropdown.scroll {
			s.dropdown.scroll = top
		} else if top+s.dropdown.rowH > s.dropdown.scroll+viewH {
			s.dropdown.scroll = top + s.dropdown.rowH - viewH
		}
		s.dropdown.scroll = max32(0, min32(s.dropdown.maxScroll, s.dropdown.scroll))
	}
	d.settingsModalRender()
}

// settingsDropdownKey 处理展开期间的键盘（返回 true 表示已消费）。
func (d *nativeWindow) settingsDropdownKey(key uintptr) bool {
	if !d.settingsDropdownOpen() {
		return false
	}
	switch key {
	case vkEscape:
		// 只收下拉，不关闭设置窗。
		d.settingsDropdownClose()
		return true
	case 0x26: // Up
		d.settingsDropdownMove(-1)
		return true
	case 0x28: // Down
		d.settingsDropdownMove(1)
		return true
	case vkReturn:
		d.settingsDropdownApply(d.settingsDlg.dropdown.hover)
		return true
	case 0x21, 0x22: // PageUp / PageDown
		steps := int32(-1)
		if key == 0x22 {
			steps = 1
		}
		d.settingsDropdownScrollBy(steps * 3)
		return true
	}
	return true // 展开期间吞掉其它按键，避免误触底层快捷键
}

// settingsDropdownMouseDown 处理展开期间的按下（返回 true 表示已消费）。
func (d *nativeWindow) settingsDropdownMouseDown(x, y int32) bool {
	s := &d.settingsDlg
	dd := &s.dropdown
	if !dd.open {
		return false
	}
	dd.swallowUp = true
	// 点击触发框本身：收起。
	if insideRect(dd.anchor, x, y) {
		d.settingsDropdownClose()
		return true
	}
	// 面板内：选项 → 选中；滚动条 → 翻页；内边距 → 仅消费。
	if insideRect(dd.rect, x, y) {
		if index := d.settingsDropdownItemAt(x, y); index >= 0 {
			d.settingsDropdownApply(index)
			return true
		}
		if dd.maxScroll > 0 && x >= dd.rect.Right-d.px(12) {
			// 紧凑滚动条：按点击位置翻页（不依赖拖动，滚轮仍是主通道）。
			if y < dd.rect.Top+(dd.rect.Bottom-dd.rect.Top)/2 {
				d.settingsDropdownScrollBy(-3)
			} else {
				d.settingsDropdownScrollBy(3)
			}
		}
		return true
	}
	// 面板外：仅收起并消费，绝不触发底层控件。
	d.settingsDropdownClose()
	return true
}

// settingsDropdownWheel 处理展开期间的滚轮（返回 true 表示已消费）。
func (d *nativeWindow) settingsDropdownWheel(delta int32) bool {
	if !d.settingsDropdownOpen() {
		return false
	}
	steps := -delta / 120
	if steps == 0 {
		if delta > 0 {
			steps = -1
		} else {
			steps = 1
		}
	}
	d.settingsDropdownScrollBy(steps)
	return true
}

// settingsDropdownMoveOver 只在展开期间更新面板内 hover（不触碰底层控件）。
func (d *nativeWindow) settingsDropdownMoveOver(x, y int32) bool {
	s := &d.settingsDlg
	if !s.dropdown.open {
		return false
	}
	hover := d.settingsDropdownItemAt(x, y)
	id := ""
	if hover >= 0 {
		s.dropdown.hover = hover
		id = "font:" + s.fontMenuItems[hover]
	}
	if s.hoverID != id || s.dropdown.hover != hover {
		s.hoverID = id
		d.settingsModalRender()
	}
	return true
}
