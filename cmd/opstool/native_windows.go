package main

// Win32 原生工作台宿主窗口（D02 起全面重做）。
//
// 负责：注册窗口类、创建主窗、管理 Scintilla 编辑面板、消息循环、鼠标/键盘/
// 分栏拖动/滚轮事件、命中分发与焦点链，以及把模拟服务事件回投 UI 线程。

import (
	"fmt"
	"os"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"

	"opstool/internal/core"
	"opstool/internal/core/browse"
	"opstool/internal/core/datatransfer"
	sqltext "opstool/internal/core/sqltext"
	"opstool/internal/editor"
	"opstool/internal/sqlstore"
)

const (
	nativeClass  = "OpsToolWorkbench"
	wmCommand    = 0x0111
	wmProbe      = 0x8001 // WM_APP + 1（保留自检路径）
	wmProbeDone  = 0x8002
	wmUserEvent  = 0x8003 // 模拟服务事件回投
	postCount    = 3000
	wmDpiChanged = 0x02E0 // WM_DPICHANGED
)

var (
	nativeUI *nativeWindow
)

type nativeWindow struct {
	home              homePage
	reclaim           memoryReclaimer
	sqlCompletion     sqlCompletionState
	explorerCollapsed bool
	explorerMenu      explorerMenuState
	explorerMenuHwnd  uintptr
	toolPopup         toolPopup
	toolbarRects      [3]wapi.RECT
	sqlToolsAnchor    wapi.RECT
	tabScroll         int32
	tabViewportW      int32
	tabMaxScroll      int32
	tabWidths         []int32
	emptyExplorer     *session
	connectionHealth  map[string]explorerHealth
	disconnectedAt    map[string]time.Time
	favoritesStore    *sqlstore.FavoritesStore
	shortcutStore     *sqlstore.FavoritesStore
	shortcutStoreErr  error
	historyStore      *sqlstore.SQLHistoryStore
	explorerTip       explorerTooltip
	explorerTipTimer  *time.Timer
	toastTimer        *time.Timer
	toastHWND         uintptr
	snippetDlg        snippetDialogState
	dbCacheMu         sync.Mutex
	dbListLoading     map[string]bool
	// explorerSelectedNode 是对象浏览器私有 UI 状态：仅记录左侧树当前左键选中/
	// 右键命中的节点上下文，供树高亮、右键菜单、搜索定位与右侧详情使用。
	// 它绝不参与 SQL 执行上下文或左下角连接状态栏的派生。
	explorerSelectedNode tabContext
	// connStatus 是左下角连接状态栏的派生缓存，只由 refreshConnectionStatusBar 标脏。
	connStatus          statusBarConnCache
	colResizeKey        string
	colResizeStartX     int32
	colResizeBaseW      int32
	gridSelecting       bool
	gridSel             gridSelectionCapture
	gridReleaseSuppress bool
	lastColWidths       map[string]int32
	drawerDragging      bool
	drawerStartX        int32
	drawerBaseW         int32
	gridFocused         bool
	inspectorSelection  inspectorSelection
	inspectorExtra      []string
	deps                dependencyState
	dependencyEpoch     uint64
	exportEpoch         uint64
	sqlEmptyActive      bool
	pendingFind         string
	pendingFindNode     string
	closeConfirmed      bool
	modal               modalDialog
	confirm             confirmPopup
	completionPopup     completionPopup
	completionAll       []sqltext.CompletionItem
	completionPrefix    string
	cellViewText        string
	cellViewLines       []string
	dbCache             map[string][]string
	uiFav               map[string]bool
	explorerWidth       int32
	explorerDragging    bool
	// explorerScrollPressed 记录本次按下是否落在对象树滚动条上（含轨道）：
	// 抬起时直接消费，禁止穿透到树节点触发选中/展开。
	explorerScrollPressed bool
	explorerScrollOwner   *session
	explorerResizeKind    string // "" | "ssh-side" | "ssh-sftp"（SSH 面板拖动）
	explorerDragInset     int32
	explorerPageLimit     int
	explorerSort          string
	procedurePrefs        map[string]procedurePreference
	searchNav             searchNavigation
	importInspector       datatransfer.TargetInspector
	importRunner          datatransfer.ImportRunner
	explorerDoubleClick   bool
	lastExplorerOpenKey   string
	lastExplorerOpenAt    time.Time
	paintedFocusView      focusView
	hasPaintedFocusView   bool
	paintFocusAction      action // 绘制前算好的焦点动作，供绘制期自绘全选态判定
	focusMemory           map[focusView]action

	hwnd        uintptr
	dpi         int32
	baseDPI     int32
	applyingDPI bool
	settingsDlg settingsModalState
	// 新建表设计器：当前页几何与正在编辑的单元格（供输入命中与原生 EDIT 覆盖使用）。
	ctPage               ctPageLayout
	ctActiveCell         string
	ctEdit               ctEditOverlay
	ctTypeMenu           ctTypeMenu
	ctPicker             ctPicker
	ctCopySourceTable    string
	ctEditBody           bool
	sshPreferenceFont    uintptr
	sshPreferenceCJKFont uintptr
	sshMoreAnchor        wapi.RECT
	sshToolsShown        int
	sftpEditor           *sftpEditorWindow
	sftpEditorReadSeq    int
	wizardRunSeq         int
	thread               uint32
	instance             uintptr
	painter              nativePainter
	app                  *appState
	hits                 hitRegistry
	popupHits            hitRegistry
	windowBuffer         paintBuffer
	popupBuffer          paintBuffer
	windowHover          hoverState
	popupHover           hoverState
	paintHover           *hoverState
	titleBarDirty        bool
	explorerTreeDirty    bool
	tabBarDirty          bool
	emptyStateDirty      bool
	resultGridDirty      bool
	rightDrawerDirty     bool
	statusBarDirty       bool
	settingsModalDirty   bool
	themeTrace           func(string)
	editBrush            uintptr
	editBrushDark        bool
	fieldBrush           uintptr
	fieldBrushDark       bool
	slimBySci            map[uintptr]*slimScrollPair
	slimSyncing          bool
	gridDragBar          *SlimScrollBarCore
	gridInput            *gridCellInput
	gridInputHwnd        uintptr
	gridNullItalicFont   uintptr
	gridNullFontDPI      int32
	gridMenuTarget       editGridMenuTarget
	snippetMgr           snippetManagerState
	snippetConfirm       snippetConfirmState
	// API 集合树右键目标（阶段二：改名/移动/删除）。
	apiCtxColl     string
	apiCtxReq      string
	apiCtxAnchor   wapi.RECT
	apiCtxBlank    bool               // 右键目标为集合树空白区
	sidebarFilter  sidebarFilterState // API/SSH 侧栏筛选框的原生 EDIT 状态
	sshOutputDirty bool
	sshCursorTimer *time.Timer // SSH 终端自绘光标闪烁定时器
	sshTabCtx      int         // 会话标签右键目标下标

	gridDragSessionID  int
	gridDragResult     *resultSnapshot
	gridDragResultTab  int
	gridPaint          resultGridPaint
	gridPaintPending   bool
	gridPaintHits      hitRegistry
	gridPaintHover     []wapi.RECT
	gridLayout         resultGridLayout
	layout             layout
	editorLib          *editor.Library
	panes              map[int]*editor.Pane // 仅当前激活 SQL 会话 → 唯一物理 sqlPane
	sqlPane            *editor.Pane         // 全工作台唯一物理 Scintilla 视图
	sqlScratchDoc      uintptr              // 切换/回收文档时承载视图的空文档
	mock               *mockService
	querySvc           queryService // 测试可注入的执行服务；nil 时回退 mock
	live               *liveWorkbench
	exportUI           exportProgress
	exportDialogTarget func(title, defaultName string) string
	queryClosePrompt   bool
	popup              uintptr
	popupKind          string
	uiaExperimental    bool
	uiaRoot            *uiaWindowProvider
	uiaSQL             uiaSQLRegions
	popupFocus         int
	conn               *connDialogState
	startSize          string
	clipPending        bool
	sftpComposing      bool
	ime                imeState       // D52 IME 组合态
	authProv           authProvider   // D57 认证凭据提供者（Demo=mock，live=credentials.Store）
	sshLive            *sshLive       // D63 -live SSH/SFTP 桥
	sshPendingToken    map[int]string // UI 会话 id → 待确认指纹令牌（首次指纹）
	sshHostsErr        error
	// G-TC-M2：任务中心本帧命中矩形（滚轮路由；绘制时回填）。
	taskCenterHitRect       wapi.RECT
	taskCenterDetailHitRect wapi.RECT
	liveDataDir             string // -live 数据目录（SSH 主机持久化）
	workspaceInstance       int
	workspaceDir            string
	workspaceRecoveryNotice bool
	activation              workspaceActivationState
	netCfg                  tracerNetConfigState
	focusAfterPaint         action
	objectSearch            objectSearchField
	apiURL                  apiURLGeometry
	connPicker              connPickerState // V601 连接选择下拉（本线原型，动作 conn-open/conn-pick）
	find                    findState       // V605 编辑器轻量查找
	findBarHwnd             uintptr         // 悬浮查找条独立子窗
	findOverlayOn           bool            // 真实工作台才启用悬浮查找条子窗
	loadingToast            string          // 当前"异步加载中"Toast 文案（完成即清）
	tabScrollActive         int             // 已自动滚动到视野的激活标签索引（-1 强制下次重算）
	tabRevealPending        bool            // 下一次重绘需要把激活标签滚入视口
	sqlHistory              sqlHistoryState // D1 SQL 执行历史只读详情（ui_v16_sql_historydetail）

	// 交互状态
	focusIndex int
	// textTargetKind：点击 API/SSH 搜索框后记住的稳定文本目标（避免按序 focusIndex 在树过滤后漂移）。
	textTargetKind      string
	keyboardFocus       bool // 键盘导航中（显示焦点环）；鼠标点击后清除
	mouseDown           bool
	captionPressed      string
	pressedResultAction action
	dragSplit           bool
	splitterCaptured    bool
	dragStartY          int32
	dragStartR          float64
	dragScroll          int32
	pendingEdit         int
	toastTicks          int

	// 自检（保留 Demo 路径）
	started                   time.Time
	probeFn                   func()
	probe                     probeResult
	ready                     bool
	closePending              bool
	downloadDialogOpen        bool
	downloadDialogTarget      func(title, defaultName string) string
	downloadConfirmOverwrite  func() bool
	reconfirmOverwriteConfirm func() bool // G-TC-M3：重新确认覆盖对话框（测试注入）
	smoke                     bool
	smokePassed               bool
	maximized                 bool
	active                    bool
	explorerV4                bool
	eventMu                   sync.Mutex
	pending                   []func()
	wakeupPosted              bool // protected by eventMu
	closed                    bool

	// D22 重绘诊断计数（仅 OPS_DEBUG_PAINT 时输出）。
	paintCount   int64
	bufferedHits int64
	gdiFontCount int64
	// invalidateCount 供回归测试观察「仅状态提示变化也会触发重绘」。
	invalidateCount int64

	// 全站 Tooltip 脏区跟踪与共享非激活提示浮窗。
	paintedTipRect    wapi.RECT // 上一帧已上屏提示框（含阴影外扩）
	frameTipRect      wapi.RECT // 本帧提示框（含阴影外扩）
	tipPopupHwnd      uintptr
	tipPopupRect      wapi.RECT // 屏幕坐标卡片矩形
	tipPopupLabel     string
	tipPopupWanted    bool
	tooltipFrameShown bool
}

func runNative(opts startOptions) error {
	smoke := opts.smoke
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	lib, err := editor.Load()
	if err != nil {
		return err
	}
	d := &nativeWindow{
		dpi: systemDPI(), thread: windows.GetCurrentThreadId(), smoke: smoke,
		editorLib: lib, panes: map[int]*editor.Pane{},
		explorerV4: true, // 生产窗口启用对象浏览器 v4（原型重构）
	}
	if opts.uiaExperimental && startUIAApartment() {
		d.setUIAExperimental(true)
		defer uiaCoUninitialize.Call()
		defer d.closeUIARoot()
	}
	if opts.forceDPI > 0 {
		d.dpi = opts.forceDPI
	}
	d.baseDPI = d.dpi
	allowMultiple := false
	if opts.verificationMode() {
		d.app = newAppState()
		d.authProv = newMockAuthProvider()
		d.mock = newMockService()
		d.mock.emitToUI = d.postToUI
	} else {
		settings := loadSettingsFile(settingsPath())
		allowMultiple = settings.AllowMultipleInstances
		lease, err := d.initStartupWorkspace(opts.dataDir, settings.AllowMultipleInstances)
		if err != nil {
			return err
		}
		defer lease.Close()
		defer d.live.close()
		if d.sshLive != nil {
			defer d.sshLive.close()
		}
		d.authProv = d.live.creds
		d.loadSettings(settings)
	}
	d.refreshAuthRefs()
	gDPI = d.dpi
	if opts.theme == "dark" {
		d.app.settings.Theme = "dark"
	} else if opts.theme == "light" {
		d.app.settings.Theme = "light"
	}
	if !opts.verificationMode() {
		d.app.theme = newThemeAccent(d.app.settings.Theme == "dark", d.app.settings.Accent)
		d.app.sqlTimeoutSec = d.app.settings.TimeoutSec
		d.dpi = max(96, (d.baseDPI*int32(d.app.settings.UIScale)+50)/100)
		gDPI = d.dpi
	} else if opts.theme == "dark" {
		d.app.theme = newTheme(true)
	}
	if opts.module == "" && !opts.verificationMode() && opts.open == "" {
		opts.module = firstNonEmpty(d.app.settings.Startup, "home")
	}
	if m, ok := moduleFromKey(opts.module); ok {
		d.app.module = m
		if m == moduleTrace {
			d.enterTracer()
		}
	}
	d.app.inspector = opts.inspector
	d.app.api.detailsOpen = opts.inspector && d.app.module == moduleAPI
	d.startSize = opts.size
	d.painter = newNativePainterWithQuality(d.dpi, d.app.theme, fontRenderingQuality(d.app.settings.FontRendering))
	dumpFontResolutions()
	defer func() {
		d.cancelExport()
		if done := d.exportUI.done; done != nil {
			<-done
		}
	}()
	defer func() { d.painter.release() }()
	defer d.releaseEditBrush()
	defer d.releaseSSHPreferenceFont()
	defer d.windowBuffer.release()
	defer d.popupBuffer.release()
	nativeUI = d
	defer func() { nativeUI = nil }()
	if err := d.create(); err != nil {
		if d.hwnd != 0 {
			wapi.DestroyWindow(d.hwnd)
		}
		return err
	}
	if opts.forceDPI <= 0 {
		d.syncWindowDPI()
	}
	if !opts.verificationMode() && !allowMultiple && d.workspaceInstance == 1 && d.workspaceDir != "" {
		if err := d.startWorkspaceActivationListener(d.workspaceDir); err == nil {
			defer d.stopWorkspaceActivationListener()
		}
	}
	loadUIConfig(d)
	d.loadSQLStores()
	wapi.ShowWindow(d.hwnd, xcc.SW_SHOW)
	if d.workspaceRecoveryNotice {
		d.setToast("已自动恢复上次中断的工作区导入")
		d.workspaceRecoveryNotice = false
	}
	d.home.ready = !opts.verificationMode()
	if d.app.module == moduleHome {
		d.enterHome()
	}
	defer d.home.mon.Close()
	if opts.apiTab >= 0 {
		d.app.api.tab = opts.apiTab
	}
	if opts.apiRespTab >= 0 {
		d.app.api.respTab = opts.apiRespTab
	}
	d.activateSession(d.app.active)
	if d.workspaceInstance > 1 && d.app.toast == "" {
		d.setToast(fmt.Sprintf("正在使用独立工作区 %d。数据分别保存，可在设置中查看目录。", d.workspaceInstance))
	}
	wapi.UpdateWindow(d.hwnd)
	d.debugLayout()
	if opts.paintProbe {
		ok := d.runPaintProbe()
		wapi.DestroyWindow(d.hwnd)
		if !ok {
			return fmt.Errorf("重绘回归探针未通过")
		}
		return nil
	}
	if opts.keyboardProbe {
		ok := d.runKeyboardProbe()
		wapi.DestroyWindow(d.hwnd)
		if !ok {
			return fmt.Errorf("无障碍回归探针未通过")
		}
		return nil
	}
	if opts.open == "conn" {
		d.postToUI(d.openConnDialog)
	}
	if opts.open == "settings" && !smoke {
		d.postToUI(d.openSettings)
	}
	if smoke {
		if err := d.verifyControls(); err != nil {
			wapi.DestroyWindow(d.hwnd)
			return err
		}
		d.selectTabForSmoke()
		if d.app.module == moduleSQL {
			if err := d.verifySQLControls(); err != nil {
				wapi.DestroyWindow(d.hwnd)
				return err
			}
		}
		d.startProbe()
	}

	var packet struct {
		msg     wapi.MSG
		padding uint32
	}
	for {
		switch wapi.GetMessage(&packet.msg, 0, 0, 0) {
		case -1:
			return fmt.Errorf("读取 Win32 窗口消息失败")
		case 0:
			if smoke {
				if !d.smokePassed {
					return fmt.Errorf("界面线程投递测试未完成")
				}
				fmt.Println("PASS Win32 GDI: workbench visible, SQL editors highlighted, 3000 UI callbacks completed")
			}
			return nil
		default:
			wapi.TranslateMessage(&packet.msg)
			wapi.DispatchMessage(&packet.msg)
		}
	}
}

func loadAppIcons(instance uintptr) (big, small uintptr) {
	if instance == 0 {
		return 0, 0
	}
	const (
		imageIcon     = 1
		lrDefaultSize = 0x0040
		lrShared      = 0x8000
		iconResource  = 1 // 整型 RT_GROUP_ICON 资源 ID
	)
	flags := wapi.LR_(lrDefaultSize | lrShared)
	bigW, bigH := wapi.GetSystemMetrics(wapi.SM_CXICON), wapi.GetSystemMetrics(wapi.SM_CYICON)
	if bigW <= 0 || bigH <= 0 {
		bigW, bigH = 32, 32
	}
	smallW, smallH := wapi.GetSystemMetrics(wapi.SM_CXSMICON), wapi.GetSystemMetrics(wapi.SM_CYSMICON)
	if smallW <= 0 || smallH <= 0 {
		smallW, smallH = 16, 16
	}
	// 先从可执行文件以数据文件方式打开资源，再以 LR_SHARED 解码大/小图标；
	// 某些 Windows 版本对 GetModuleHandleW("") 的 Go PE 资源节查找返回 ERROR_INVALID_PARAMETER，
	// 按文件句柄打开可稳定命中 RT_GROUP_ICON(1)。
	resInst := loadIconResourceModule(instance)
	if resInst != 0 {
		big = wapi.LoadImageW(resInst, iconResource, wapi.IMAGE_(imageIcon), bigW, bigH, flags)
		small = wapi.LoadImageW(resInst, iconResource, wapi.IMAGE_(imageIcon), smallW, smallH, flags)
	}
	if big == 0 {
		big = wapi.LoadImageW(instance, iconResource, wapi.IMAGE_(imageIcon), bigW, bigH, flags)
		small = wapi.LoadImageW(instance, iconResource, wapi.IMAGE_(imageIcon), smallW, smallH, flags)
	}
	// go test 不一定链接 .syso；资源缺失时静默返回 0，不影响单测与窗口创建。
	return big, small
}

var (
	iconResModuleOnce   sync.Once
	iconResModuleHandle uintptr
)

// loadIconResourceModule opens the executable image as a data file so resource
// lookups work independently of how the loader maps the main module. The
// result is cached for the process lifetime so repeated loadAppIcons calls do
// not keep bumping the module reference count; LR_SHARED icon handles depend
// on the mapping staying alive.
func loadIconResourceModule(hInstance uintptr) uintptr {
	if hInstance == 0 {
		return 0
	}
	iconResModuleOnce.Do(func() {
		var buf [windows.MAX_PATH + 1]uint16
		n, err := windows.GetModuleFileName(windows.Handle(hInstance), &buf[0], uint32(len(buf)))
		if err != nil || n == 0 || uint32(n) >= uint32(len(buf)) {
			return
		}
		proc, err := windows.LoadLibraryEx(windows.UTF16ToString(buf[:n]), 0, windows.LOAD_LIBRARY_AS_DATAFILE)
		if err != nil || proc == 0 {
			return
		}
		iconResModuleHandle = uintptr(proc)
	})
	return iconResModuleHandle
}

func (d *nativeWindow) create() error {
	d.instance = wapi.GetModuleHandleW("")
	bigIcon, smallIcon := loadAppIcons(d.instance)
	className, _ := windows.UTF16PtrFromString(nativeClass)
	cursor, _, _ := procLoadCursorW.Call(0, wapi.IDC_ARROW)
	class := wapi.WNDCLASSEX{
		CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
		Style:         wapi.CS_DBLCLKS,
		HbrBackground: 0, // 自绘窗口禁止系统背景刷预涂
		LpfnWndProc:   syscall.NewCallback(nativeWindowProc),
		HInstance:     d.instance,
		HIcon:         bigIcon,
		HCursor:       cursor,
		LpszClassName: uintptr(unsafe.Pointer(className)),
		HIconSm:       smallIcon,
	}
	classAtom := wapi.RegisterClassEx(&class)
	runtime.KeepAlive(className)
	if classAtom == 0 {
		return fmt.Errorf("注册 Win32 主窗口失败")
	}
	area := monitorInfo(wapi.GetForegroundWindow()).RcWork
	bounds := d.initialWindowRect(area)
	d.hwnd = wapi.CreateWindowEx(xcc.WS_EX_APPWINDOW, nativeClass, d.workbenchWindowTitle(), workbenchWindowStyle(),
		bounds.Left, bounds.Top, bounds.Right-bounds.Left, bounds.Bottom-bounds.Top, 0, 0, d.instance, 0)
	if d.hwnd == 0 {
		return fmt.Errorf("创建 Win32 主窗口失败")
	}
	// 补发 WM_SETICON，确保 Win7/Win10/Win11 任务栏与 Alt+Tab 缩略图立即显示高清图标。
	if bigIcon != 0 {
		procSendMessageW.Call(d.hwnd, uintptr(wapi.WM_SETICON), wapi.ICON_BIG, bigIcon)
	}
	if smallIcon != 0 {
		procSendMessageW.Call(d.hwnd, uintptr(wapi.WM_SETICON), wapi.ICON_SMALL, smallIcon)
	}
	d.reclaim.enabled = true
	applyDWMDecoration(d.hwnd)
	enableWindowDropFiles(d.hwnd)
	d.updateWindowShadow()
	// 预先为当前激活会话创建唯一的物理 Scintilla 视图。
	if s := d.app.currentSession(); s != nil {
		if err := d.ensurePane(s); err != nil {
			return err
		}
	}
	d.active = wapi.GetForegroundWindow() == d.hwnd
	d.ready = true
	// 真实工作台启用悬浮查找条子窗（测试夹具不启用，避免额外的窗口/GDI 资源）。
	d.findOverlayOn = true
	d.relayout()
	return nil
}

func (d *nativeWindow) initialWindowRect(area wapi.RECT) wapi.RECT {
	p := d.px
	areaWidth, areaHeight := area.Right-area.Left, area.Bottom-area.Top
	// Preserve the physical size cap used on high-DPI and remote desktops.
	maxWidth := max(1, min(1700, areaWidth-p(16)))
	maxHeight := max(1, min(1000, areaHeight-p(40)))
	width, height := p(1280), p(800)
	if logicalWidth, logicalHeight, ok := parseSize(d.startSize); ok {
		width, height = p(logicalWidth), p(logicalHeight)
	}
	width, height = min(width, maxWidth), min(height, maxHeight)
	return box(area.Left+(areaWidth-width)/2, area.Top+(areaHeight-height)/2, width, height)
}

// workbenchWindowStyle 返回主窗样式；必须包含 WS_CLIPCHILDREN，保证自绘
// 不会覆盖 Scintilla 原生子窗（防闪烁与正确裁剪的前提）。D21 回归用例校验。
func workbenchWindowStyle() xcc.WS_ {
	return xcc.WS_POPUP | xcc.WS_THICKFRAME | xcc.WS_SYSMENU |
		xcc.WS_MINIMIZEBOX | xcc.WS_MAXIMIZEBOX | xcc.WS_CLIPCHILDREN | xcc.WS_CLIPSIBLINGS
}

// syncWindowDPI corrects the painter DPI against the actual monitor hosting
// the created window when -forcedpi was not requested.
func (d *nativeWindow) syncWindowDPI() {
	if d == nil || d.hwnd == 0 {
		return
	}
	d.onDpiChanged(uintptr(windowDPI(d.hwnd)), 0)
}

// Copy the message-owned RECT before any synchronous window callbacks.
func (d *nativeWindow) onDpiChanged(wParam, lParam uintptr) {
	var target wapi.RECT
	if r := messagePointer[wapi.RECT](lParam); r != nil {
		target = *r
	}
	raw := int32(uint16(wParam))
	if raw == 0 {
		raw = windowDPI(d.hwnd)
	}
	d.baseDPI = max(96, raw)
	scale := 100
	if d.app != nil && d.app.settings.UIScale > 0 {
		scale = d.app.settings.UIScale
	}
	old := d.dpi
	d.updateViewDPI(max(96, (d.baseDPI*int32(scale)+50)/100))
	if d.hwnd != 0 && target.Right > target.Left && target.Bottom > target.Top {
		d.applyingDPI = true
		wapi.MoveWindow(d.hwnd, target.Left, target.Top, target.Right-target.Left, target.Bottom-target.Top, false)
		d.applyingDPI = false
	}
	d.relayout()
	d.syncOwnedGeometry(old)
	if d.hwnd != 0 {
		procRedrawWindow.Call(d.hwnd, 0, 0, popupRdwInvalidate|popupRdwUpdateNow|popupRdwAllChildren)
	}
}

// Preserve the logical keyboard target while discarding stale pixel coordinates.
// Minimize and restore may both arrive before the next paint.
func (d *nativeWindow) resetGeometryHits() {
	if d.keyboardFocus && d.focusAfterPaint.kind == "" {
		if hit, ok := d.hits.focusRect(d.focusIndex); ok {
			d.focusAfterPaint = hit.action
		}
	}
	d.hits.reset()
}

func (d *nativeWindow) updateViewDPI(next int32) {
	d.hideTooltipPopup()
	d.windowHover.active = false
	d.resetGeometryHits()
	if next == d.dpi {
		return
	}
	d.dpi, gDPI = next, next
	if d.painter.text != 0 {
		d.painter.rebuildFonts(next)
		d.refreshFlatEditFonts()
	}
	d.releaseSSHPreferenceFont()
	for pane := range d.sqlEditorPanes {
		pane.ApplyTheme(d.app.theme.dark, next)
		d.applyPaneAccent(pane)
	}
	if ed := d.sftpEditor; ed != nil && ed.pane != nil {
		ed.refreshScale()
	}
}

func (d *nativeWindow) configureEditorPreferences(pane *editor.Pane) {
	if pane != nil {
		p := d.preferences()
		face := pickAvailable([]string{p.EditorFont, "Consolas", "Courier New"})
		pane.SetPreferences(face, p.EditorSize, p.EditorAutoIndent, p.EditorWrap, d.dpi)
		d.syncScintillaScrollbars(pane.Hwnd())
	}
}

// ensurePane 把唯一物理 Scintilla 视图切到会话 s 的文档。
// 只有首次创建 d.sqlPane 时才配置字体、主题和滚动条，之后仅在 doc 间切换。
func (d *nativeWindow) ensurePane(s *session) error {
	if s == nil {
		return fmt.Errorf("空会话")
	}
	if d.sqlPane == nil {
		if d.editorLib == nil {
			return fmt.Errorf("编辑器未加载")
		}
		pane, err := d.editorLib.NewPane(d.hwnd, "", d.dpi, d.app.settings.EditorDirectWrite, d.shortcut)
		if err != nil {
			return err
		}
		pane.SurfaceColors = func() (uint32, uint32) {
			t := d.activeTheme()
			return t.WorkspaceSurface, t.EditorGutter
		}
		applyScintillaTheme(pane.Hwnd(), d.app.theme.dark)
		pane.ApplyTheme(d.app.theme.dark, d.dpi)
		d.applyEditorSettingsToPane(pane, d.app.settings)
		d.configureEditorPreferences(pane)
		d.applyPaneAccent(pane)
		pane.OnTabExpand = func() bool {
			cur := d.app.currentSession()
			if cur == nil {
				return false
			}
			return d.tryExpandSnippet(pane, cur)
		}
		pane.OnCompletion(func(event editor.CompletionEvent, label string) {
			cur := d.app.currentSession()
			if cur == nil {
				return
			}
			d.onSQLCompletionInput(cur, pane, event, label)
		})
		pane.SetContextMenuHandler(func(x, y int32, inSelection bool) {
			d.showEditorContextMenu(pane, x, y, inSelection)
		})
		pane.SetNativeDismiss(d.closeContextMenu)
		d.ensureSlimScrollbars(pane)
		d.sqlPane = pane
		d.sqlScratchDoc = pane.CreateDocument()
		// 首开物理编辑器会改变常驻内存；一次性的延时重绘绕过状态栏 1 秒
		// 采样节流，不引入常驻 ticker。
		time.AfterFunc(1200*time.Millisecond, func() {
			d.postToUI(func() {
				if !d.closed {
					d.invalidate()
				}
			})
		})
	}
	pane := d.sqlPane
	if s.docPtr == 0 {
		doc := pane.CreateDocument()
		if doc == 0 {
			return fmt.Errorf("创建 Scintilla 文档失败")
		}
		pane.SetDocPointer(doc)
		if err := pane.AttachSQLLexer(); err != nil {
			pane.SetDocPointer(d.sqlScratchDoc)
			pane.ReleaseDocument(doc)
			return err
		}
		pane.SetReadOnly(false)
		pane.SetText(s.text)
		pane.EmptyUndoBuffer()
		s.docPtr = doc
		s.docSynced = true
		s.docTextHash = sessionTextHash(s.text)
	} else {
		pane.SetDocPointer(s.docPtr)
		if !s.docSynced || sessionTextHash(s.text) != s.docTextHash {
			pane.SetReadOnly(false)
			pane.SetText(s.text)
			s.docTextHash = sessionTextHash(s.text)
			s.docSynced = true
		}
	}
	pane.SetReadOnly(s.definitionReadOnly)
	clear(d.panes)
	d.panes[s.id] = pane
	return nil
}

func (d *nativeWindow) releasePane(id int) {
	var target *session
	for _, s := range d.app.sessions {
		if s != nil && s.id == id {
			target = s
			break
		}
	}
	if d.sqlPane != nil && target != nil && target.docPtr != 0 {
		doc := target.docPtr
		if d.sqlPane.DocPointer() == doc {
			d.sqlPane.SetDocPointer(d.sqlScratchDoc)
		}
		d.sqlPane.ReleaseDocument(doc)
		target.docPtr = 0
		target.docSynced = false
		target.docTextHash = [32]byte{}
	}
	if pane, ok := d.panes[id]; ok {
		view, job := d.sqlCompletion.view, d.sqlCompletion.parse
		if (view != nil && view.pane == pane) || (job != nil && job.view.pane == pane) {
			d.dismissSQLCompletion()
		}
		delete(d.panes, id)
	}
}

// destroySQLPane 在最后一个 SQL 标签关闭或退出时销毁唯一物理视图，
// 一并释放三条自绘滚动条（Pane.Destroy 会销毁 vBar/hBar/cornerBar）。
func (d *nativeWindow) destroySQLPane() {
	pane := d.sqlPane
	if pane == nil {
		clear(d.panes)
		return
	}
	view, job := d.sqlCompletion.view, d.sqlCompletion.parse
	if (view != nil && view.pane == pane) || (job != nil && job.view.pane == pane) {
		d.dismissSQLCompletion()
	}
	if d.sqlScratchDoc != 0 {
		pane.ReleaseDocument(d.sqlScratchDoc)
		d.sqlScratchDoc = 0
	}
	if d.slimBySci != nil {
		delete(d.slimBySci, pane.Hwnd())
	}
	d.sqlPane = nil
	pane.Destroy()
	clear(d.panes)
}

// activateSession 切换到指定会话，显示其面板。
func (d *nativeWindow) activateSession(index int) {
	d.finishGridCellInput(true)
	if index < 0 || index >= len(d.app.sessions) {
		return
	}
	// 离开设计页前提交正在编辑的单元格，避免输入丢失。
	if d.ctEdit.hwnd != 0 && d.app.sessions[index] != d.app.currentSession() {
		d.ctCommitEdit(true)
	}
	// 切换标签时请求下一次重绘把该标签完整滚入视口。
	d.tabRevealPending = true
	if index != d.app.active {
		d.endExplorerScrollDrag(true)
		d.endGridDrag()
		d.endGridSelection(true)
		d.closeContextMenu()
	}
	d.dismissSQLCompletion()
	d.cancelInputComposition()
	d.finishSQLFind()
	d.saveSessionView()
	d.focusAfterPaint = action{}
	d.connPicker = connPickerState{}
	// 即使点击的是当前标签，也保证它完整可见（单次事件，不参与重绘循环）。
	d.ensureTabVisible(index)
	if index != d.app.active {
		d.sqlHistory = sqlHistoryState{}
	}
	d.app.active = index
	s := d.app.sessions[index]
	if d.historyStore != nil && d.emptyExplorer != nil {
		s.explorer.hist = d.emptyExplorer.explorer.hist
	}
	// 标签切换/新建后，左下角状态栏立即跟随新标签的执行上下文。
	d.refreshConnectionStatusBar()
	if d.hwnd == 0 || d.app.module != moduleSQL {
		return
	}

	if s.ct != nil {
		// 设计页没有 Scintilla 面板：隐藏唯一物理面板并重绘即可。
		if d.sqlPane != nil {
			d.sqlPane.Hide()
		}
		d.relayout()
		d.invalidate()
		return
	}
	if err := d.ensurePane(s); err != nil {
		d.setToast("编辑器初始化失败：" + err.Error())
		d.invalidate()
		return
	}
	if s.viewSaved {
		d.restoreSessionView(s)
	}
	d.relayout()
	// relayout owns visibility, including collapsed table editors.
	d.ensureTabVisible(index)
	d.syncEditorHeaderFromTab(d.app.currentSession())
	if d.keyboardFocus || d.sqlPane == nil || !wapi.IsWindowVisible(d.sqlPane.Hwnd()) {
		wapi.SetFocus(d.hwnd)
	} else {
		d.sqlPane.Focus()
	}
	d.invalidate()
}

func (d *nativeWindow) layoutNow(rect wapi.RECT) layout {
	d.layout = d.computeLayout(rect)
	return d.layout
}

func (d *nativeWindow) relayout() {
	// 几何变化前先把活动输入落盘并隐藏，确保 EDIT 不压盖表头/滚动条。
	d.finishGridCellInput(true)
	var rect wapi.RECT
	if !wapi.GetClientRect(d.hwnd, &rect) {
		return
	}
	l := d.layoutNow(rect)
	if d.app.ssh.sftpPathHwnd != 0 {
		d.syncSSHSFTPPathEdit(!d.explorerCollapsed && !d.app.ssh.downloadsOpen && !d.app.api.authModal)
	}
	if d.app.module == moduleSQL && d.ctActive() {
		// 设计页占用编辑器区域：隐藏所有 Scintilla 面板，避免盖住自绘内容。
		for _, pane := range d.panes {
			pane.Hide()
		}
		d.syncFindBarWindow(l)
		d.invalidate()
		return
	}
	if d.app.module == moduleSQL {
		pane, ok := d.panes[d.sessionID()]
		if et := d.activeEditTable(); et != nil && et.binding.SQLCollapsed {
			// 折叠 SQL：隐藏 Scintilla 子窗，结果网格独占剩余空间。
			if ok {
				pane.Hide()
			}
		} else if ok && l.editor.Bottom > l.editor.Top && l.editor.Right > l.editor.Left {
			inner := intersectRect(d.editorPaneInner(l), rect)
			if inner.Bottom-inner.Top > d.px(10) && inner.Right-inner.Left > d.px(10) {
				pane.Show()
				d.resizeEditorWithBars(pane, inner)
			} else {
				pane.Hide()
			}
		} else if ok {
			pane.Hide()
		}
	} else {
		for _, pane := range d.panes {
			pane.Hide()
		}
	}
	// 悬浮查找条子窗与布局同步（不参与 editor 布局，仅覆盖其右上角）。
	if d.app.module == moduleSQL {
		d.syncFindBarWindow(l)
	} else {
		d.destroyFindBarWindow()
	}
	d.syncSSHActivePTY()
	d.invalidate()
}

func (d *nativeWindow) sessionID() int {
	if s := d.app.currentSession(); s != nil {
		return s.id
	}
	return -1
}

func (d *nativeWindow) invalidate() {
	d.invalidateCount++
	if d.hwnd != 0 {
		invalidate(d.hwnd)
	}
	// 悬浮查找条是兄弟子窗，主窗 WS_CLIPCHILDREN 不会连带重绘它，必须同步失效。
	if d.find.open && d.findBarHwnd != 0 {
		invalidate(d.findBarHwnd)
	}
}

func (d *nativeWindow) shortcut(sc editor.Shortcut) bool {
	switch sc {
	case editor.TestShortcut, editor.RunQuery:
		d.runCurrent()
	case editor.NextTab:
		d.cycleTab(1)
	case editor.PreviousTab:
		d.cycleTab(-1)
	case editor.FormatQuery:
		d.formatCurrentSQL()
	case editor.ToggleComment:
		d.toggleCurrentSQLComments()
	case editor.CycleCase:
		d.cycleCurrentSQLCase()
	case editor.HistorySearch:
		d.openHistorySearch()
	case editor.Find:
		d.sqlFindOpen()
	case editor.Escape:
		if !d.find.open && !d.connPicker.open {
			return false
		}
		return d.onKeyDown(vkEscape)
	default:
		return false
	}
	return true
}

func (d *nativeWindow) cycleTab(delta int) {
	if len(d.app.sessions) == 0 {
		return
	}
	next := (d.app.active + delta + len(d.app.sessions)) % len(d.app.sessions)
	d.activateSession(next)
}

func (d *nativeWindow) selectTabForSmoke() {
	if len(d.app.sessions) > 1 {
		d.activateSession(1)
	}
	d.activateSession(0)
}

func (d *nativeWindow) verifyControls() error {
	if d.sqlPane == nil || d.panes[d.sessionID()] != d.sqlPane {
		return fmt.Errorf("没有当前激活 SQL 会话的编辑面板")
	}
	if d.app.module != moduleSQL {
		// 非 SQL 模块不会切换到 SQL 文档；SQL 面板保持在外层隐藏即可。
		return nil
	}
	orig := d.app.active
	for i, s := range d.app.sessions {
		if s == nil {
			continue
		}
		d.activateSession(i)
		if s.docPtr == 0 {
			return fmt.Errorf("会话 %d 没有文档指针", s.id)
		}
		pane, ok := d.panes[s.id]
		if !ok || pane == nil {
			return fmt.Errorf("会话 %d 没有编辑面板", s.id)
		}
		if !pane.HasSQLHighlight() {
			return fmt.Errorf("会话 %s 的 SQL 关键字未高亮", s.name)
		}
	}
	if orig >= 0 && orig < len(d.app.sessions) {
		d.activateSession(orig)
	}
	return nil
}

// verifySQLControls exercises the assembled window and real Scintilla selection.
func (d *nativeWindow) verifySQLControls() error {
	// v6：连接选择为悬浮弹窗，不再挤占编辑器布局。
	d.dispatch(act("conn-open", "", 0))
	if r := d.toolbarRects[0]; r.Bottom <= r.Top || r.Bottom > d.layout.editor.Top {
		return fmt.Errorf("连接选择触发框未出现在编辑器上方")
	}
	if !d.toolPopup.open {
		return fmt.Errorf("连接选择弹窗未打开")
	}
	d.closeToolPopup()

	pane := d.panes[d.sessionID()]
	d.shortcut(editor.Find)
	wapi.UpdateWindow(d.hwnd)
	if r, ok := d.hits.focusRect(d.focusIndex); !ok || r.action.kind != "sql-find-input" {
		return fmt.Errorf("查找条未取得输入焦点")
	}
	d.find.query = ""
	d.applyTextToFocus("SELECT")
	start, end := pane.Selection()
	text := pane.GetText()
	if start < 0 || end > len(text) || start >= end || !strings.EqualFold(text[start:end], "SELECT") {
		return fmt.Errorf("Scintilla 查找选区未定位到 SELECT")
	}
	d.onKeyDown(vkEscape)
	start, end = pane.Selection()
	if d.find.open || start != end {
		return fmt.Errorf("关闭查找后仍残留查找选区")
	}
	pane.SetSelection(0, 3)
	d.shortcut(editor.Find)
	d.shortcut(editor.Find)
	d.onKeyDown(vkEscape)
	if start, end = pane.Selection(); start != 0 || end != 3 {
		return fmt.Errorf("关闭查找后未恢复原始选区")
	}
	pane.SetSelection(0, 0)
	return d.verifySQLCompletion(pane)
}

func (d *nativeWindow) verifySQLCompletion(pane *editor.Pane) error {
	text := pane.GetText()
	top := pane.FirstVisibleLine()
	defer func() {
		d.dismissSQLCompletion()
		pane.SetText(text)
		pane.SetSelection(0, 0)
		pane.SetFirstVisibleLine(top)
	}()
	pane.SetText("")
	for _, ch := range "sel" {
		wapi.SendMessageW(pane.Hwnd(), wmChar, uintptr(ch), 1)
	}
	d.drainPending()
	if !d.completionPopup.open {
		return fmt.Errorf("输入 sel 后未显示 SQL 补全列表")
	}
	wapi.SendMessageW(pane.Hwnd(), wmKeyDown, vkReturn, 1)
	wapi.SendMessageW(pane.Hwnd(), wmChar, vkReturn, 1)
	d.drainPending()
	if pane.GetText() != "SELECT" || d.completionPopup.open {
		return fmt.Errorf("SQL 补全未接受 SELECT 或残留列表")
	}
	fmt.Println("PASS SQL completion: typed sel, displayed list, accepted SELECT")
	return nil
}

// startProbe 保留旧的自检投递路径（3000 次 UI 回调）。由 F5 在 smoke 模式下也可触发。
func (d *nativeWindow) startProbe() {
	if !d.started.IsZero() {
		return
	}
	d.started = time.Now()
	d.probe = probeResult{}
	d.setStatus("正在自检 UI 投递…")
	hwnd := d.hwnd
	go func() {
		var delivered int
		for i := 0; i < postCount; i++ {
			if wapi.SendMessageW(hwnd, wmProbe, 0, 0) != 1 {
				break
			}
			delivered++
		}
		wapi.SendMessageW(hwnd, wmProbeDone, uintptr(delivered), 0)
	}()
}

func (d *nativeWindow) setStatus(text string) {
	d.app.statusMsg = text
	d.invalidate()
}

// debugLayout 在设置 OPS_DEBUG_LAYOUT=1 时把关键布局尺寸打印到 stdout。
func (d *nativeWindow) debugLayout() {
	if os.Getenv("OPS_DEBUG_LAYOUT") == "" {
		return
	}
	var rect wapi.RECT
	wapi.GetClientRect(d.hwnd, &rect)
	l := d.layout
	fmt.Printf("DPI=%d client=%dx%d logicalW=%d compact=%v\n", d.dpi, rect.Right, rect.Bottom, d.unpx(rect.Right), l.compact)
	fmt.Printf("topBar=%v session=%v target=%v toolbar=%v editor=%v results=%v\n",
		l.topBar, l.sessionBar, l.targetBar, l.toolbar, l.editor, l.results)
	fmt.Printf("module=%v apitab=%d apiresptab=%d apiTabOpt=%d\n", d.app.module, d.app.api.tab, d.app.api.respTab, d.app.api.tab)
}

// setToast 显示短暂提示。
func (d *nativeWindow) setToast(msg string) {
	d.app.setToast(msg)
	d.armToastTimer(d.app.toastTTL)
	d.invalidate()
}

func (d *nativeWindow) armToastTimer(ttl time.Duration) {
	if d.toastTimer != nil {
		d.toastTimer.Stop()
	}
	d.toastHWND = d.hwnd
	d.toastTimer = time.AfterFunc(ttl+40*time.Millisecond, func() {
		d.postToUI(func() {
			if d.hwnd != d.toastHWND || d.hwnd == 0 || !wapi.IsWindow(d.hwnd) {
				return
			}
			if d.app.toastHover {
				return
			}
			if !d.app.toastVisible(time.Now()) {
				d.app.clearToast()
				d.invalidate()
			}
		})
	})
}

func (d *nativeWindow) clearToast() {
	if d.toastTimer != nil {
		d.toastTimer.Stop()
		d.toastTimer = nil
	}
	d.app.clearToast()
	d.invalidate()
}

func (d *nativeWindow) px(value int32) int32 {
	return (value*d.dpi + 48) / 96
}

// parseSize 解析 "WxH" 逻辑尺寸。
func parseSize(s string) (int32, int32, bool) {
	var w, h int32
	if _, err := fmt.Sscanf(s, "%dx%d", &w, &h); err != nil {
		return 0, 0, false
	}
	if w <= 0 || h <= 0 {
		return 0, 0, false
	}
	return w, h, true
}

func systemDPI() int32 {
	dc, _, _ := procGetDC.Call(0)
	if dc == 0 {
		return 96
	}
	defer procReleaseDC.Call(0, dc)
	dpi, _, _ := getDeviceCaps.Call(dc, 88)
	if dpi == 0 {
		return 96
	}
	return int32(dpi)
}

func bridgeStatus(count int, elapsed time.Duration) string {
	return fmt.Sprintf("F5 自检完成  ·  %d/%d 次 UI 投递  ·  %s", count, postCount, elapsed.Round(time.Millisecond))
}

// closesContextMenuOnMessage 判断主窗口消息是否代表一次外部输入/布局变化，
// 需要先销毁已打开的右键菜单。WM_PARENTNOTIFY 覆盖 Scintilla 之外的原生子控件。
func closesContextMenuOnMessage(message uint32, wParam uintptr) bool {
	switch message {
	case 0x001C: // WM_ACTIVATEAPP
		return wParam == 0
	case 0x0210: // WM_PARENTNOTIFY
		switch uint16(wParam) {
		case 0x0201, 0x0204, 0x0207:
			return true
		}
		return false
	case 0x00A1, 0x00A4, // WM_NCLBUTTONDOWN / WM_NCRBUTTONDOWN
		wapi.WM_MOVE, wapi.WM_SIZE, wapi.WM_SETFOCUS,
		0x0204, 0x0207, // WM_RBUTTONDOWN / WM_MBUTTONDOWN
		wapi.WM_MOUSEWHEEL:
		return true
	}
	return false
}

func nativeWindowProc(hwnd uintptr, message uint32, wParam, lParam uintptr) uintptr {
	d := nativeUI
	if message == wmNCCalcSize || message == wmNCPaint {
		// 无边框窗口：客户区即窗口矩形；最大化时 outerInset=0，客户区右缘
		// 与窗口/工作区右缘重合，窗控的 clientW-1 就是屏幕最右像素。
		return 0
	}
	if message == wmNCActivate {
		if d != nil && d.hwnd == hwnd {
			d.setActive(wParam != 0)
		}
		return 1
	}
	if d != nil && d.popup != 0 && d.popup == hwnd {
		return d.popupProc(hwnd, message, wParam, lParam)
	}
	if d != nil && message == wmGetMinMaxInfo && (d.hwnd == 0 || d.hwnd == hwnd) {
		d.setWindowLimits(hwnd, messagePointer[minMaxInfo](lParam))
		return 0
	}
	if d == nil || d.hwnd != hwnd || !d.ready {
		return wapi.DefWindowProc(hwnd, message, wParam, lParam)
	}
	if closesContextMenuOnMessage(message, wParam) {
		d.closeContextMenu()
	}
	switch message {
	case 0x0133: // WM_CTLCOLOREDIT
		if brush := d.sidebarFilterEditBrush(wParam, lParam); brush != 0 {
			return brush
		}
	case 0x0111: // WM_COMMAND
		if uint16(wParam>>16) == 0x0300 && lParam != 0 && lParam == d.app.ssh.sftpPathHwnd {
			if s := d.app.ssh.activeSession(); s != nil && s.sftpPathEditing && s.sftpFiltering {
				s.sftpFilter = nativeEditText(lParam)
				s.sftpScroll = 0
				s.clearSFTPSelection()
				d.invalidate()
			}
		}
		if uint16(wParam>>16) == 0x0300 && lParam != 0 &&
			(lParam == d.sidebarFilter.sshHwnd || lParam == d.sidebarFilter.apiHwnd || lParam == d.sidebarFilter.assetHwnd || lParam == d.sidebarFilter.target.hwnd || lParam == d.sidebarFilter.quick.hwnd || lParam == d.sidebarFilter.auditTarget.hwnd || lParam == d.sidebarFilter.auditSearch.hwnd) {
			if lParam == d.sidebarFilter.auditTarget.hwnd {
				d.applySidebarFilter(auditTargetEdit, nativeEditText(lParam))
			} else if lParam == d.sidebarFilter.auditSearch.hwnd {
				d.applySidebarFilter(auditSearchEdit, nativeEditText(lParam))
			} else if lParam == d.sidebarFilter.target.hwnd {
				d.applySidebarFilter(traceTargetEdit, nativeEditText(lParam))
			} else if lParam == d.sidebarFilter.quick.hwnd {
				d.applySidebarFilter(traceQuickEdit, nativeEditText(lParam))
			} else if lParam == d.sidebarFilter.assetHwnd {
				d.applySidebarFilter(sidebarFilterAssets, nativeEditText(lParam))
			} else if lParam == d.sidebarFilter.sshHwnd {
				d.applySidebarFilter(sidebarFilterSSH, nativeEditText(lParam))
			}
			procInvalidateRect.Call(lParam, 0, 1) // EN_CHANGE also arrives on IME and programmatic edits.
			return 0
		}
	case wmGetObject:
		if result := d.returnUIARoot(hwnd, wParam, lParam); result != 0 {
			return result
		}
	case wapi.WM_PAINT:
		d.armSSHCursorBlink()
		d.paintWindow(hwnd, false)
		d.refreshUIA()
		return 0
	case 0x0113: // WM_TIMER
		if wParam == objectSearchTimerID {
			d.tickObjectSearchCaret()
			return 0
		}
	case wapi.WM_ACTIVATE:
		active := uint16(wParam) != 0 // WA_INACTIVE
		d.setActive(active)
		if active {
			d.updateWindowShadow()
		}
	case 0x001C: // WM_ACTIVATEAPP
		if wParam != 0 {
			d.bringActiveModalToFront()
		}
		return 0
	case 0x0112: // WM_SYSCOMMAND
		if wParam&0xFFF0 == 0xF120 { // SC_RESTORE
			// Let the system restore first; then bring any owned modal/backdrop
			// back to the visible work area on the next UI turn.
			d.postToUI(func() { d.bringActiveModalToFront() })
		}
	case 0x007E: // WM_DISPLAYCHANGE
		d.recoverAfterDisplayChange()
	case wmDWMCompositionChanged:
		d.updateWindowShadow()
	case wapi.WM_MOVE:
		if !d.home.minimized {
			d.syncOwnedGeometry(d.dpi)
		}
		d.hideTooltipPopup()
		d.windowHover.active = false
		d.refreshUIA()
	case wapi.WM_SETFOCUS:
		if d.app.module == moduleSSH {
			d.invalidate()
		}
		if r := d.objectSearch.field; r != (wapi.RECT{}) {
			invalidateRegion(hwnd, &r)
		}
		d.refreshUIA()
	case wapi.WM_KILLFOCUS:
		d.hideTooltipPopup()
		if d.sshCursorTimer != nil {
			d.stopSSHCursorBlink()
			d.invalidate()
		}
		d.destroyObjectSearchCaret()
		invalidateRegion(d.hwnd, &d.objectSearch.field)
		// 打开右键菜单会让主窗短暂失去焦点：这里不能关闭菜单（否则一闪而过），
		// 菜单由点击外部、Esc、滚动或切换模块关闭。
		d.cancelInputComposition()
		d.refreshUIA()
	case wmImeSetContext, wmImeStartComposition, wmImeComposition, wmImeEndComposition, wmImeChar:
		// D52：IME 组合态处理。未消费时交系统默认。
		if d.handleIME(message, wParam, lParam) {
			return 0
		}
	case wmEraseBackground:
		return 1
	case wmNCHitTest:
		return d.hitTest(hwnd, lParam)
	case wmNCLButtonDblClk:
		if wParam == hitCaption {
			d.toggleMaximized()
			return 0
		}
	case 0x0018: // WM_SHOWWINDOW
		d.home.hidden = wParam == 0
		d.syncHome()
	case wapi.WM_SIZE:
		d.resetGeometryHits()
		d.windowHover.active = false
		d.hideTooltipPopup()
		d.home.minimized = wParam == wapi.SIZE_MINIMIZED
		if d.home.minimized {
			d.scheduleMinimizeReclaim()
		} else {
			d.cancelMinimizeReclaim()
		}
		d.syncHome()
		d.finishGridCellInput(true)
		if wParam != wapi.SIZE_MINIMIZED {
			wasVisible := d.tabActiveVisible()
			maximized := wParam == wapi.SIZE_MAXIMIZED
			if maximized != d.maximized {
				d.maximized = maximized
				d.updateWindowShadow()
			}
			d.relayout()
			d.syncOwnedGeometry(d.dpi)
			if wasVisible {
				d.ensureTabVisible(d.app.active)
			}
		}
		d.refreshUIA()
	case wmDpiChanged:
		d.onDpiChanged(wParam, lParam)
		return 0
	case wapi.WM_GETMINMAXINFO:
		d.setWindowLimits(hwnd, messagePointer[minMaxInfo](lParam))
		return 0
	case 0x004E: // WM_NOTIFY
		d.handleScintillaScrollNotification(unsafe.Pointer(messagePointer[byte](lParam)))
		editor.HandleCompletionNotification(unsafe.Pointer(messagePointer[byte](lParam)))
	case wapi.WM_LBUTTONDOWN:
		d.onMouseDown(lParam)
		return 0
	case wmDropFiles: // WM_DROPFILES：SFTP 面板文件拖拽上传
		d.handleDropFiles(wParam)
		return 0
	case wapi.WM_LBUTTONUP:
		d.onMouseUp(lParam)
		return 0
	case 0x007B: // WM_CONTEXTMENU（键盘右键/部分鼠标路径）
		if d.hwnd != 0 && (d.app.module == moduleSQL || d.app.module == moduleAPI) {
			var client wapi.POINT
			var screen wapi.POINT
			keyboard := lParam == ^uintptr(0)
			if keyboard {
				client = d.contextPointFromFocus()
				screen = client
				wapi.ClientToScreen(d.hwnd, &screen)
			} else {
				screen = unpackPointInt16(lParam)
				client = screen
				procScreenToClient.Call(d.hwnd, uintptr(unsafe.Pointer(&client)))
			}
			if d.routeContextMenuSource(client, screen, keyboard) {
				return 0
			}
		}
	case wapi.WM_RBUTTONUP:
		if d.hwnd != 0 && d.app.module == moduleSQL {
			client := unpackPointInt16(lParam)
			screen := client
			wapi.ClientToScreen(d.hwnd, &screen)
			d.routeContextMenu(client, screen)
			// 结果区右键已在统一路由内消费；return 0 阻断系统继续生成 WM_CONTEXTMENU。
			return 0
		}
		if d.onExplorerMouse(lParam, true) {
			return 0
		}
	case wapi.WM_LBUTTONDBLCLK:
		if d.app.module == moduleTrace && d.tracerTargetDoubleClick(msgX(lParam), msgY(lParam)) {
			d.explorerDoubleClick = true
			return 0
		}
		if d.app.module == moduleAssets {
			if h, ok := d.hits.at(msgX(lParam), msgY(lParam)); ok && h.action.kind == "asset-select" {
				d.explorerDoubleClick = true
				d.assetsOpen(h.action.a)
				return 0
			}
		}
		if d.app.module == moduleSSH && d.onSFTPDoubleClick(msgX(lParam), msgY(lParam)) {
			// 双击后的抬起不再当作单击分发，避免穿透到切换后的列表行。
			d.explorerDoubleClick = true
			return 0
		}
		if d.app.module == moduleSSH && d.sshTermDoubleClick(msgX(lParam), msgY(lParam)) {
			d.explorerDoubleClick = true
			return 0
		}
		if d.app.module == moduleSSH && d.onSSHHostDoubleClick(msgX(lParam), msgY(lParam)) {
			d.explorerDoubleClick = true
			return 0
		}
		if d.app.module == moduleAPI && d.onAPIDoubleClick(msgX(lParam), msgY(lParam)) {
			return 0
		}
		if d.onExplorerMouse(lParam, false) {
			return 0
		}
		if d.app.module == moduleSQL {
			x, y := msgX(lParam), msgY(lParam)
			if hit, ok := d.hits.at(x, y); ok {
				if hit.action.kind == "col-resize" {
					d.autoFitColumn(hit.action.a)
					return 0
				}
				if hit.action.kind == "cell" {
					if d.startGridCellInput(hit) {
						return 0
					}
					// 双击：基于当前 activeCell 打开只读完整内容浮层。
					if s := d.app.currentSession(); s != nil && s.result != nil {
						order := visibleRowOrder(s.result.active(), s.view)
						if hit.action.n >= 0 && hit.action.n < len(order) {
							d.openCellValue(d.resultCellText(s.result, order[hit.action.n], hit.action.a))
						}
					}
				}
			}
		}
	case 0x0020: // WM_SETCURSOR
		if d != nil && d.hwnd != 0 && d.app.module == moduleAPI && !d.app.api.authModal {
			d.applyCursorAtCursor()
			return 1
		}
		if d != nil && d.hwnd != 0 && d.app.module == moduleSSH && d.app.ssh.hoverURL != "" {
			if cur, _, _ := procLoadCursorW.Call(0, 32649); cur != 0 { // IDC_HAND
				procSetCursor.Call(cur)
			}
			return 1
		}
	case wmCaptureChanged:
		d.app.ssh.selDragging = false
		d.endExplorerScrollDrag(false)
		d.pressedResultAction = action{}
		if d.app.module == moduleAPI && d.explorerDragging {
			d.explorerScrollPressed = true
		}
		d.endTracerDrag(false)
		d.endExplorerResize(false)
		if d.app.api.apiScrollDrag == 1 || d.app.api.apiScrollDrag == 2 {
			d.app.api.apiScrollDrag = 0
			d.invalidate()
		}
		d.captionPressed = ""
		// 失去鼠标捕获：框选手势随捕获一起结束，随后到达的抬起不得再当作点击。
		if d.gridSelecting {
			d.gridReleaseSuppress = true
			d.endGridSelection(false)
		}
		if d.gridDragBar != nil {
			d.gridReleaseSuppress = true
			d.clearGridDrag(false)
			invalidateRegion(hwnd, &d.layout.results)
		}
		// 失去鼠标捕获（如被其他窗口抢占）：结束拖动并恢复。
		d.endSplitDrag()
		return 0
	case 0x001F: // WM_CANCELMODE
		d.endTracerDrag(true)
		d.endExplorerResize(true)
		d.endExplorerScrollDrag(true)
		d.endGridDrag()
	case 0x0204: // WM_RBUTTONDOWN
		d.closeContextMenu()
		if d.auditContext(msgX(lParam), msgY(lParam)) {
			return 0
		}
		if d.openTracerContextMenu(msgX(lParam), msgY(lParam)) {
			return 0
		}
		if d.app.module == moduleAPI && d.openAPIContextMenu(int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))) {
			return 0
		}
		if d.openSSHHostContextMenu(int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))) {
			return 0
		}
		if d.openSFTPContextMenu(int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))) {
			return 0
		}
		if d.onGridCellRightClick(int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))) {
			return 0
		}
		ret, _, _ := defWindowProc.Call(hwnd, uintptr(message), wParam, lParam)
		return ret
	case wapi.WM_MOUSEMOVE:
		const mkLButton = 0x0001
		if d.app.module == moduleSSH && wParam&mkLButton != 0 && (d.app.ssh.selDragging || d.app.ssh.mouseReporting) && d.sshTermMouseDragHandler(msgX(lParam), msgY(lParam), shiftDown()) {
			return 0
		}
		if d.explorerScrollOwner != nil {
			capture, _, _ := getCapture.Call()
			if wParam&mkLButton == 0 || capture != hwnd {
				d.endExplorerScrollDrag(true)
				return 0
			}
		}
		if d.gridDragBar != nil {
			capture, _, _ := getCapture.Call()
			if wParam&mkLButton == 0 || capture != hwnd {
				d.endGridDrag()
				return 0
			}
		}
		d.onMouseMove(lParam)
		return 0
	case wmMouseLeave:
		d.windowHover.leave(hwnd)
		d.clearExplorerTooltip()
		d.hideTooltipPopup()
		if d.app.module == moduleSSH && d.sshTermClearURLHover() {
			d.invalidate()
		}
		if d.captionPressed != "" {
			d.captionPressed = ""
			invalidate(hwnd)
		}
		if s := d.app.currentSession(); s != nil && s.result != nil && s.view.resultTab == 0 {
			changed := false
			for _, b := range []*SlimScrollBarCore{s.view.gridVBar, s.view.gridHBar} {
				if b == nil {
					continue
				}
				before := b.Hover
				b.OnMouseLeave()
				if b.Hover != before {
					changed = true
				}
			}
			if changed {
				invalidateRegion(hwnd, &d.layout.results)
			}
		}
		return 0
	case 0x020E: // WM_MOUSEHWHEEL（触控板/横向滚轮）
		if d.explorerV4 && d.app.module == moduleSQL {
			d.onMouseHWheel(wParam)
		}
		return 0
	case wapi.WM_MOUSEWHEEL:
		if d.app.module == moduleHome && !d.explorerMenu.open {
			pt := unpackPointInt16(lParam)
			procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
			d.scrollHome(pt, int(int16(wParam>>16)))
			return 0
		}
		d.finishGridCellInput(true)
		// 标签栏区域：鼠标滚轮横向滚动 SQL 标签（与浏览器行为一致）。
		if d.app.module == moduleSQL && !d.explorerMenu.open {
			point := unpackPointInt16(lParam)
			if ok, _, _ := procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&point))); ok != 0 {
				if inside(d.layout.sessionBar, point.X, point.Y) && d.tabMaxScroll > 0 {
					delta := int32(int16(wParam >> 16))
					if delta > 0 {
						d.scrollTabs(-1)
					} else if delta < 0 {
						d.scrollTabs(1)
					}
					return 0
				}
			}
		}
		if d.app.module == moduleSQL && d.layout.inspectorOn && !d.explorerMenu.open {
			point := unpackPointInt16(lParam)
			ok, _, _ := procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&point)))
			if ok != 0 && inside(d.layout.inspector, point.X, point.Y) {
				d.scrollInspector(-int32(int16(wParam>>16)) * d.px(96) / 120)
				return 0
			}
		}
		if d.app.module == moduleTrace && d.app.tracer.enabled && !d.explorerMenu.open {
			point := unpackPointInt16(lParam)
			if ok, _, _ := procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&point))); ok != 0 {
				d.scrollTracer(point.X, point.Y, int(int16(wParam>>16)), shiftDown())
				return 0
			}
		}
		d.onMouseWheel(wParam)
		return 0
	case wapi.WM_KEYDOWN:
		if d.onKeyDown(wParam) {
			return 0
		}
	case 0x0302: // WM_PASTE
		if d.pasteToFocus() {
			return 0
		}
	case wapi.WM_CHAR:
		if d.onChar(wParam) {
			return 0
		}
	case wmUserEvent:
		d.drainPending()
		if d.sshOutputDirty {
			d.sshOutputDirty = false
			if d.app.module == moduleSSH {
				wapi.UpdateWindow(hwnd)
			}
		}
		return 0
	case wmProbe:
		if windows.GetCurrentThreadId() == d.thread {
			return 1
		}
		return 0
	case wmProbeDone:
		d.probe = probeResult{delivered: int(wParam), elapsed: time.Since(d.started), complete: true}
		d.started = time.Time{}
		d.setStatus(bridgeStatus(d.probe.delivered, d.probe.elapsed))
		d.smokePassed = wParam == postCount
		if d.smoke || d.closePending {
			wapi.PostMessageW(hwnd, wmClose, 0, 0)
		}
		return 0
	case wmClose:
		d.finishGridCellInput(true)
		hasGridDraft := false
		if d.app != nil {
			for _, s := range d.app.sessions {
				if edit := s.gridEdit; edit != nil {
					if edit.committing {
						d.setToast("正在提交修改，请等待结束")
						return 0
					}
					hasGridDraft = hasGridDraft || len(edit.changes) > 0
				}
			}
		}
		if d.settingsDlg.open {
			d.closeSettings()
			return 0
		}
		if d.netCfg.open {
			d.closeTracerNetConfig()
			return 0
		}
		if d.modal.open {
			d.closeModal()
			return 0
		}
		if d.confirm.open {
			if d.confirm.kind == 2 || d.confirm.kind == 6 {
				// Repeated taskbar Close while the exit confirmation is open:
				// re-center and activate the existing confirm, never create an
				// orphan or swallow the click silently.
				d.bringActiveModalToFront()
				return 0
			}
			d.closeConfirm()
			return 0
		}
		if d.popup != 0 {
			d.closePopup()
			return 0
		}
		if d.snippetConfirm.open {
			d.closeSnippetConfirm()
			return 0
		}
		if d.snippetDlg.open {
			d.closeSnippetDialog()
			return 0
		}
		if d.snippetMgr.open {
			d.closeSnippetManager()
			return 0
		}
		if !d.closeConfirmed && (hasGridDraft || d.anyDirtySessions()) {
			d.ensureMainWindowVisibleForModal()
			d.beginDirtyExit()
			return 0
		}
		if !d.closeConfirmed && !d.smoke && d.app != nil && d.app.settings.CloseConfirm {
			d.ensureMainWindowVisibleForModal()
			d.showConfirm(6, "退出 OpsTool", "确定要退出 OpsTool 吗？", "退出", 0)
			return 0
		}
		if !d.started.IsZero() {
			d.closePending = true
			return 0
		}
	case wapi.WM_DESTROY:
		d.destroyTooltipPopup()
		d.stopWorkspaceActivationListener()
		d.tracerStopAllOnExit()
		d.home.ready = false
		d.home.mon.Stop()
		d.stopSSHCursorBlink()
		// P2-4：窗口销毁前停止全部会话录制并取消 ZMODEM 传输。
		d.sshZmodemCancelAll()
		d.sshStopAllRecordings()
		d.closeSnippetManager()
		d.closeSnippetDialog()
		d.finishGridCellInput(false)
		d.releaseGridInputWindow()
		if d.toastTimer != nil {
			d.toastTimer.Stop()
			d.toastTimer = nil
		}
		d.destroyObjectSearchCaret()
		releaseSDFScratch()
		d.eventMu.Lock()
		d.closed = true
		d.reclaim.stop()
		d.cancelMinimizeReclaim()
		d.pending = nil
		d.wakeupPosted = false
		d.eventMu.Unlock()
		d.closeUIARoot()
		d.ime = imeState{}
		d.cancelWindowWork()
		// 退出时安全取消所有在途全量流式导出并清理 .part。
		for _, sess := range d.app.sessions {
			if sess != nil && sess.streamExport != nil {
				if sess.streamExport.cancel != nil {
					sess.streamExport.cancel()
				}
				sess.streamExport.active = false
				sess.streamExport = nil
			}
		}
		d.releaseAllPanes()
		wapi.PostQuitMessage(0)
		return 0
	}
	return wapi.DefWindowProc(hwnd, message, wParam, lParam)
}

func (d *nativeWindow) releaseAllPanes() {
	if d.toastTimer != nil {
		d.toastTimer.Stop()
		d.toastTimer = nil
	}
	if pane := d.sqlPane; pane != nil {
		for _, s := range d.app.sessions {
			if s == nil || s.docPtr == 0 {
				continue
			}
			if pane.DocPointer() == s.docPtr {
				pane.SetDocPointer(d.sqlScratchDoc)
			}
			pane.ReleaseDocument(s.docPtr)
			s.docPtr, s.docSynced, s.docTextHash = 0, false, [32]byte{}
		}
		d.destroySQLPane()
	} else {
		for _, s := range d.app.sessions {
			if s != nil {
				s.docPtr, s.docSynced, s.docTextHash = 0, false, [32]byte{}
			}
		}
	}
	clear(d.panes)
}

func (d *nativeWindow) postToUI(fn func()) {
	d.eventMu.Lock()
	defer d.eventMu.Unlock()
	if d.closed {
		return
	}
	d.pending = append(d.pending, fn)
	// One wakeup drains the full queue, including bursts of terminal output.
	if d.hwnd != 0 && !d.wakeupPosted {
		d.wakeupPosted = wapi.PostMessageW(d.hwnd, wmUserEvent, 0, 0)
	}
}

func (d *nativeWindow) drainPending() {
	d.eventMu.Lock()
	fns := d.pending
	d.pending = nil
	d.wakeupPosted = false
	d.eventMu.Unlock()
	for _, fn := range fns {
		fn()
	}
}

// Scintilla 与滚动条共用此边界。整条分栏热区归父窗口，子 HWND 不遮挡绘制或截获鼠标。
func (d *nativeWindow) editorPaneInner(l layout) wapi.RECT {
	r := l.editor
	if l.sidebar.Right > l.sidebar.Left {
		hit := d.ideDividerHitRect(l.sidebar.Right, l.sidebar.Top, l.sidebar.Bottom, true)
		r.Left = min(r.Right, max(r.Left, hit.Right))
	}
	return r
}

// scrollTabs 横向滚动标签区（约 160 逻辑像素），边界在绘制时统一钳位。
func (d *nativeWindow) scrollTabs(direction int) {
	// 手动滚动后本帧不再自动回拉激活标签（避免"滚不动"）。
	d.tabRevealPending = false
	step := max(d.px(160), int32(float64(d.tabViewportW)*0.6))
	d.tabScroll += int32(direction) * step
	if d.tabScroll > d.tabMaxScroll {
		d.tabScroll = d.tabMaxScroll
	}
	if d.tabScroll < 0 {
		d.tabScroll = 0
	}
	invalidateRegion(d.hwnd, &d.layout.sessionBar)
}

// ensureTabVisible 把指定标签滚入可视区（仅在明确用户事件后调用一次）。
func (d *nativeWindow) ensureTabVisible(index int) {
	if index < 0 || index >= len(d.app.sessions) || d.tabViewportW <= 0 {
		return
	}
	widths := d.tabWidths
	if len(widths) != len(d.app.sessions) {
		// 缓存失效（如刚新增标签）：按同一测量规则重算。
		dc, _, _ := procGetDC.Call(d.hwnd)
		if dc == 0 {
			return
		}
		widths = make([]int32, len(d.app.sessions))
		for i, sess := range d.app.sessions {
			w := textWidth(dc, d.painter.bodyStrong, sess.name) + d.px(52)
			widths[i] = min(d.px(220), max(d.px(120), w))
		}
		procReleaseDC.Call(d.hwnd, dc)
		d.tabWidths = append(d.tabWidths[:0], widths...)
	}
	var total int32
	for _, w := range widths {
		total += w + d.px(2)
	}
	if len(widths) > 0 {
		total -= d.px(2)
	}
	maxScroll := max(0, total-d.tabViewportW)
	var before int32
	for i := 0; i < index && i < len(widths); i++ {
		before += widths[i] + d.px(2)
	}
	if d.tabScroll > before {
		d.tabScroll = before
	}
	if right := before + widths[index]; right > d.tabScroll+d.tabViewportW {
		d.tabScroll = right - d.tabViewportW
	}
	if d.tabScroll > maxScroll {
		d.tabScroll = maxScroll
	}
	if d.tabScroll < 0 {
		d.tabScroll = 0
	}
	d.tabMaxScroll = maxScroll
	invalidateRegion(d.hwnd, &d.layout.sessionBar)
}

// tabActiveVisible 按最近一次绘制缓存判断激活标签是否完整可见。
func (d *nativeWindow) tabActiveVisible() bool {
	if d.tabViewportW <= 0 || d.app.active < 0 || d.app.active >= len(d.tabWidths) {
		return false
	}
	var before int32
	for i := 0; i < d.app.active; i++ {
		before += d.tabWidths[i] + d.px(2)
	}
	return before >= d.tabScroll && before+d.tabWidths[d.app.active] <= d.tabScroll+d.tabViewportW
}

// tabContext 是「下一次新建查询」使用的连接/库/Schema 上下文。
type tabContext struct {
	ConnID   string
	Database string
	Schema   string
}

// rememberNodeContext 记录左侧选中节点对应的连接/库/Schema，供新建查询绑定。
func (d *nativeWindow) rememberNodeContext(s *session, n *explorerNode) {
	if n == nil {
		return
	}
	connID := d.nodeAssetID(s, n)
	ctx := tabContext{ConnID: connID, Database: n.entry.Database, Schema: n.entry.Schema}
	switch n.entry.Kind {
	case browse.ExplorerDatabase:
		ctx.Database = firstNonEmpty(n.entry.Name, n.label)
		ctx.Schema = ""
	case browse.ExplorerSchema:
		ctx.Database = n.entry.Database
		if ctx.Database == "" && s != nil {
			if pn := s.explorer.nodes[n.parent]; pn != nil {
				ctx.Database = firstNonEmpty(pn.entry.Name, pn.label)
			}
		}
		ctx.Schema = firstNonEmpty(n.entry.Name, n.label)
	}
	if ctx.ConnID == "" && s != nil {
		ctx.ConnID = firstNonEmpty(s.assetID, s.browse)
	}
	if ctx.ConnID == "" {
		return
	}
	// 浏览归浏览：单击对象树只更新共享上下文，绝不改写活动标签的连接/数据库。
	d.explorerSelectedNode = ctx
}

// newQueryTab 按左侧选中上下文新建查询标签（无上下文时退回默认行为）。
func (d *nativeWindow) newQueryTab() {
	// 以对象树当前选中节点为准刷新上下文（防止缓存缺失或过期）。
	if s := d.app.currentSession(); s != nil && s.explorer.selected != "" {
		if n := s.explorer.nodes[s.explorer.selected]; n != nil {
			d.rememberNodeContext(s, n)
		}
	}
	ctx := d.explorerSelectedNode
	if ctx.ConnID == "" {
		if s := d.app.currentSession(); s != nil {
			ctx.ConnID = firstNonEmpty(s.assetID, s.browse)
			if ctx.Database == "" {
				ctx.Database = s.queryDatabase
			}
			if ctx.Schema == "" {
				ctx.Schema = s.ctxSchema
			}
		}
	}
	if ctx.ConnID == "" {
		if s := d.app.currentSession(); s != nil {
			ctx = tabContext{ConnID: s.assetID, Database: s.queryDatabase, Schema: s.ctxSchema}
		}
	}
	if ctx.ConnID == "" {
		d.newSession()
		return
	}
	prev := d.app.currentSession()
	var shared explorerSession
	if prev != nil {
		shared = prev.explorer // 共享节点/展开/健康状态，新建标签不得重置对象浏览器
	}
	d.newExplorerQuery(ctx.ConnID, ctx.Database, d.nextQueryTabTitle(), "")
	if ns := d.app.currentSession(); ns != nil {
		ns.ctxSchema = ctx.Schema
		if prev != nil {
			ns.explorer = shared
		}
		d.syncEditorHeaderFromTab(ns)
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// rememberDatabase 记录连接下的数据库名（供工具栏下拉，不依赖对象树展开状态）。
func (d *nativeWindow) rememberDatabase(asset, name string) {
	if asset == "" || name == "" {
		return
	}
	d.dbCacheMu.Lock()
	if d.dbCache == nil {
		d.dbCache = map[string][]string{}
	}
	exists := false
	for _, v := range d.dbCache[asset] {
		if v == name {
			exists = true
			break
		}
	}
	if !exists {
		d.dbCache[asset] = append(d.dbCache[asset], name)
	}
	delete(d.dbListLoading, asset)
	d.dbCacheMu.Unlock()
	if exists {
		return
	}
	d.refreshDatabasePopup()
}

// ensureDBList 独立异步拉取连接库列表（不依赖左侧树展开）。
func (d *nativeWindow) ensureDBList(assetID string) {
	if assetID == "" || d.live == nil || d.explorerDriver(assetID) == core.DriverOracle {
		return
	}
	d.dbCacheMu.Lock()
	if len(d.dbCache[assetID]) > 0 || d.dbListLoading[assetID] {
		d.dbCacheMu.Unlock()
		return
	}
	if d.dbListLoading == nil {
		d.dbListLoading = map[string]bool{}
	}
	d.dbListLoading[assetID] = true
	d.dbCacheMu.Unlock()
	s := d.app.currentSession()
	if s == nil {
		if d.emptyExplorer == nil {
			d.emptyExplorer = &session{id: -1, explorer: explorerSession{}, view: defaultView()}
		}
		s = d.emptyExplorer
	}
	record, ok := d.live.assets.Get(core.AssetID(assetID))
	if !ok {
		return
	}
	e := s.explorerState()
	rootID := explorerRootID(assetID)
	root := e.nodes[rootID]
	if root == nil {
		root = &explorerNode{id: rootID, asset: assetID, label: record.Name,
			request: browse.ExplorerRequest{Kind: browse.ExplorerDatabase}}
		e.nodes[rootID] = root
	}
	if root.load == "" && len(root.children) == 0 {
		d.loadExplorer(s, root, 0, "")
	}
}

// refreshDatabasePopup 库列表到达后原地刷新已打开的下拉菜单。
func (d *nativeWindow) refreshDatabasePopup() {
	if !d.toolPopup.open || d.toolPopup.kind != "db" {
		return
	}
	items := d.toolPopupItems("db")
	d.toolPopup.items = items
	d.toolPopup.scrollDB(d.toolPopup.firstRow)
	d.toolPopup.focus = -1
	if d.toolPopup.hwnd == 0 {
		return
	}
	_, height := d.toolMenuSize(items, d.toolPopup.rect.Right)
	height = d.databaseMenuHeight(height)
	d.toolPopup.rect = box(0, 0, d.toolPopup.rect.Right, height)
	// 复用当前锚点坐标，禁止移动到 (0,0)。
	var anchor wapi.RECT
	wapi.GetWindowRect(d.toolPopup.hwnd, &anchor)
	procSetWindowPos.Call(d.toolPopup.hwnd, 0, uintptr(anchor.Left), uintptr(anchor.Top),
		uintptr(d.toolPopup.rect.Right), uintptr(height), 0x0010|0x0004)
	applyPopupRegion(d.toolPopup.hwnd, d.toolPopup.rect.Right, height, d.px(8))
	if sh := d.toolPopup.shadow; sh != 0 {
		procDestroyWindow.Call(sh)
	}
	d.toolPopup.shadow = d.showMenuShadow(d.toolPopup.hwnd)
	invalidatePopup(d.toolPopup.hwnd, nil)
}

// syncEditorHeaderFromTab 统一上下文出口：补齐默认库并刷新芯片/工具栏/状态栏。
func (d *nativeWindow) syncEditorHeaderFromTab(s *session) {
	if s == nil {
		return
	}
	if s.queryDatabase == "" {
		if a := d.app.assetFor(s.assetID); a != nil && a.db != "" {
			s.queryDatabase = a.db
		}
	}
	// 标签上下文变化：芯片、工具栏与状态栏一起按同一派生结果刷新。
	d.refreshConnectionStatusBar()
	d.invalidate()
}

// nodeAssetID 解析节点所属连接：自身缺失时沿父链回溯（数据库/Schema 节点常只带父引用）。
func (d *nativeWindow) nodeAssetID(s *session, n *explorerNode) string {
	for cur := n; cur != nil; {
		if cur.asset != "" {
			return cur.asset
		}
		if cur.parent == "" || s == nil {
			break
		}
		cur = s.explorer.nodes[cur.parent]
	}
	return ""
}

// showTabContextMenu SQL 标签栏右键菜单。
func (d *nativeWindow) showTabContextMenu(x, y int32) {
	s := d.app.currentSession()
	if s == nil {
		return
	}
	index := -1
	if hit, ok := d.hits.at(x, y); ok && hit.action.kind == "tab" {
		index = int(hit.action.n)
	}
	if index < 0 || index >= len(d.app.sessions) {
		index = d.app.active
	}
	if index < 0 || index >= len(d.app.sessions) {
		return
	}
	target := d.app.sessions[index]
	others := len(d.app.sessions) > 1
	right := index < len(d.app.sessions)-1
	items := []explorerMenuEntry{
		{label: "关闭", kind: "tab-close", shortcut: "Ctrl+W"},
		{label: "关闭其他", kind: "tab-close-others", disabled: !others},
		{label: "关闭右侧", kind: "tab-close-right", disabled: !right},
		{label: "关闭全部", kind: "tab-close-all"},
		{sep: true},
		{label: "复制脚本名", kind: "tab-copy-name"},
	}
	screen := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(d.hwnd, &screen)
	d.openContextMenu(items, screen.X, screen.Y, func(kind string) {
		switch kind {
		case "tab-close":
			if i := d.sessionIndexByID(target.id); i >= 0 {
				d.closeQuerySession(i, func() bool { return true })
			}
		case "tab-close-others":
			ids := make([]int, 0, len(d.app.sessions)-1)
			for _, sess := range d.app.sessions {
				if sess.id != target.id {
					ids = append(ids, sess.id)
				}
			}
			d.closeQuerySessionsBatch("关闭其他标签", ids)
		case "tab-close-right":
			var ids []int
			found := false
			for _, sess := range d.app.sessions {
				if found {
					ids = append(ids, sess.id)
				}
				if sess.id == target.id {
					found = true
				}
			}
			d.closeQuerySessionsBatch("关闭右侧标签", ids)
		case "tab-close-all":
			ids := make([]int, 0, len(d.app.sessions))
			for _, sess := range d.app.sessions {
				ids = append(ids, sess.id)
			}
			d.closeQuerySessionsBatch("关闭全部标签", ids)
		case "tab-copy-name":
			d.copyText(target.name)
		}
	})
}

func (d *nativeWindow) sessionIndexByID(id int) int {
	for i, s := range d.app.sessions {
		if s.id == id {
			return i
		}
	}
	return -1
}

// runService 返回"非 live"路径的执行服务：测试注入优先，其次本地 mock。
//
// 注意：真实工作台（d.live != nil）**不经过这里**——runCurrent 会先走
// d.submitLiveQuery → d.live.queries（真实 coreexec.Service），本函数只服务
// mock/verification 与单测注入，避免把 live 流量误落回 mock。
func (d *nativeWindow) runService() queryService {
	if d == nil {
		return nil
	}
	if d.querySvc != nil {
		return d.querySvc
	}
	if d.mock != nil {
		return d.mock
	}
	return nil
}
