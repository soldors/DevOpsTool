package main

// modal_windows.go · 自绘 GDI+ 输入/强确认弹窗（含原生 EDIT 输入行）。

import (
	"fmt"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"

	"opstool/internal/core/datatransfer"
)

type modalKind uint8

const (
	modalInput modalKind = iota + 1
	modalStrong
	modalSearch
	modalProgress
	modalWizard
	modalExport
	modalConn
	modalProcDebug
	modalSafeUpdate
	modalScopeFilter
	modalSSHHost
	modalHostKey
	modalSSHSnippet
	modalSSHSnippetVars
	modalTraceHost
	modalTraceIP
	modalTraceFilter
	modalSSHConfigImport
	modalAPIAuth
	modalDeps
	modalRowDetail
	modalHistoryDetail
	modalAPINetwork
	modalWorkspaceImport
	modalSchemaCompare
	modalAPIDiff
	modalAPIEnvBulk
)

// editPasswordMaskChar 是密码框掩码字符：可见圆点 U+25CF（0 表示不掩码）。
// 旧实现把 ES_PASSWORD 样式常量 0x0080 当作「字符」传给 EM_SETPASSWORDCHAR，
// U+0080 是控制字符、当前字体无字形，于是掩码态整框显示空白。
const editPasswordMaskChar = 0x25CF

type modalDialog struct {
	localHint          string
	hwnd               uintptr
	backdrop           uintptr
	edit               uintptr
	snippetEdit        uintptr
	snippetRect        wapi.RECT
	snippetGroupEdit   uintptr
	snippetGroupRect   wapi.RECT
	snippetAutoChecked bool
	snippetAutoRect    wapi.RECT
	snippetVars        *sshSnippetVarsState
	editRect           wapi.RECT
	editFocused        bool
	width, height      int32
	closeRect          wapi.RECT
	feedbackRect       wapi.RECT
	pressed            int
	validateIdent      bool
	open               bool
	kind               modalKind
	title              string
	subtitle           string
	checkLabel         string
	checked            bool
	preview            string
	dangerHint         string
	okLabel            string
	okRect             wapi.RECT
	noRect             wapi.RECT
	checkRect          wapi.RECT
	hover              int
	altLabel           string
	altRect            wapi.RECT
	onAlt              func(value string)
	require            string
	onOK               func(value string, checked bool)
	challengeCancel    func()
	challengeStop      func() bool
	// validateOK：当返回非空字符串时，阻止关闭并内联显示错误（输入框保持聚焦）。
	validateOK               func(value string) string
	inlineErr                string
	brand                    string // 标题栏品牌徽标（如 API），空串表示通用弹窗
	previewFor               func(value string) string
	previewFont              uintptr
	previewFontKey           string
	searchHits               []searchHit
	searchSel                int
	searchBusy               bool
	searchSeq                int
	searchNode               *explorerNode
	searchTimer              *time.Timer
	searchRects              []wapi.RECT
	searchFilters            [3]bool
	searchAll                bool
	searchScroll             int
	searchBar                SlimScrollBarCore
	chipRects                [4]wapi.RECT
	wizardTypeRects          []wapi.RECT
	wizardTargets            []string
	wizardRename             int
	wizardMap                []int
	wizardAppend             bool
	exportNode               *explorerNode
	exportFormat             string
	exportLimit              int
	exportBOM                bool
	exportDelim              rune
	exportCSVNull            bool
	exportDialect            string
	exportBatch              int
	exportDDL                bool
	exportBusy               bool
	exportDone               int
	progressDone             int
	progressSkip             int
	progressErr              string
	onCancel                 func()
	wizardStep               int
	wizardPath               string
	wizardNode               *explorerNode
	wizardHeaders            []string
	wizardPreview            [][]string
	wizardDelim              rune
	wizardEncoding           string
	wizardTotal              int
	wizardErrCount           int
	wizardSheets             []string
	wizardSheet              int
	wizardTypes              []string
	wizardInclude            []bool
	wizardBatch              int
	wizardTx                 bool
	wizardSkip               bool
	wizardClear              bool
	wizardWrite              bool
	wizardPlan               *datatransfer.Plan
	wizardConfirm            *datatransfer.Confirmation
	wizardPhase              datatransfer.ImportPhase
	wizardStaged             int
	wizardCommitted          int
	wizardFailed             int
	wizardUnknown            int
	wizardTerminal           string
	wizardPreviewFingerprint datatransfer.SourceFingerprint
	wizardPreviewSignature   string
	// wizardPreviewTableFingerprint 是用户已确认的目标表结构；空串表示首次预检前尚未展示。
	wizardPreviewTableFingerprint string
	wizardLog                     []string
	wizardBusy                    bool
	wizardLogScroll               int

	// modalConn：连接配置弹窗（托管于 ModalDialogFrame）。
	conn          *connDialogState
	connEdits     []uintptr              // 各输入框原生 EDIT 句柄
	connEditRects []wapi.RECT            // 各输入框在卡片内的本地矩形
	connFieldKeys []string               // 与 connEdits 对应的字段键
	connSegRects  map[string][]wapi.RECT // 分段控件各段命中矩形
	// 分段控件悬停项（group + index，-1 表示未悬停）：用于轻量 hover 反馈。
	connSegHoverGroup string
	connSegHoverIndex int
	connFooterBtns    map[string]wapi.RECT // 测试/取消/保存 按钮
	connBodyRect      wapi.RECT            // 表单体视口（滚动态裁剪区）
	connHeaderH       int32
	connFooterH       int32
	connScroll        SlimScrollBarCore
	connScrollY       int32
	connContentH      int32
	connFocusedKey    string
	connPwVisible     bool
	connEyeRect       wapi.RECT
	connCloseHover    bool
	connEditBrush     uintptr
	connEditBrushDark bool

	// modalSSHHost：新建/编辑 SSH 主机弹窗（复用新建数据库连接底座）。
	sshEdits            []uintptr
	sshEditRects        []wapi.RECT
	sshFieldKeys        []string
	sshFocusedKey       string
	sshPwVisible        bool
	sshEyeRect          wapi.RECT
	sshFooterBtns       map[string]wapi.RECT
	sshBodyRect         wapi.RECT
	sshBodyScroll       int32
	sshFeedbackRect     wapi.RECT // 「测试连接」反馈条区域（与 EDIT 不重叠）
	sshHeaderH          int32
	sshFooterH          int32
	sshGroupEdit        uintptr
	sshGroupPickRect    wapi.RECT
	sshGroupPickerOpen  bool
	sshGroupPickerRect  wapi.RECT
	sshGroupChoices     []wapi.RECT
	sshGroupChoiceNames []string
	sshJumpRect         wapi.RECT
	sshJumpHover        bool

	// modalSSHConfigImport：导入 SSH Config 预览弹窗。
	configEdits      []uintptr
	configFieldKeys  []string
	configEditRects  []wapi.RECT
	configFocusedKey string
	configRows       []wapi.RECT
	configHits       map[string]wapi.RECT

	// modalProcDebug：执行存储过程调试弹窗。
	proc        *procDebugState
	procLayout  *procHitLayout
	bodyVScroll SlimScrollBarCore

	// modalScopeFilter：按库/Schema 作用域筛选对象弹窗。
	scopeFilter *scopeFilterState
	scopeLayout *scopeFilterLayout
	scopeScroll SlimScrollBarCore

	// modalAPIAuth：API 认证设置弹窗（原生 EDIT + 分段控制器）。
	apiAuth *apiAuthModalState

	// modalAPINetwork：API 请求级网络（代理 / TLS 校验）设置弹窗。
	network        *apiNetworkForm
	networkUI      *apiNetworkModalState
	networkScrollY int32

	// modalDeps / modalRowDetail / modalHistoryDetail：SQL 原右侧抽屉迁移的
	// 三个统一详情弹窗。
	depsModal       *depsModalState
	rowDetail       *rowDetailModalState
	historyDetail   *historyDetailModalState
	workspaceImport *workspaceImportModalState
	schemaCompare   *schemaCompareModalState
	apiDiff         *apiDiffModalState
	apiEnvBulk      *apiEnvBulkModalState

	// modalSafeUpdate：安全编辑数据 (UPDATE) 弹窗。
	safeUpdate     *safeUpdateState
	safeLayout     *safeUpdateLayout
	safeBodyScroll SlimScrollBarCore
}

var (
	comctl32           = windows.NewLazySystemDLL("comctl32.dll")
	editSubclass       = comctl32.NewProc("SetWindowSubclass")
	defSubclass        = comctl32.NewProc("DefSubclassProc")
	modalOwners        sync.Map
	modalClass         = "OpsToolModalV27"
	modalBackdropClass = "OpsToolModalBackdropV1"
	modalOnce          sync.Once
	modalOK            bool
	modalBackdropOK    bool

	// 模态关闭时把焦点/前台稳稳交还主窗口所需的 Win32 入口。
	modalSetActiveWnd        = user32.NewProc("SetActiveWindow")
	modalIsWindow            = user32.NewProc("IsWindow")
	gaRoot                   = user32.NewProc("GetAncestor")
	gaRootFlag               = uintptr(2) // GA_ROOT
	modalBringToTop          = user32.NewProc("BringWindowToTop")
	attachThreadInput        = user32.NewProc("AttachThreadInput")
	getCurrentThreadID       = kernel32.NewProc("GetCurrentThreadId")
	getWindowThreadProcessID = user32.NewProc("GetWindowThreadProcessId")
)

var kernel32 = syscall.NewLazyDLL("kernel32.dll")

// modalCloseOrder 记录最近一次 closeModal 的关键步骤顺序，供防复发单测断言。
// 生产路径只追加，不依赖它做任何逻辑判断。
var modalCloseOrder struct {
	mu    sync.Mutex
	steps []string
}

func modalCloseRecord(step string) {
	modalCloseOrder.mu.Lock()
	modalCloseOrder.steps = append(modalCloseOrder.steps, step)
	modalCloseOrder.mu.Unlock()
}

func modalCloseResetOrder() {
	modalCloseOrder.mu.Lock()
	modalCloseOrder.steps = nil
	modalCloseOrder.mu.Unlock()
}

func modalCloseSteps() []string {
	modalCloseOrder.mu.Lock()
	defer modalCloseOrder.mu.Unlock()
	out := make([]string, len(modalCloseOrder.steps))
	copy(out, modalCloseOrder.steps)
	return out
}

// HWND_TOP 与 SetWindowPos 的 flags（不改变大小/位置/激活状态，仅置顶到 Z 序顶部）。
const (
	hwndTop          = uintptr(0)
	swpNoSize        = uintptr(0x0001)
	swpNoMove        = uintptr(0x0002)
	swpNoActivate    = uintptr(0x0010)
	swpNoOwnerZOrder = uintptr(0x0200)
	swpShowWindow    = uintptr(0x0040)
)

// modalBodyPressed 是"Body 按下捕获"的 sentinel 值（区别于 modalButtonAt 的 0..3）。
const modalBodyPressed = 4

// modalBodyUp 把 WM_LBUTTONUP 下发到新版弹窗各自的命中处理器。
func (d *nativeWindow) modalBodyUp(x, y int32) bool {
	if d == nil {
		return false
	}
	switch d.modal.kind {
	case modalConn:
		return d.connModalClick(x, y)
	case modalSSHHost:
		return d.sshHostModalClick(x, y)
	case modalSSHConfigImport:
		return d.sshConfigModalClick(x, y)
	case modalProcDebug:
		return d.procModalClick(x, y)
	case modalSafeUpdate:
		return d.safeModalClick(x, y)
	case modalScopeFilter:
		return d.scopeModalClick(x, y)
	case modalSSHSnippet:
		return d.sshSnippetModalClick(x, y)
	case modalSSHSnippetVars:
		return d.sshSnippetVarsClick(x, y)
	case modalAPIAuth:
		return d.apiAuthModalClick(x, y)
	case modalAPINetwork:
		return d.apiNetworkModalClick(x, y)
	case modalDeps:
		return d.depsModalClick(x, y)
	case modalRowDetail:
		return d.rowDetailModalClick(x, y)
	case modalHistoryDetail:
		return d.historyDetailModalClick(x, y)
	case modalWorkspaceImport:
		return d.workspaceImportClick(x, y)
	case modalSchemaCompare:
		return d.schemaCompareClick(x, y)
	case modalAPIDiff:
		return d.apiDiffModalClick(x, y)
	case modalAPIEnvBulk:
		return d.apiEnvBulkClick(x, y)
	}
	return false
}

func ensureModalClass(instance uintptr) bool {
	modalOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(modalClass)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{CbSize: uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})), Style: 0x0008,
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(modalProc), HInstance: instance,
			LpszClassName: uintptr(unsafe.Pointer(name))}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			modalOK = true
		}
		backdropName, err := windows.UTF16PtrFromString(modalBackdropClass)
		if err == nil {
			bwc := wapi.WNDCLASSEX{CbSize: uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})), Style: 0,
				HbrBackground: 0,
				LpfnWndProc:   syscall.NewCallback(modalBackdropProc), HInstance: instance,
				LpszClassName: uintptr(unsafe.Pointer(backdropName))}
			if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&bwc))); atom != 0 {
				modalBackdropOK = true
			}
		}
	})
	return modalOK
}

// modalForBackdrop 返回当前属于该遮罩层的模态卡片窗口。
// 优先级与弹窗叠放约定一致：片段编辑 → 确认框 → 通用模态 → 追踪网络配置。
func modalForBackdrop(d *nativeWindow, backdrop uintptr) uintptr {
	if d == nil || backdrop == 0 {
		return 0
	}
	if d.snippetDlg.open && d.snippetDlg.backdrop == backdrop && d.snippetDlg.hwnd != 0 {
		return d.snippetDlg.hwnd
	}
	if d.confirm.open && d.confirm.backdrop == backdrop && d.confirm.hwnd != 0 {
		return d.confirm.hwnd
	}
	if d.modal.open && d.modal.backdrop == backdrop && d.modal.hwnd != 0 {
		return d.modal.hwnd
	}
	if d.netCfg.open && d.netCfg.backdrop == backdrop && d.netCfg.hwnd != 0 {
		return d.netCfg.hwnd
	}
	return 0
}

// keepModalAboveBackdrop 在点击遮罩时确保对应卡片仍位于遮罩之上。
// 使用 SWP_NOACTIVATE 不改变当前键盘焦点，也不影响弹窗内正在编辑的输入框。
func keepModalAboveBackdrop(d *nativeWindow, backdrop uintptr) {
	modal := modalForBackdrop(d, backdrop)
	if modal == 0 || backdrop == 0 {
		return
	}
	for w, steps := modal, 0; w != 0 && steps < 64; steps++ {
		next, _, _ := modalGetWindow.Call(w, 2) // GW_HWNDNEXT
		if next == backdrop {
			return
		}
		if next == 0 {
			break
		}
		w = next
	}
	// SetWindowPos(hWnd, hWndInsertAfter, ...) places hWnd after hWndInsertAfter.
	// Put the backdrop immediately after the modal so the modal stays visible.
	procSetWindowPos.Call(backdrop, modal, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate)
}

// modalBackdropProc 只承载遮罩与投影；卡片和原生 EDIT 在独立窗口，文字不受分层影响。
// 遮罩层只拦截点击，不再响应鼠标关闭模态弹窗：表单只能通过取消按钮、右上角 ×
// 或 Esc 关闭，避免误点灰底或在输入框拖选滑出边界松手时丢失未保存内容。
func modalBackdropProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		return 0
	case 0x0021: // WM_MOUSEACTIVATE：点击遮罩不抢走弹窗内 EDIT 的键盘焦点
		keepModalAboveBackdrop(d, hwnd)
		return 3 // MA_NOACTIVATE
	case 0x0201, 0x0202, 0x0204, 0x0205, 0x0207, 0x0208: // 左/右/中键按下与抬起
		keepModalAboveBackdrop(d, hwnd)
		return 0
	case 0x0010: // WM_CLOSE
		if d != nil {
			d.closeModal()
			return 0
		}
	case 0x0002: // WM_DESTROY
		releasePopupBuffer(hwnd)
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func (d *nativeWindow) showModal(kind modalKind, title, subtitle, value, checkLabel string, checked bool, preview, require, okLabel string, onOK func(string, bool)) {
	d.showModalBranded("", kind, title, subtitle, value, checkLabel, checked, preview, require, okLabel, onOK)
}

func (d *nativeWindow) showModalBranded(brand string, kind modalKind, title, subtitle, value, checkLabel string, checked bool, preview, require, okLabel string, onOK func(string, bool)) {
	if d == nil || d.hwnd == 0 || !ensureModalClass(d.instance) {
		return
	}
	d.ensureMainWindowVisibleForModal()
	d.hideSidebarFilterEdits()
	d.closeModal()
	if d.settingsDlg.open {
		d.closeSettings()
	}
	d.clearToast()
	width, height := d.px(500), d.px(400)
	if kind == modalTraceHost || kind == modalTraceIP || kind == modalTraceFilter {
		height = d.px(256)
	}
	if kind == modalStrong {
		width, height = d.px(480), d.px(360)
	}
	if kind == modalSearch {
		width, height = d.px(640), d.px(480)
	}
	if kind == modalProgress {
		width, height = d.px(560), d.px(320)
	}
	if kind == modalWizard {
		width, height = d.px(760), d.px(560)
	}
	if kind == modalExport {
		width, height = d.px(480), d.px(560)
	}
	if brand != "" {
		width, height = d.px(460), d.px(244)
	}
	var client wapi.RECT
	wapi.GetClientRect(d.hwnd, &client)
	var origin wapi.POINT
	wapi.ClientToScreen(d.hwnd, &origin)
	cw, ch := client.Right, client.Bottom
	if cw <= 0 || ch <= 0 {
		return
	}
	cardLocal := box((cw-width)/2, (ch-height)/2, width, height)
	x, y := origin.X+cardLocal.Left, origin.Y+cardLocal.Top
	x, y = clampRectToMonitorWork(d.hwnd, x, y, width, height)
	cardLocal = box(x-origin.X, y-origin.Y, width, height)
	backdrop := wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "",
		0x80000000, origin.X, origin.Y, cw, ch, d.modalOwnerHWND(), 0, d.instance, 0)
	if backdrop != 0 {
		disableWindowTransitions(backdrop)
		modalOwners.Store(backdrop, d)
		// 表单圆角重绘还会读取遮罩，普通弹窗在提交后即可释放。
		keepCorners := kind == modalConn || kind == modalSSHHost || kind == modalSSHConfigImport || kind == modalAPIAuth ||
			kind == modalDeps || kind == modalRowDetail || kind == modalHistoryDetail || kind == modalAPINetwork || kind == modalWorkspaceImport || kind == modalSchemaCompare || kind == modalAPIDiff || kind == modalAPIEnvBulk
		d.submitModalBackdrop(backdrop, cardLocal, cw, ch, origin.X, origin.Y, keepCorners)
	}
	hwnd := wapi.CreateWindowEx(modalWindowExStyle(), modalClass, "", modalWindowStyle(),
		x, y, width, height, d.modalOwnerHWND(), 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			releasePopupBuffer(backdrop)
			modalOwners.Delete(backdrop)
			procDestroyWindow.Call(backdrop)
		}
		return
	}
	disableWindowTransitions(hwnd)
	editY := int32(d.px(108))
	if kind == modalSearch {
		editY = d.px(82)
	}
	if kind == modalWizard {
		editY = d.px(150)
	}
	if kind == modalExport {
		editY = d.px(150)
	}
	editRect := box(d.px(24), editY, width-d.px(48), d.px(30))
	if kind == modalTraceHost || kind == modalTraceIP {
		editRect.Right -= d.px(38)
	}
	// 统一收口：带 UI 字体创建，再按真实字高垂直居中放进外壳。
	edit := d.createFlatEdit(hwnd, editAutoHScroll, flatEditUI)
	if edit != 0 {
		d.layoutFlatSingleLineEdit(edit, editRect, flatEditUI, 0)
		wapi.SendMessageW(edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(value))))
		wapi.SendMessageW(edit, 0x00B1, 0, ^uintptr(0))
	}
	var snippetEdit uintptr
	var snippetRect wapi.RECT
	if kind == modalSSHSnippet {
		snippetRect = box(d.px(24), editRect.Bottom+d.px(32), width-d.px(48), d.px(134))
		snippetEdit = d.createFlatMultilineEdit(hwnd, xcc.WS_VSCROLL, flatEditCode)
		d.layoutFlatMultiLineEdit(snippetEdit, snippetRect)
		wapi.SendMessageW(snippetEdit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(strings.ReplaceAll(preview, "\n", "\r\n")))))
		preview = ""
	}
	d.modal = modalDialog{hwnd: hwnd, backdrop: backdrop, edit: edit, editRect: editRect,
		snippetEdit: snippetEdit, snippetRect: snippetRect,
		width: width, height: height, open: true, kind: kind, title: title, subtitle: subtitle,
		checkLabel: checkLabel, checked: checked, preview: preview, require: require, okLabel: okLabel, onOK: onOK,
		brand: brand, pressed: -1, hover: -1}
	if kind == modalSearch {
		d.modal.okLabel = "打开"
		d.modal.searchFilters = [3]bool{true, true, true}
		d.modal.searchAll = true
	}
	if kind == modalWizard {
		d.modal.wizardTx = true
		d.modal.wizardBatch = 500
		d.modal.wizardInclude = make([]bool, 0)
	}
	modalOwners.Store(hwnd, d)
	applyPopupRegion(hwnd, width, height, d.px(10))
	if snippetEdit != 0 {
		editSubclass.Call(snippetEdit, syscall.NewCallback(modalEditProc), 1, hwnd)
	}
	if edit != 0 {
		editSubclass.Call(edit, syscall.NewCallback(modalEditProc), 1, hwnd)
		showWindowNative.Call(edit, 5)
	}
	procEnableWindow.Call(d.hwnd, 0)
	// 首帧防闪白：先把完整卡片内容画进持久离屏 DIB，再与遮罩同帧原子亮出，
	// 最后同步 RedrawWindow。绝不让窗口先以空白客户区显示。
	preRendered := popupRenderOffscreen(hwnd, width, height, func(memDC uintptr) {
		if memDC != 0 {
			d.paintModal(memDC)
		}
	})
	showModalPairAtomically(hwnd, backdrop, x, y, width, height, preRendered, true)
	if edit != 0 {
		wapi.SetFocus(edit)
	}
	wapi.SetForegroundWindow(hwnd)
}

func mustUTF16(s string) *uint16 { p, _ := windows.UTF16PtrFromString(s); return p }

func modalWindowExStyle() xcc.WS_EX_ { return xcc.WS_EX_(0x02000000 | 0x00000080) } // WS_EX_COMPOSITED|TOOLWINDOW
func modalEditStyle() xcc.WS_        { return xcc.WS_CHILD | editAutoHScroll }

func (d *nativeWindow) closeModal() {
	if d != nil {
		d.closeMenuPopup()
	}
	if d.modal.challengeStop != nil {
		d.modal.challengeStop()
		d.modal.challengeStop = nil
	}
	if d.modal.challengeCancel != nil {
		cancel := d.modal.challengeCancel
		d.modal.challengeCancel = nil
		cancel()
	}
	if d.modal.onCancel != nil {
		cancel := d.modal.onCancel
		d.modal.onCancel = nil
		cancel()
	}
	if d.modal.hwnd != 0 {
		hwnd, backdrop := d.modal.hwnd, d.modal.backdrop
		dropped := uint64(max(0, d.modal.width)) * uint64(max(0, d.modal.height)) * 4
		reclaimModal := d.modal.kind == modalProcDebug || dropped >= 1<<20
		if d.app != nil {
			for _, s := range d.app.ssh.sessions {
				if s != nil {
					s.sftpPathEditing = false
				}
			}
		}
		if d.modal.kind == modalConn {
			d.connDestroyModalEdits()
			d.releaseConnEditBrush()
			d.conn = nil
		}
		if d.modal.kind == modalProcDebug {
			d.procDebugOnClose()
		}
		if d.modal.kind == modalSafeUpdate {
			d.safeDestroyEdits()
			d.modal.safeUpdate = nil
			d.modal.safeLayout = nil
		}
		if d.modal.kind == modalScopeFilter {
			d.modal.scopeFilter = nil
			d.modal.scopeLayout = nil
		}
		if d.modal.kind == modalSSHHost {
			d.sshHostDestroyEdits()
			d.app.ssh.hostForm = sshHostForm{}
		}
		if d.modal.kind == modalSSHConfigImport {
			d.sshConfigDestroyEdits()
			d.app.ssh.configImport = sshConfigImportState{}
		}
		if d.modal.kind == modalAPINetwork {
			d.apiNetworkDestroyEdits()
		}
		if d.modal.kind == modalAPIAuth {
			d.apiAuthDestroyEdits()
			if d.app != nil && d.app.api.authModal {
				// cancelAuthModal 的同一语义：回滚草稿并置 authModal=false。
				d.apiAuthResetDraft()
			}
		}
		if d.modal.kind == modalDeps {
			d.deps.Active = false
			d.modal.depsModal = nil
		}
		if d.modal.kind == modalRowDetail {
			d.rowDetailDestroyEdit()
			d.modal.rowDetail = nil
		}
		if d.modal.kind == modalHistoryDetail {
			d.modal.historyDetail = nil
		}
		if d.modal.kind == modalWorkspaceImport {
			d.modal.workspaceImport = nil
		}
		if d.modal.kind == modalSchemaCompare {
			if d.modal.schemaCompare != nil && d.modal.schemaCompare.cancel != nil {
				d.modal.schemaCompare.cancel()
			}
			d.schemaCompareDestroyEdits()
			d.modal.schemaCompare = nil
		}
		if d.modal.kind == modalAPIDiff {
			d.modal.apiDiff = nil
		}
		if d.modal.kind == modalAPIEnvBulk {
			d.modal.apiEnvBulk = nil
		}
		if d.modal.previewFont != 0 {
			procDeleteObject.Call(d.modal.previewFont)
		}
		var restoreSSHFocus *sshSession
		if d.modal.kind == modalSSHSnippet || d.modal.kind == modalSSHSnippetVars {
			if d.modal.kind == modalSSHSnippetVars && d.modal.snippetVars != nil {
				restoreSSHFocus = d.sshSessionByID(d.modal.snippetVars.sessionID)
			} else if d.app != nil {
				restoreSSHFocus = d.app.ssh.activeSession()
			}
		}
		d.modal = modalDialog{}
		// Win32 模态窗销毁铁律（顺序不可换）：
		//   ① EnableWindow(main, TRUE)
		//   ② SetActiveWindow + SetForegroundWindow + SetWindowPos(HWND_TOP,
		//      SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)
		//   ③ 最后才隐藏并销毁 dialogHWND，再隐藏并销毁 backdropHWND
		// 反序或在前两步之前 Hide/Destroy，会让前台交给下一个候选窗口
		// （浏览器/资源管理器），表现为关闭弹窗后主窗"沉底"。
		if d.hwnd != 0 {
			modalCloseRecord("enable-main")
			procEnableWindow.Call(d.hwnd, 1)
			modalCloseRecord("activate-main")
			d.restoreMainWindowBeforeDestroy()
			modalCloseRecord("raise-main")
		}
		// 先把卡片与遮罩同一批隐藏，避免销毁 hwnd（含多个 EDIT 子窗）耗时期间
		// 遮罩层单独留在屏幕上形成空卡片/灰底残影。
		hideModalPairAtomically(hwnd, backdrop)
		if hwnd != 0 {
			modalCloseRecord("destroy-dialog")
			modalOwners.Delete(hwnd)
			procDestroyWindow.Call(hwnd)
			releasePopupBuffer(hwnd)
		}
		if backdrop != 0 {
			modalCloseRecord("destroy-backdrop")
			modalOwners.Delete(backdrop)
			procDestroyWindow.Call(backdrop)
			releasePopupBuffer(backdrop)
		}
		if reclaimModal {
			d.memoryDropped(dropped, true)
		}
		// 子窗销毁后必须再次把前台牢牢钉回主窗。被销毁的 dialog 往往正是
		// 当时的 foreground window，Windows 会把前台交给 Z 序下一个候选
		// （其它程序）——这一次"销毁后再断言"才是彻底止血的关键。
		if d.hwnd != 0 {
			modalCloseRecord("restore-focus")
			d.restoreFocus()
			if restoreSSHFocus != nil && restoreSSHFocus.status == sshConnected {
				d.sshTermFocusViewport(restoreSSHFocus)
			}
			d.reassertMainWindowAfterDestroy()
		}
		modalCloseRecord("done")
	}
}

func (d *nativeWindow) modalValue() string {
	if d.modal.edit == 0 {
		return ""
	}
	n := int(wapi.SendMessageW(d.modal.edit, 0x000E, 0, 0))
	if n <= 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	wapi.SendMessageW(d.modal.edit, 0x000D, uintptr(n+1), uintptr(unsafe.Pointer(&buf[0])))
	return windows.UTF16ToString(buf)
}

func (d *nativeWindow) modalSQLPreviewFont() uintptr {
	m := &d.modal
	face, _ := ResolveEditorPreviewFont(d.app.settings)
	key := fmt.Sprintf("%s|%d|%d", face, d.app.settings.EditorFontSize, d.dpi)
	if m.previewFont != 0 && m.previewFontKey == key {
		return m.previewFont
	}
	if m.previewFont != 0 {
		procDeleteObject.Call(m.previewFont)
		m.previewFont = 0
	}
	m.previewFont = makeFaceFont(face, int32(d.app.settings.EditorFontSize), 400, d.dpi)
	m.previewFontKey = key
	if m.previewFont == 0 {
		return d.painter.tableMono
	}
	return m.previewFont
}

// SQL 和 SSH 表单保留矩形 HWND，避免合成器把窗口裁剪区外的四角显示为黑色。
// 在卡片上屏前及每次重绘时，复用主窗缓冲和遮罩的同一位置还原圆角背景。
func (d *nativeWindow) paintFormCorners(dc uintptr, radius int32) {
	m := &d.modal
	v, ok := popupBuffers.Load(m.backdrop)
	if !ok || !sdfBlendAvailable() {
		return
	}
	bg := v.(*popupBuffer)
	left, top := (bg.w-m.width)/2, (bg.h-m.height)/2
	packed := bg.cornerCard != (wapi.RECT{})
	if packed {
		left, top = bg.cornerCard.Left, bg.cornerCard.Top
	}
	size := uintptr(radius)
	for iy, y := range []int32{0, m.height - radius} {
		for ix, x := range []int32{0, m.width - radius} {
			sx, sy := left+x, top+y
			tx, ty := sx, sy
			if packed {
				tx, ty = int32(ix)*radius, int32(iy)*radius
			}
			if tx < 0 || ty < 0 || tx+radius > bg.w || ty+radius > bg.h {
				continue
			}
			b := &d.windowBuffer
			if b.dc != 0 && sx+radius <= b.width && sy+radius <= b.height {
				procBitBlt.Call(dc, uintptr(x), uintptr(y), size, size, b.dc, uintptr(sx), uintptr(sy), sourceCopy)
			}
			blendIconDIB.Call(dc, uintptr(x), uintptr(y), size, size, bg.mem, uintptr(tx), uintptr(ty), size, size, iconBlendMode)
		}
	}
}

func (d *nativeWindow) paintModal(dc uintptr) {
	m := &d.modal
	if !m.open {
		return
	}
	p, pal, px := d.painter, d.ws(), d.px
	c := d.painter.col()
	r := box(0, 0, m.width, m.height)
	p.fillRect(dc, r, c.CardSurface)
	radius := px(RadiusModal)
	if m.kind == modalConn || m.kind == modalSSHHost || m.kind == modalSSHConfigImport || m.kind == modalAPIAuth ||
		m.kind == modalDeps || m.kind == modalRowDetail || m.kind == modalHistoryDetail || m.kind == modalAPINetwork || m.kind == modalWorkspaceImport || m.kind == modalSchemaCompare || m.kind == modalAPIDiff || m.kind == modalAPIEnvBulk {
		d.paintFormCorners(dc, radius)
	}
	aaFillRoundRect(dc, p, r, radius, c.CardSurface)
	aaStrokeRoundRect(dc, p, r, radius, c.CardBorder, 1)
	if d.app != nil && d.app.theme.dark {
		p.hLine(dc, r.Left+radius, r.Top+1, max(0, r.Right-r.Left-2*radius), c.CardTopHighlight)
	}

	// 统一 28×28 关闭按钮。
	m.closeRect = box(r.Right-px(38), px(14), px(28), px(28))
	if m.hover == 3 {
		aaFillRoundRect(dc, p, m.closeRect, px(7), blendColor(pal.Surface, pal.Text, 0.08))
	}
	xr := box(m.closeRect.Left+px(9), m.closeRect.Top+px(9), px(10), px(10))
	closeInk := pal.Text3
	if m.hover == 3 {
		closeInk = pal.Text
	}
	aaLine(dc, xr.Left, xr.Top, xr.Right, xr.Bottom, closeInk, 1.3)
	aaLine(dc, xr.Right, xr.Top, xr.Left, xr.Bottom, closeInk, 1.3)

	switch m.kind {
	case modalSSHSnippet:
		d.paintSSHSnippetModal(dc, r)
		return
	case modalSSHSnippetVars:
		d.paintSSHSnippetVarsModal(dc, r)
		return
	case modalSearch:
		d.paintSearch(dc, r, p, pal, px)
		d.paintFlatEdit(dc, m.editRect, pal)
		return
	case modalWizard:
		d.paintWizard(dc, r, p, pal, px)
		return
	case modalExport:
		d.paintExportDialog(dc, r, p, pal, px)
		return
	case modalConn:
		d.paintConnModal(dc, r)
		return
	case modalSSHHost:
		d.paintSSHHostModal(dc, r)
		return
	case modalSSHConfigImport:
		d.paintSSHConfigImportModal(dc, r)
		return
	case modalProcDebug:
		d.paintProcDebug(dc, r)
		return
	case modalSafeUpdate:
		d.paintSafeUpdate(dc, r)
		return
	case modalScopeFilter:
		d.paintScopeFilter(dc, r)
		return
	case modalAPIAuth:
		d.paintAPIAuthModal(dc, r)
		return
	case modalAPINetwork:
		d.paintAPINetworkModal(dc, r)
		return
	case modalDeps:
		d.paintDepsModal(dc, r)
		return
	case modalRowDetail:
		d.paintRowDetailModal(dc, r)
		return
	case modalHistoryDetail:
		d.paintHistoryDetailModal(dc, r)
		return
	case modalWorkspaceImport:
		d.paintWorkspaceImportModal(dc, r)
		return
	case modalSchemaCompare:
		d.paintSchemaCompareModal(dc, r)
		return
	case modalAPIDiff:
		d.paintAPIDiffModal(dc, r)
		return
	case modalAPIEnvBulk:
		d.paintAPIEnvBulkModal(dc, r)
		return
	}

	if m.brand != "" {
		c := p.col()
		mark, ink := m.brand, c.Accent
		if m.brand == "API" {
			mark, ink = assetBrand(asset{kind: moduleAPI}, c)
		}
		badge := box(px(24), px(16), px(BadgeSize), px(BadgeSize))
		d.paintModalBrandBadge(dc, badge, mark, ink, c, px)
		p.textLeft(dc, box(badge.Right+px(10), px(14), max(0, r.Right-badge.Right-px(10)-px(64)), px(30)), p.panelTitle, pal.Text, m.title)
		drawCrispHLine(p, dc, px(24), px(52), r.Right-px(24), c.SoftBorder)
		if m.subtitle != "" {
			p.textLeft(dc, box(px(24), px(62), max(1, r.Right-px(48)), px(18)), p.status, pal.Text2, m.subtitle)
		}
	} else {
		p.textLeft(dc, box(px(24), px(16), r.Right-px(64), px(24)), p.panelTitle, pal.Text, m.title)
		// 环境胶囊：subtitle 可为 “1 · IcsHis6 / dbo · SQL Server”。
		pillW := min(r.Right-px(72), textWidth(dc, p.status, m.subtitle)+px(20))
		pill := box(px(24), px(46), pillW, px(24))
		aaFillRoundRect(dc, p, pill, px(12), pal.Surface2)
		aaStrokeRoundRect(dc, p, pill, px(12), pal.Border, 1)
		p.textLeft(dc, box(pill.Left+px(10), pill.Top, pill.Right-pill.Left-px(20), pill.Bottom-pill.Top), p.status, pal.Text2, m.subtitle)
	}

	d.paintFlatEdit(dc, m.editRect, pal)
	fieldLabel := "对象名称"
	if m.brand != "" {
		fieldLabel = "集合名称"
	} else if m.kind == modalTraceHost || m.kind == modalTraceIP {
		fieldLabel = m.title
		d.paintTraceLocalButton(dc)
	} else if m.kind == modalTraceFilter {
		fieldLabel = m.title
	}
	if m.kind == modalSSHSnippet {
		fieldLabel = "片段名称"
		d.paintFlatEdit(dc, m.snippetRect, pal)
		p.textLeft(dc, box(px(24), m.snippetRect.Top-px(20), r.Right-px(48), px(18)), p.status, pal.Text2, "Shell 命令")
	}
	p.textLeft(dc, box(px(24), m.editRect.Top-px(20), r.Right-px(48), px(18)), p.status, pal.Text2, fieldLabel)
	nameErr := ""
	if m.validateIdent {
		nameErr = modalIdentError(d.modalValue())
		if nameErr != "" {
			p.textLeft(dc, box(px(24), m.editRect.Bottom+px(4), r.Right-px(48), px(16)), p.status, pal.RedHard, nameErr)
		}
	}
	// 校验失败内联错误（如导入 cURL 空/非法）：红色提示，弹窗保持打开。
	if m.inlineErr != "" && nameErr == "" {
		p.textLeft(dc, box(px(24), m.editRect.Bottom+px(4), r.Right-px(48), px(16)), p.status, pal.RedHard, m.inlineErr)
		nameErr = m.inlineErr
	}
	y := m.editRect.Bottom + px(16)
	if nameErr != "" {
		y += px(16)
	}
	if m.checkLabel != "" {
		m.checkRect = box(px(24), y, r.Right-px(48), px(22))
		boxR := box(px(24), y+px(4), px(14), px(14))
		aaStrokeRoundRect(dc, p, boxR, px(3), pal.BorderStrong, 1)
		if m.checked {
			aaFillRoundRect(dc, p, box(boxR.Left+px(3), boxR.Top+px(3), px(8), px(8)), px(2), pal.Accent)
		}
		p.textLeft(dc, box(px(46), y, r.Right-px(70), px(22)), p.body, pal.Text2, m.checkLabel)
		y += px(34)
	}
	btnY := r.Bottom - px(52)
	drawCrispHLine(p, dc, 0, btnY-px(12), r.Right, pal.Border)
	if m.preview != "" {
		py := min(y, r.Bottom-px(142))
		if m.kind == modalStrong {
			py = min(y+px(20), r.Bottom-px(142))
		}
		previewH := min(px(150), btnY-py-px(16))
		if previewH < px(64) {
			previewH = px(64)
		}
		p.roundRect(dc, box(px(20), py, r.Right-px(40), previewH), px(6), blendColor(pal.Surface, pal.Text3, 0.06))
		heading := "即将执行"
		if m.okLabel == "生成 SQL" {
			heading = "SQL 预览（打开至新标签，不立即执行）"
		}
		p.textLeft(dc, box(px(28), py+px(6), r.Right-px(56), px(18)), p.status, pal.Text3, heading)
		p.textWrapped(dc, box(px(28), py+px(26), r.Right-px(56), previewH-px(30)), d.modalSQLPreviewFont(), pal.Text2, m.preview)
	}
	m.okRect = box(r.Right-px(24)-px(120), btnY, px(120), px(34))
	m.noRect = box(m.okRect.Left-px(10)-px(88), btnY, px(88), px(34))
	if m.altLabel != "" {
		// 次要动作（如「仅生成 SQL」）统一放底栏最左侧，与「测试连接」「复制 SQL」对齐；
		// 右侧只保留 描边「取消」+ 最右实心主按钮。
		m.altRect = box(px(24), btnY, px(120), px(34))
		if m.hover == 2 {
			aaFillRoundRect(dc, p, m.altRect, px(7), pal.Surface2)
		}
		aaStrokeRoundRect(dc, p, m.altRect, px(7), pal.Border, 1)
		p.textCenter(dc, m.altRect, p.bodyStrong, pal.Text2, m.altLabel)
	}
	if m.hover == 0 {
		aaFillRoundRect(dc, p, m.noRect, px(7), pal.Surface2)
	}
	aaStrokeRoundRect(dc, p, m.noRect, px(7), pal.Border, 1)
	p.textCenter(dc, m.noRect, p.bodyStrong, pal.Text2, "取消")
	okColor := pal.Accent
	enabled := true
	if m.kind == modalStrong {
		okColor = pal.RedHard
		enabled = strongNameMatches(d.modalValue(), m.require)
		if !enabled {
			okColor = blendColor(pal.RedHard, pal.Surface, 0.55)
		}
	}
	if m.validateIdent && nameErr != "" {
		enabled = false
	}
	if !enabled {
		okColor = blendColor(pal.Accent, pal.Surface, 0.55)
	}
	if m.hover == 1 && enabled {
		okColor = blendColor(okColor, pal.Surface, 0.12)
	}
	aaFillRoundRect(dc, p, m.okRect, px(7), okColor)
	p.textCenter(dc, m.okRect, p.bodyStrong, themeWhite, m.okLabel)
	if m.kind == modalStrong {
		hint := "请输入对象名称 \"" + m.require + "\" 以确认"
		ink := pal.Text3
		if enabled {
			hint = "名称匹配，可以执行"
			ink = themeSuccessMark
		}
		p.textLeft(dc, box(px(24), m.editRect.Bottom+px(4), r.Right-px(48), px(20)), p.status, ink, hint)
	}
}

// paintModalBrandBadge 绘制统一 24×24 圆角品牌徽标（PG/MS/MY/OR/SSH/API）。
func (d *nativeWindow) paintModalBrandBadge(dc uintptr, r wapi.RECT, mark string, ink uint32, c colorToken, px func(int32) int32) {
	if r.Right <= r.Left || r.Bottom <= r.Top || mark == "" {
		return
	}
	p := d.painter
	aaFillRoundRect(dc, p, r, px(RadiusControl), ink)
	p.textCenter(dc, r, p.badge, c.Panel, mark)
}

func (d *nativeWindow) paintFlatEdit(dc uintptr, r wapi.RECT, pal wsPalette) {
	p, px := d.painter, d.px
	fill := pal.Surface
	if d.app.theme.dark {
		fill = themeSlate900
	}
	aaFillRoundRect(dc, p, r, px(6), fill)
	border, width := pal.BorderStrong, int32(1)
	if d.modal.editFocused {
		// 2px AccentSoft 外聚焦环 + 1.5px Accent 内边框。
		aaStrokeRoundRect(dc, p, box(r.Left-px(2), r.Top-px(2), r.Right-r.Left+px(4), r.Bottom-r.Top+px(4)),
			px(8), pal.AccentSoft, 2)
		border, width = pal.Accent, max(2, px(1))
	}
	aaStrokeRoundRect(dc, p, r, px(6), border, width)
}

func modalIdentError(name string) string {
	n := strings.TrimSpace(name)
	if n == "" {
		return "对象名称不能为空"
	}
	if len([]rune(n)) > 63 {
		return "对象名称过长（最多 63 个字符）"
	}
	for _, r := range n {
		if r == '\n' || r == '\r' || r == '\t' || r == '[' || r == ']' || r == '"' || r == '`' {
			return "对象名称不能包含 [ ] \" ` 或换行"
		}
	}
	return ""
}

func (d *nativeWindow) modalButtonAt(x, y int32) int {
	if inside(d.traceLocalRect(), x, y) {
		return traceLocalButton
	}
	m := &d.modal
	if inside(m.closeRect, x, y) {
		return 3
	}
	if m.kind == modalWizard || m.kind == modalExport || m.kind == modalConn || m.kind == modalProcDebug ||
		m.kind == modalSafeUpdate || m.kind == modalScopeFilter || m.kind == modalSSHConfigImport ||
		m.kind == modalSSHSnippet || m.kind == modalSSHSnippetVars || m.kind == modalAPIAuth || m.kind == modalAPINetwork ||
		m.kind == modalDeps || m.kind == modalRowDetail || m.kind == modalHistoryDetail || m.kind == modalWorkspaceImport || m.kind == modalSchemaCompare || m.kind == modalAPIDiff || m.kind == modalAPIEnvBulk {
		return -1
	}
	if inside(m.okRect, x, y) {
		return 1
	}
	if inside(m.noRect, x, y) {
		return 0
	}
	if m.altLabel != "" && inside(m.altRect, x, y) {
		return 2
	}
	return -1
}

func (d *nativeWindow) modalButtonActivate(button int) {
	switch button {
	case traceLocalButton:
		d.fillTraceLocal()
	case 0:
		d.closeModal()
	case 1:
		d.modalAccept()
	case 2:
		if d.modal.onAlt != nil {
			alt := d.modal.onAlt
			value := d.modalValue()
			d.closeModal()
			alt(value)
		}
	case 3:
		d.closeModal()
	}
}

func modalProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := modalOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0014:
		return 1
	case 0x0133, 0x0138: // WM_CTLCOLOREDIT / WM_CTLCOLORSTATIC
		if d != nil {
			pal := d.ws()
			setTextColor.Call(wParam, colorRef(pal.Text))
			// 原生 EDIT 背景必须与 FlatRoundedEdit 外壳底色一致，否则出现
			// "白底白框"的隐形输入框。
			gdiSetBkColor.Call(wParam, colorRef(d.modalFieldFill()))
			if d.modal.kind == modalConn || d.modal.kind == modalProcDebug || d.modal.kind == modalSafeUpdate || d.modal.kind == modalAPIAuth || d.modal.kind == modalAPINetwork || d.modal.kind == modalRowDetail || d.modal.kind == modalWorkspaceImport || d.modal.kind == modalSchemaCompare ||
				d.modal.kind == modalSSHSnippet || d.modal.kind == modalSSHSnippetVars || d.modal.kind == modalAPIEnvBulk {
				return d.modalFieldBrush()
			}
			return d.modalEditBrush()
		}
	case 0x000F:
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil {
			popupPaintBuffered(hwnd, dc, d.modal.width, d.modal.height, func(mem uintptr) { d.paintModal(mem) })
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmMouseLeave:
		if d != nil && (d.modal.hover == connFeedbackHover || d.modal.hover == 5) {
			d.modal.hover = -1
			invalidatePopup(hwnd, nil)
		}
	case 0x0200:
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			hover := -1
			if d.modal.kind == modalConn && inside(d.modal.feedbackRect, x, y) {
				hover = connFeedbackHover
				trackPopupLeave(hwnd)
			} else if inside(d.traceLocalRect(), x, y) {
				hover = traceLocalButton
			} else if inside(d.modal.closeRect, x, y) {
				hover = 3
			} else if d.modal.kind == modalProgress {
				if inside(d.modal.noRect, x, y) {
					hover = 0
				}
			} else if inside(d.modal.okRect, x, y) {
				hover = 1
			} else if inside(d.modal.noRect, x, y) {
				hover = 0
			} else if d.modal.altLabel != "" && inside(d.modal.altRect, x, y) {
				hover = 2
			}
			if d.modal.kind == modalConn && inside(d.modal.connEyeRect, x, y) {
				hover = 5
			}
			if hover != d.modal.hover {
				d.modal.hover = hover
				invalidatePopup(hwnd, nil)
			}
			if d.modal.kind == modalConn {
				group, index := d.connSegmentAt(x, y)
				if group != d.modal.connSegHoverGroup || index != d.modal.connSegHoverIndex {
					d.modal.connSegHoverGroup, d.modal.connSegHoverIndex = group, index
					invalidatePopup(hwnd, nil)
				}
			}
			if d.modal.kind == modalSSHHost {
				eyeHover := inside(d.modal.sshEyeRect, x, y)
				if eyeHover != (d.modal.hover == 5) {
					if eyeHover {
						d.modal.hover = 5
					} else if d.modal.hover == 5 {
						d.modal.hover = -1
					}
					invalidatePopup(hwnd, nil)
				}
				jumpHover := inside(d.modal.sshJumpRect, x, y)
				if jumpHover != d.modal.sshJumpHover {
					d.modal.sshJumpHover = jumpHover
					invalidatePopup(hwnd, nil)
				}
				group, index := "", -1
				if rects, ok := d.modal.connSegRects["sshAuth"]; ok {
					for i, r := range rects {
						if inside(r, x, y) {
							group, index = "sshAuth", i
						}
					}
				}
				if group == "" {
					if rects, ok := d.modal.connSegRects["sshEnv"]; ok {
						for i, r := range rects {
							if inside(r, x, y) {
								group, index = "sshEnv", i
							}
						}
					}
				}
				if group != d.modal.connSegHoverGroup || index != d.modal.connSegHoverIndex {
					d.modal.connSegHoverGroup, d.modal.connSegHoverIndex = group, index
					invalidatePopup(hwnd, nil)
				}
			}
			if d.modal.kind == modalAPIAuth {
				group, index := "", -1
				for i, rr := range d.modal.connSegRects["apiAuthStyle"] {
					if inside(rr, x, y) {
						group, index = "apiAuthStyle", i
					}
				}
				if group != d.modal.connSegHoverGroup || index != d.modal.connSegHoverIndex {
					d.modal.connSegHoverGroup, d.modal.connSegHoverIndex = group, index
					invalidatePopup(hwnd, nil)
				}
			}
		}
		return 0
	case 0x0020: // WM_SETCURSOR：按命中目标设置光标，避免离开 EDIT 后残留 I-beam
		if d != nil && d.modal.open {
			var pt wapi.POINT
			if ok, _, _ := getCursorPos.Call(uintptr(unsafe.Pointer(&pt))); ok != 0 {
				procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
				procSetCursor.Call(d.modalCursorAt(pt.X, pt.Y))
			}
			return 1
		}
		return 0
	case 0x0201: // WM_LBUTTONDOWN：按钮按下捕获，防止 EDIT 失焦吞掉抬起来
		if d != nil && d.explorerMenu.open {
			// 模态内点击先关闭悬浮菜单，避免悬空残留或点击穿透。
			d.closeMenuPopup()
			return 0
		}
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if b := d.modalButtonAt(x, y); b >= 0 {
				d.modal.pressed = b
				procSetCapture.Call(hwnd)
				return 0
			}
			if d.modal.kind == modalConn || d.modal.kind == modalSSHHost || d.modal.kind == modalSSHConfigImport || d.modal.kind == modalAPIAuth || d.modal.kind == modalAPINetwork ||
				d.modal.kind == modalDeps || d.modal.kind == modalRowDetail || d.modal.kind == modalHistoryDetail || d.modal.kind == modalWorkspaceImport || d.modal.kind == modalSchemaCompare || d.modal.kind == modalAPIDiff || d.modal.kind == modalAPIEnvBulk ||
				d.modal.kind == modalSSHSnippet || d.modal.kind == modalSSHSnippetVars {
				// 连接/SSH 主机弹窗：按下即捕获，抬起在同一位置才提交，避免 EDIT 失焦吞首击。
				d.modal.pressed = 4 // sentinel: body
				procSetCapture.Call(hwnd)
				return 0
			}
			if d.modal.kind == modalProcDebug || d.modal.kind == modalSafeUpdate || d.modal.kind == modalScopeFilter {
				d.modal.pressed = 4
				procSetCapture.Call(hwnd)
				return 0
			}
		}
		return 0
	case 0x0202:
		if d != nil {
			x, y := int32(int16(lParam&0xFFFF)), int32(int16((lParam>>16)&0xFFFF))
			if d.modal.pressed >= 0 {
				pressed := d.modal.pressed
				d.modal.pressed = -1
				procReleaseCapture.Call()
				// sentinel 4 = 新版弹窗 Body 按下捕获：抬起时必须下发到该弹窗
				// 自己的命中处理器，绝不能在这里 return 吞掉点击（这正是
				// "只有右上角 × 能点"的根因）。
				if pressed == modalBodyPressed {
					if d.modalBodyUp(x, y) {
						return 0
					}
					return 0
				}
				if d.modalButtonAt(x, y) == pressed {
					d.modalButtonActivate(pressed)
				}
				return 0
			}
			if inside(d.modal.closeRect, x, y) {
				d.closeModal()
				return 0
			}
			if d.modalBodyUp(x, y) {
				return 0
			}
			if d.modal.kind == modalExport {
				d.handleExportDialogClick(x, y)
				return 0
			}
			if d.modal.kind == modalWizard {
				m := &d.modal
				if m.wizardBusy {
					if inside(m.noRect, x, y) {
						if m.onCancel != nil {
							m.onCancel()
						}
						d.closeModal()
					}
					return 0
				}
				if inside(m.noRect, x, y) {
					d.closeModal()
					return 0
				}
				if inside(m.altRect, x, y) && m.wizardStep > 0 {
					m.wizardStep--
					invalidatePopup(hwnd, nil)
					return 0
				}
				if inside(m.okRect, x, y) {
					if m.wizardStep < 2 {
						m.wizardStep++
					} else {
						d.startWizardImport()
					}
					invalidatePopup(hwnd, nil)
					return 0
				}
				if m.wizardStep == 0 && inside(m.chipRects[0], x, y) {
					d.nextWizardSheet()
					return 0
				}
				if m.wizardStep == 1 {
					if m.wizardRename >= 0 && inside(m.okRect, x, y) {
						if m.wizardRename < len(m.wizardTargets) {
							m.wizardTargets[m.wizardRename] = strings.TrimSpace(d.modalValue())
						}
						m.wizardRename = -1
						invalidatePopup(hwnd, nil)
						return 0
					}
					for i, rect := range m.wizardTypeRects {
						if inside(rect, x, y) && i < len(m.wizardTypes) {
							types := []string{"BIGINT", "DECIMAL(18,4)", "DATE", "DATETIME2", "NVARCHAR(200)", "TEXT"}
							cur := 0
							for k, v := range types {
								if v == m.wizardTypes[i] {
									cur = k
								}
							}
							m.wizardTypes[i] = types[(cur+1)%len(types)]
							invalidatePopup(hwnd, nil)
							return 0
						}
					}
					for i, rect := range m.searchRects {
						if !inside(rect, x, y) {
							continue
						}
						if x < rect.Left+px(18) && i < len(m.wizardInclude) {
							m.wizardInclude[i] = !m.wizardInclude[i]
						} else if m.wizardAppend && i < len(m.wizardMap) {
							next := m.wizardMap[i] + 1
							if next >= len(m.wizardHeaders) {
								next = -1
							}
							m.wizardMap[i] = next
						} else if i < len(m.wizardTargets) {
							m.wizardRename = i
							wapi.SendMessageW(m.edit, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(m.wizardTargets[i]))))
							wapi.SendMessageW(m.edit, 0x00B1, 0, ^uintptr(0))
							d.modal.wizardLog = append(d.modal.wizardLog, "编辑第 "+fmt.Sprint(i+1)+" 列目标名，输入后点击“下一步”保存")
						}
						invalidatePopup(hwnd, nil)
						return 0
					}
				}
				if m.wizardStep == 2 {
					for i, rect := range m.searchRects {
						if inside(rect, x, y) {
							switch i {
							case 0:
								m.wizardTx = !m.wizardTx
							case 1:
								if !m.wizardClear {
									m.wizardClear = true
									m.wizardLog = append(m.wizardLog, "[警示] 已开启导入前清空目标表：请再次点击该开关确认，或关闭后再执行")
								} else if len(m.wizardLog) > 0 && strings.Contains(m.wizardLog[len(m.wizardLog)-1], "再次点击该开关确认") {
									m.wizardLog = append(m.wizardLog, "[确认] 清空目标表已确认")
								} else {
									m.wizardClear = false
								}
							case 2:
								m.wizardWrite = !m.wizardWrite
								if m.wizardWrite {
									m.wizardLog = append(m.wizardLog, "[确认] 已允许本次导入写入目标；普通查询仍保持只读")
								} else {
									m.wizardLog = append(m.wizardLog, "[提示] 已取消写入授权，无法开始导入")
								}
							}
							invalidatePopup(hwnd, nil)
							return 0
						}
					}
					if inside(m.chipRects[0], x, y) {
						switch m.wizardBatch {
						case 500:
							m.wizardBatch = 1000
						case 1000:
							m.wizardBatch = 200
						default:
							m.wizardBatch = 500
						}
						invalidatePopup(hwnd, nil)
						return 0
					}
				}
				return 0
			}
			if d.modal.kind == modalSearch {
				for i, chip := range d.modal.chipRects {
					if chip == (wapi.RECT{}) || !inside(chip, x, y) {
						continue
					}
					if i == 0 {
						d.modal.searchAll = !d.modal.searchAll
						if d.modal.searchAll {
							d.modal.searchFilters = [3]bool{true, true, true}
						}
					} else {
						if d.modal.searchAll {
							d.modal.searchAll = false
							d.modal.searchFilters = [3]bool{}
							d.modal.searchFilters[i-1] = true
						} else {
							d.modal.searchFilters[i-1] = !d.modal.searchFilters[i-1]
							if !d.modal.searchFilters[0] && !d.modal.searchFilters[1] && !d.modal.searchFilters[2] {
								d.modal.searchAll = true
								d.modal.searchFilters = [3]bool{true, true, true}
							}
						}
					}
					d.runGlobalSearch()
					invalidatePopup(hwnd, nil)
					return 0
				}
				for i, rect := range d.modal.searchRects {
					if inside(rect, x, y) {
						if d.modal.searchSel == i {
							d.modalAccept()
						} else {
							d.modal.searchSel = i
							invalidatePopup(hwnd, nil)
						}
						return 0
					}
				}
			}
			if inside(d.modal.checkRect, x, y) && d.modal.checkLabel != "" {
				d.modal.checked = !d.modal.checked
				invalidatePopup(hwnd, nil)
				return 0
			}
			if d.modal.kind == modalProgress {
				if d.modal.onCancel != nil {
					d.modal.onCancel()
				}
				d.closeModal()
				return 0
			}
			if d.modal.hover == 0 {
				d.closeModal()
			} else if d.modal.hover == 1 {
				d.modalAccept()
			} else if d.modal.hover == 2 && d.modal.onAlt != nil {
				alt := d.modal.onAlt
				value := d.modalValue()
				d.closeModal()
				alt(value)
			}
		}
		return 0
	case 0x020A: // WM_MOUSEWHEEL：向导预览/搜索结果滚动
		if d != nil && d.explorerMenu.open {
			d.closeMenuPopup()
		}
		if d != nil && d.modal.open && d.modal.kind == modalProcDebug {
			d.procModalWheel(int32(int16(wParam >> 16)))
			return 0
		}
		if d != nil && d.modal.open {
			delta := int32(int16(uint16(wParam >> 16)))
			switch d.modal.kind {
			case modalSSHHost:
				d.sshHostModalWheel(delta)
				return 0
			case modalDeps:
				d.depsModalWheel(delta)
				return 0
			case modalRowDetail:
				d.rowDetailWheel(delta)
				return 0
			case modalHistoryDetail:
				d.historyDetailWheel(delta)
				return 0
			case modalWorkspaceImport:
				d.workspaceImportWheel(delta)
				return 0
			case modalSchemaCompare:
				d.schemaCompareWheel(delta)
				return 0
			case modalAPIDiff:
				d.apiDiffWheel(delta)
				return 0
			case modalAPINetwork:
				d.apiNetworkModalWheel(delta)
				return 0
			}
		}
		if d != nil && d.modal.open && d.modal.kind == modalSSHConfigImport {
			d.sshConfigModalWheel(int32(int16(uint16(wParam >> 16))))
			return 0
		}
		if d != nil && d.modal.open && d.modal.kind == modalConn {
			if d.modal.connScroll.Visible {
				delta := int32(int16(uint16(wParam >> 16)))
				step := int32(d.px(28))
				if delta > 0 {
					step = -step
				}
				d.modal.connScrollY += step
				d.connRelayoutModalEdits()
				invalidatePopup(hwnd, nil)
			}
			return 0
		}
		if d != nil && d.modal.open && d.modal.kind == modalSearch {
			delta := int32(int16(uint16(wParam >> 16)))
			step := 3
			if delta > 0 {
				step = -3
			}
			d.modal.searchScroll = max(0, d.modal.searchScroll+step)
			invalidatePopup(hwnd, nil)
			return 0
		}
		if d != nil && d.modal.open && d.modal.kind == modalWizard && d.modal.wizardStep == 0 {
			delta := int32(int16(uint16(wParam >> 16)))
			step := -3
			if delta < 0 {
				step = 3
			}
			next := d.modal.wizardLogScroll + step
			if next < 0 {
				next = 0
			}
			if next > max(0, len(d.modal.wizardPreview)-1) {
				next = max(0, len(d.modal.wizardPreview)-1)
			}
			d.modal.wizardLogScroll = next
			invalidatePopup(hwnd, nil)
			return 0
		}
	case 0x0100: // WM_KEYDOWN：无 EDIT 焦点时仍可用 Esc/Enter
		if d != nil {
			if d.modal.kind == modalProcDebug {
				if d.procModalKey(wParam) {
					return 0
				}
				return 0
			}
			if d.modal.kind == modalSafeUpdate {
				if wParam == vkEscape {
					d.closeModal()
				}
				return 0
			}
			if d.modal.kind == modalScopeFilter {
				if d.scopeModalKey(wParam) {
					return 0
				}
				return 0
			}
			if d.modal.kind == modalSSHHost {
				// 弹窗无 EDIT 焦点时：Esc 关闭、Enter 保存、Tab 循环字段。
				switch wParam {
				case vkEscape:
					d.closeModal()
				case vkReturn:
					d.sshHostModalSave()
				case 0x09:
					d.sshHostCycleFocus(shiftDown())
				}
				return 0
			}
			if d.modal.kind == modalSSHConfigImport {
				switch wParam {
				case vkEscape:
					d.closeModal()
				case vkReturn:
					d.sshConfigConfirmImport()
				}
				return 0
			}
			if d.modal.kind == modalAPINetwork {
				switch wParam {
				case vkEscape:
					d.closeModal()
				case vkReturn:
					d.apiNetworkModalSave()
				}
				return 0
			}
			if d.modal.kind == modalAPIAuth {
				switch wParam {
				case vkEscape:
					d.closeModal()
				case vkReturn:
					d.commitAuthDraft()
				case 0x09:
					d.apiAuthCycleFocus(shiftDown())
				}
				return 0
			}
			if d.modal.kind == modalSchemaCompare {
				switch wParam {
				case vkEscape:
					d.closeModal()
				case vkReturn:
					if st := d.modal.schemaCompare; st != nil && !st.running {
						d.schemaCompareStart(st)
					}
				case 0x09:
					d.schemaCompareCycleFocus(shiftDown())
				}
				return 0
			}
			switch wParam {
			case vkEscape:
				d.closeModal()
				return 0
			case vkReturn:
				d.modalAccept()
				return 0
			}
		}
	case 0x0111: // WM_COMMAND：原生 EDIT 的 EN_CHANGE 通知
		if d != nil && d.modal.kind == modalAPIAuth && uint32(wParam>>16) == 0x0300 && lParam != 0 {
			d.apiAuthSyncDraftFromEdits()
			d.invalidateAPIAuthModal()
			return 0
		}
		if d != nil && d.modal.kind == modalSchemaCompare && uint32(wParam>>16) == 0x0300 {
			d.schemaCompareSyncValues()
			invalidatePopup(d.modal.hwnd, nil)
			return 0
		}
		if d != nil && d.modal.kind == modalRowDetail && uint32(wParam>>16) == 0x0300 {
			invalidatePopup(d.modal.hwnd, nil)
			return 0
		}
		if d != nil && d.modal.kind == modalSSHSnippetVars && uint32(wParam>>16) == 0x0300 {
			invalidatePopup(hwnd, nil)
			return 0
		}
		if d != nil && d.modal.kind == modalProcDebug && lParam != 0 && uint32(wParam>>16) == 0x0300 {
			d.procModalEditChanged(lParam)
			return 0
		}
		if d != nil && d.modal.kind == modalScopeFilter {
			if uint32(wParam>>16) == 0x0300 && uint32(wParam&0xFFFF) == scopeFilterEditID {
				d.scopeFilterSyncFromEdit()
			}
			return 0
		}
	case 0x0300: // WM_CHAR
		if d != nil && d.modal.kind == modalScopeFilter {
			if d.scopeModalChar(wParam) {
				return 0
			}
			return 0
		}
	case 0x0010: // WM_CLOSE
		if d != nil {
			d.closeModal()
			return 0
		}
	case 0x0002:
		releasePopupBuffer(hwnd)
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func modalEditProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	if msg == 0x0100 { // WM_KEYDOWN
		if owner, ok := modalOwners.Load(ref); ok {
			if d := owner.(*nativeWindow); d.modal.kind == modalSchemaCompare {
				if wParam == vkTabKey {
					d.schemaCompareCycleFocus(shiftDown())
					return 0
				}
			}
			if d := owner.(*nativeWindow); d.modal.kind == modalSSHSnippet || d.modal.kind == modalSSHSnippetVars {
				if wParam == vkTabKey {
					var fields []uintptr
					if d.modal.kind == modalSSHSnippet {
						fields = []uintptr{d.modal.edit, d.modal.snippetGroupEdit, d.modal.snippetEdit}
					} else if st := d.modal.snippetVars; st != nil {
						fields = st.edits
					}
					cur := -1
					for i, h := range fields {
						if h == hwnd {
							cur = i
							break
						}
					}
					if len(fields) > 0 {
						next := 0
						if cur >= 0 {
							if shiftDown() {
								next = (cur - 1 + len(fields)) % len(fields)
							} else {
								next = (cur + 1) % len(fields)
							}
						}
						if fields[next] != 0 {
							wapi.SetFocus(fields[next])
						}
					}
					return 0
				}
				if d.modal.kind == modalSSHSnippet && wParam == vkReturn && hwnd == d.modal.snippetEdit && !ctrlDown() {
					ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
					return ret
				}
			}
		}
	}
	if msg == 0x0007 || msg == 0x0008 { // WM_SETFOCUS / WM_KILLFOCUS
		if d, ok := modalOwners.Load(ref); ok {
			if nw, _ := d.(*nativeWindow); nw != nil {
				nw.modal.editFocused = msg == 0x0007
				invalidatePopup(nw.modal.hwnd, nil)
			}
		}
	}
	if msg == 0x0100 {
		switch wParam {
		case 0x0D:
			if d, ok := modalOwners.Load(ref); ok {
				if nw, _ := d.(*nativeWindow); nw != nil {
					nw.modalAccept()
				}
			}
			return 0
		case 0x1B:
			if d, ok := modalOwners.Load(ref); ok {
				if nw, _ := d.(*nativeWindow); nw != nil {
					nw.closeModal()
				}
			}
			return 0
		}
	}
	if msg == 0x0300 { // WM_CHAR
		if d, ok := modalOwners.Load(ref); ok {
			if nw, _ := d.(*nativeWindow); nw != nil {
				if nw.modal.kind == modalSearch {
					nw.scheduleGlobalSearch()
				} else {
					if nw.modal.previewFor != nil {
						nw.postToUI(func() {
							if nw.modal.open && nw.modal.previewFor != nil {
								nw.modal.preview = nw.modal.previewFor(nw.modalValue())
								invalidatePopup(nw.modal.hwnd, nil)
							}
						})
					} else {
						invalidatePopup(nw.modal.hwnd, nil)
					}
				}
			}
		}
	}
	if msg == 0x0100 { // WM_KEYDOWN：搜索列表上下/回车
		if d, ok := modalOwners.Load(ref); ok {
			if nw, _ := d.(*nativeWindow); nw != nil {
				if (wParam == 0x08 || wParam == 0x2E) && nw.modal.previewFor != nil {
					nw.postToUI(func() {
						if nw.modal.open && nw.modal.previewFor != nil {
							nw.modal.preview = nw.modal.previewFor(nw.modalValue())
							invalidatePopup(nw.modal.hwnd, nil)
						}
					})
				}
				if nw.modal.kind == modalSearch {
					switch wParam {
					case 0x26:
						if nw.modal.searchSel > 0 {
							nw.modal.searchSel--
							invalidatePopup(nw.modal.hwnd, nil)
						}
						return 0
					case 0x28:
						if nw.modal.searchSel < len(nw.modal.searchHits)-1 {
							nw.modal.searchSel++
							invalidatePopup(nw.modal.hwnd, nil)
						}
						return 0
					}
				}
			}
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

func (d *nativeWindow) modalAccept() {
	m := d.modal
	if !m.open {
		return
	}
	if m.kind == modalSchemaCompare {
		return
	}
	if m.kind == modalRowDetail {
		// 行详情弹窗的筛选框回车不关闭弹窗，只允许 Esc / 右上角 × / 底部关闭按钮关闭。
		return
	}
	if m.kind == modalSSHSnippetVars {
		// Enter 默认执行安全的「填充到终端」，不会直接执行命令。
		d.sshSnippetVarsAction(false)
		return
	}
	if m.kind == modalAPIAuth {
		d.commitAuthDraft()
		return
	}
	if m.kind == modalAPIEnvBulk {
		// 多行批量编辑：仅点击「保存」提交，弹窗空白处按 Enter 不静默关闭。
		return
	}
	value := d.modalValue()
	if m.kind == modalStrong && !strongNameMatches(value, m.require) {
		return
	}
	if m.validateIdent {
		if err := modalIdentError(value); err != "" {
			return
		}
	}
	if m.kind == modalSearch {
		if m.searchSel >= 0 && m.searchSel < len(m.searchHits) {
			hit := m.searchHits[m.searchSel]
			d.closeModal()
			d.openSearchHit(hit)
		}
		return
	}
	// 前置校验：返回非空错误时不关闭弹窗，内联显示错误并保持输入框聚焦。
	if m.validateOK != nil {
		if msg := m.validateOK(value); msg != "" {
			m.inlineErr = msg
			d.modal = m
			if m.hwnd != 0 {
				invalidatePopup(m.hwnd, nil)
			}
			return
		}
	}
	d.modal.challengeCancel = nil
	d.closeModal()
	if m.onOK != nil {
		m.onOK(value, m.checked)
	}
}

// strongNameMatches 强确认输入必须与对象名完全一致。
func strongNameMatches(value, require string) bool {
	return require != "" && value == require
}

// paintWizard 三步导入向导绘制。
func (d *nativeWindow) paintWizard(dc uintptr, r wapi.RECT, p nativePainter, pal wsPalette, px func(int32) int32) {
	m := &d.modal
	p.textLeft(dc, box(px(24), px(16), r.Right-px(48), px(24)), p.panelTitle, pal.Text, "导入数据向导")
	steps := []string{"1 选择文件", "2 目标与列", "3 批次与执行"}
	x := int32(px(24))
	for i, s := range steps {
		w := textWidth(dc, p.status, s) + px(24)
		chip := box(x, px(48), w, px(24))
		if i == m.wizardStep {
			aaFillRoundRect(dc, p, chip, px(12), pal.AccentSoft)
			p.textCenter(dc, chip, p.status, pal.Accent, s)
		} else {
			p.textCenter(dc, chip, p.status, pal.Text3, s)
		}
		x = chip.Right + px(8)
	}
	contentTop := int32(px(86))
	btnY := r.Bottom - px(52)
	m.okRect = box(r.Right-px(24)-px(110), btnY, px(110), px(32))
	m.noRect = box(m.okRect.Left-px(8)-px(78), btnY, px(78), px(32))
	m.altRect = box(m.noRect.Left-px(8)-px(90), btnY, px(90), px(32))
	switch {
	case m.wizardBusy:
		phase := "预检中"
		switch m.wizardPhase {
		case datatransfer.ImportReading:
			phase = "读取/写入中"
		case datatransfer.ImportCommitting:
			phase = "提交中"
		}
		p.textLeft(dc, box(px(24), contentTop, r.Right-px(48), px(22)), p.body, pal.Text,
			fmt.Sprintf("%s · 读取 %d · 暂存 %d · 提交 %d · 跳过 %d · 失败 %d · 未知 %d",
				phase, m.progressDone, m.wizardStaged, m.wizardCommitted, m.progressSkip, m.wizardFailed, m.wizardUnknown))
		y := contentTop + px(28)
		start := max(0, len(m.wizardLog)-12)
		for _, line := range m.wizardLog[start:] {
			ink := pal.Text2
			if strings.Contains(line, "失败") || strings.Contains(line, "错误") {
				ink = pal.RedHard
			}
			p.textLeft(dc, box(px(24), y, r.Right-px(48), px(18)), p.table, ink, truncateStr(line, 120))
			y += px(18)
			if y > r.Bottom-px(80) {
				break
			}
		}
	case m.wizardStep == 0:
		p.textLeft(dc, box(px(24), contentTop, r.Right-px(48), px(20)), p.body, pal.Text, "文件："+m.wizardPath)
		sheetLabel := "CSV（自动探测）"
		if m.wizardEncoding != "" {
			delim := string(m.wizardDelim)
			if m.wizardDelim == '\t' {
				delim = "TAB"
			}
			sheetLabel = "CSV · " + m.wizardEncoding + " · 分隔符 " + delim
		}
		if len(m.wizardSheets) > 0 {
			sheetLabel = "工作表：" + m.wizardSheets[m.wizardSheet]
		}
		m.chipRects[0] = box(px(24), contentTop+px(26), textWidth(dc, p.status, sheetLabel)+px(20), px(22))
		aaFillRoundRect(dc, p, m.chipRects[0], px(11), pal.Surface2)
		p.textCenter(dc, m.chipRects[0], p.status, pal.Text2, sheetLabel)
		// 预览表格
		gy := contentTop + px(58)
		cols := min(len(m.wizardHeaders), 6)
		if cols > 0 {
			colW := (r.Right - px(48)) / int32(cols)
			for i := 0; i < cols; i++ {
				head := box(px(24)+int32(i)*colW, gy, colW, px(22))
				p.textLeft(dc, head, p.tableHead, pal.Text2, truncateStr(m.wizardHeaders[i], 14))
			}
			gy += px(22)
			maxPreview := int(max(1, (r.Bottom-px(140)-gy)/px(14)))
			scroll := m.wizardLogScroll
			if scroll < 0 {
				scroll = 0
			}
			for ri, row := range m.wizardPreview {
				if ri < scroll {
					continue
				}
				if ri >= 50 || ri-scroll >= maxPreview {
					break
				}
				for i := 0; i < cols; i++ {
					v := ""
					if i < len(row) {
						v = row[i]
					}
					p.textLeft(dc, box(px(24)+int32(i)*colW, gy, colW, px(14)), p.table, pal.Text3, truncateStr(v, 18))
				}
				gy += px(14)
			}
		}
		p.textCenter(dc, m.noRect, p.bodyStrong, pal.Text2, "取消")
		p.textCenter(dc, m.okRect, p.bodyStrong, themeWhite, "下一步")
		aaFillRoundRect(dc, p, m.okRect, px(7), pal.Accent)
	case m.wizardStep == 1:
		p.textLeft(dc, box(px(24), px(124), px(140), px(18)), p.status, pal.Text3, "目标表名")
		rows := min(len(m.wizardHeaders), 12)
		y := px(190)
		m.searchRects = m.searchRects[:0]
		m.wizardTypeRects = m.wizardTypeRects[:0]
		m.chipRects[1] = box(px(24), y-px(24), r.Right-px(48), px(18))
		for i := 0; i < rows; i++ {
			row := box(px(24), y, r.Right-px(48), px(24))
			if m.wizardInclude[i] {
				aaFillRoundRect(dc, p, box(row.Left, row.Top+px(7), px(12), px(12)), px(3), pal.Accent)
			} else {
				aaStrokeRoundRect(dc, p, box(row.Left, row.Top+px(7), px(12), px(12)), px(3), pal.BorderStrong, 1)
			}
			name := m.wizardHeaders[i]
			if m.wizardAppend && i < len(m.wizardTargets) {
				name = m.wizardTargets[i]
			} else if i < len(m.wizardTargets) {
				name = m.wizardTargets[i]
			}
			p.textLeft(dc, box(row.Left+px(20), row.Top, px(260), px(24)), p.body, pal.Text, name)
			if m.wizardAppend && i < len(m.wizardMap) {
				src := "跳过"
				if m.wizardMap[i] >= 0 && m.wizardMap[i] < len(m.wizardHeaders) {
					src = m.wizardHeaders[m.wizardMap[i]]
				}
				p.textLeft(dc, box(row.Left+px(250), row.Top, px(140), px(24)), p.status, pal.Text3, "← "+src)
			}
			typeR := box(row.Left+px(300), row.Top, px(180), px(24))
			p.textLeft(dc, typeR, p.status, pal.Text2, m.wizardTypes[i])
			m.searchRects = append(m.searchRects, row)
			m.wizardTypeRects = append(m.wizardTypeRects, typeR)
			y += px(26)
		}
		p.textCenter(dc, m.altRect, p.bodyStrong, pal.Text2, "上一步")
		aaStrokeRoundRect(dc, p, m.altRect, px(7), pal.Border, 1)
		p.textCenter(dc, m.okRect, p.bodyStrong, themeWhite, "下一步")
		aaFillRoundRect(dc, p, m.okRect, px(7), pal.Accent)
	case m.wizardStep == 2:
		m.searchRects = m.searchRects[:0]
		toggles := [3]string{
			fmt.Sprintf("完整事务包裹（关闭后仅追加模式可逐批提交）：%v", m.wizardTx),
			fmt.Sprintf("导入前清空目标表：%v", m.wizardClear),
			fmt.Sprintf("允许本次导入写入目标（普通查询仍只读）：%v", m.wizardWrite),
		}
		y := contentTop
		for _, label := range toggles {
			row := box(px(24), y, px(420), px(26))
			m.searchRects = append(m.searchRects, row)
			p.textLeft(dc, row, p.body, pal.Text, label)
			y += px(30)
		}
		if summary := d.wizardTargetSummary(m); summary != "" {
			p.textLeft(dc, box(px(24), y, r.Right-px(48), px(22)), p.status, pal.Text2, "目标："+summary)
			y += px(28)
		}
		p.textLeft(dc, box(px(24), y, px(300), px(24)), p.body, pal.Text, fmt.Sprintf("每批行数：%d（点击切换）", m.wizardBatch))
		m.chipRects[0] = box(px(24), y, px(300), px(24))
		p.textLeft(dc, box(px(24), y+px(34), r.Right-px(48), px(20)), p.status, pal.Text3, "开始后先预检并冻结源文件/表结构；完整事务取消会回滚，逐批提交只用于追加。")
		p.textCenter(dc, m.altRect, p.bodyStrong, pal.Text2, "上一步")
		aaStrokeRoundRect(dc, p, m.altRect, px(7), pal.Border, 1)
		p.textCenter(dc, m.okRect, p.bodyStrong, themeWhite, "开始导入")
		aaFillRoundRect(dc, p, m.okRect, px(7), pal.Accent)
	}
	if m.wizardBusy {
		p.textCenter(dc, m.okRect, p.bodyStrong, pal.Text3, "导入中…")
		aaStrokeRoundRect(dc, p, m.okRect, px(7), pal.Border, 1)
		p.textCenter(dc, m.noRect, p.bodyStrong, pal.Text2, "取消导入")
		aaStrokeRoundRect(dc, p, m.noRect, px(7), pal.Border, 1)
	}
}

// rootOwnerHWND 返回模态窗应使用的顶级 owner：GA_ROOT(mainHWND)。
// 严禁传 0 / backdrop / 树控件子窗 / 菜单窗——那会让关闭时前台回落错位，
// 主窗沉到其它程序背后。
func (d *nativeWindow) rootOwnerHWND() uintptr {
	if d == nil || d.hwnd == 0 {
		return 0
	}
	if gaRoot != nil {
		if root, _, _ := gaRoot.Call(d.hwnd, gaRootFlag); root != 0 {
			return root
		}
	}
	return d.hwnd
}

// modalOwnerHWND 是"本次模态窗/遮罩的 owner"，与 rootOwnerHWND 同源。
// 单独命名以便单测断言所有弹窗都走同一入口。
func (d *nativeWindow) modalOwnerHWND() uintptr { return d.rootOwnerHWND() }

// forceForegroundWindow 用 AttachThreadInput 突破前台锁：
// 当别的程序/线程持有前台时，裸 SetForegroundWindow 会被系统拒绝，
// 表现正是"关闭弹窗后主窗沉底"。这里先附加到当前前台线程的输入队列，
// 再 SetForegroundWindow + BringWindowToTop，最后解除附加。
func forceForegroundWindow(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	fg, _, _ := modalGetForeground.Call()
	curThread, _, _ := getCurrentThreadID.Call()
	var fgThread uintptr
	if fg != 0 {
		// 第二个参数是可空进程 ID 输出指针，386 调用必须显式传 NULL。
		if t, _, _ := getWindowThreadProcessID.Call(fg, 0); t != 0 {
			fgThread = t
		}
	}
	attached := false
	if fgThread != 0 && fgThread != curThread {
		if ok, _, _ := attachThreadInput.Call(curThread, fgThread, 1); ok != 0 {
			attached = true
		}
	}
	modalBringToTop.Call(hwnd)
	modalSetActiveWnd.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
	if attached {
		attachThreadInput.Call(curThread, fgThread, 0)
	}
	// 附加解除后再补一次：让本线程成为新的前台输入队列持有者。
	procSetForegroundWindow.Call(hwnd)
}

// restoreMainWindowBeforeDestroy 是模态窗销毁前的统一前台/使能恢复序列：
// ① EnableWindow(TRUE) ② SetActiveWindow + SetForegroundWindow +
// SetWindowPos(HWND_TOP, SWP_NOMOVE|SWP_NOSIZE|SWP_SHOWWINDOW)。
// 必须在任何 SW_HIDE / DestroyWindow 之前调用。
func (d *nativeWindow) restoreMainWindowBeforeDestroy() {
	if d == nil || d.hwnd == 0 {
		return
	}
	procEnableWindow.Call(d.hwnd, 1)
	if !wapi.IsWindowVisible(d.hwnd) {
		showWindowNative.Call(d.hwnd, 5) // SW_SHOW：不可见窗口拿不到前台
	}
	forceForegroundWindow(d.hwnd)
	procSetWindowPos.Call(d.hwnd, hwndTop, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpShowWindow)
}

// reassertMainWindowAfterDestroy 在模态子窗销毁之后再钉一次前台：
// 被销毁的子窗往往正是 foreground window，Windows 会把前台交给 Z 序下一个
// 候选窗口（其它程序），这一次断言是防止主窗沉底的关键。
func (d *nativeWindow) reassertMainWindowAfterDestroy() {
	if d == nil || d.hwnd == 0 {
		return
	}
	forceForegroundWindow(d.hwnd)
	procSetWindowPos.Call(d.hwnd, hwndTop, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpShowWindow)
}

// 测试与布局用的少量 Win32 查询过程（懒加载，避免污染生产符号表）。
var (
	modalGetWindow     = user32.NewProc("GetWindow")
	modalGetForeground = user32.NewProc("GetForegroundWindow")
)

var modalIsWindowEnabled = user32.NewProc("IsWindowEnabled")

// isWindowEnabledTest 断言主窗是否处于 enabled 状态。
func isWindowEnabledTest(hwnd uintptr) bool {
	if hwnd == 0 {
		return false
	}
	on, _, _ := modalIsWindowEnabled.Call(hwnd)
	return on != 0
}

// showModalFirstFrame 统一"首帧防闪白"上屏：
// 先把完整卡片内容画进持久离屏 DIB，再一次性亮出窗口（SWP_NOREDRAW +
// 同步 RedrawWindow）。绝不让窗口以空白客户区先显示（DWM 会补白）。
// 所有 ModalDialogFrame 系弹窗都必须走这里，禁止裸 ShowWindow。
func (d *nativeWindow) showModalFirstFrame(hwnd uintptr, x, y, w, h int32, paint func(dc uintptr)) {
	if hwnd == 0 {
		return
	}
	preRendered := popupRenderOffscreen(hwnd, w, h, func(memDC uintptr) {
		if memDC != 0 && paint != nil {
			paint(memDC)
		}
	})
	popupShowFirstFrame(hwnd, x, y, w, h, preRendered, true)
}

// connSegmentAt 返回连接弹窗中鼠标所在的分段项（group, index）。
func (d *nativeWindow) connSegmentAt(x, y int32) (string, int) {
	for _, group := range []string{"driver", "oracleMode", "oracleRole", "readonly", "tls", "sshRoute"} {
		if rects, ok := d.modal.connSegRects[group]; ok {
			for i, r := range rects {
				if inside(r, x, y) {
					return group, i
				}
			}
		}
	}
	return "", -1
}

// modalCursorAt 依据点位置返回应使用的光标句柄：
// 可点击目标（关闭叉号 / 按钮 / 分段项 / 输入框）给手型，其余空白与标题区给标准箭头。
func (d *nativeWindow) modalCursorAt(x, y int32) uintptr {
	hand := loadCursorID(32649)  // IDC_HAND
	arrow := loadCursorID(32512) // IDC_ARROW
	if hand == 0 {
		hand = arrow
	}
	m := &d.modal
	if inside(d.traceLocalRect(), x, y) || inside(m.closeRect, x, y) || inside(m.okRect, x, y) || inside(m.noRect, x, y) {
		return hand
	}
	if m.altLabel != "" && inside(m.altRect, x, y) {
		return hand
	}
	if m.kind == modalConn {
		if group, _ := d.connSegmentAt(x, y); group != "" {
			return hand
		}
		if inside(m.connEyeRect, x, y) {
			return hand
		}
		for _, r := range m.connEditRects {
			if inside(r, x, y) {
				return hand
			}
		}
		for _, r := range m.connFooterBtns {
			if inside(r, x, y) {
				return hand
			}
		}
	}
	if m.kind == modalSSHHost {
		if inside(m.sshEyeRect, x, y) {
			return hand
		}
		if m.sshJumpRect.Right > m.sshJumpRect.Left && inside(m.sshJumpRect, x, y) {
			return hand
		}
		for _, r := range m.sshFooterBtns {
			if inside(r, x, y) {
				return hand
			}
		}
		for _, r := range m.connSegRects["sshAuth"] {
			if inside(r, x, y) {
				return hand
			}
		}
	}
	return arrow
}

// loadCursorID 加载系统光标（0 表示失败）。
func loadCursorID(id uintptr) uintptr {
	cur, _, _ := procLoadCursorW.Call(0, id)
	return cur
}

var ()

// showModalValidated 是 showModal 的校验增强版：点击确定前先执行 validate；
// 返回非空错误时保持弹窗打开并内联显示该错误（红色），不关闭、不触发 onOK。
func (d *nativeWindow) showModalValidated(kind modalKind, title, subtitle, value, checkLabel string, checked bool,
	preview, require, okLabel string, validate func(string) string, onOK func(string, bool)) {
	d.showModalValidatedBranded("", kind, title, subtitle, value, checkLabel, checked, preview, require, okLabel, validate, onOK)
}

func (d *nativeWindow) showModalValidatedBranded(brand string, kind modalKind, title, subtitle, value, checkLabel string, checked bool,
	preview, require, okLabel string, validate func(string) string, onOK func(string, bool)) {
	d.showModalBranded(brand, kind, title, subtitle, value, checkLabel, checked, preview, require, okLabel, onOK)
	if d.modal.open {
		d.modal.validateOK = validate
		d.modal.inlineErr = ""
		if d.modal.hwnd != 0 {
			invalidatePopup(d.modal.hwnd, nil)
		}
	}
}

// Both owned windows are still hidden when the form buffer is populated.
// Commit their visibility together, then synchronously flush the card.
func (d *nativeWindow) showAssetFormFirstFrame(hwnd, backdrop uintptr, x, y int32) {
	w, h := d.modal.width, d.modal.height
	ready := popupRenderOffscreen(hwnd, w, h, d.paintModal)
	showModalPairAtomically(hwnd, backdrop, x, y, w, h, ready, true)
}

// showModalPairFirstFrame 在离屏预绘卡片首帧后，把卡片与遮罩同帧原子亮出。
// 所有“遮罩 + 卡片”双窗口模态打开路径都必须走这里或其同源入口。
func (d *nativeWindow) showModalPairFirstFrame(hwnd, backdrop uintptr, x, y, w, h int32, activate bool, paint func(dc uintptr)) {
	if hwnd == 0 {
		return
	}
	preRendered := popupRenderOffscreen(hwnd, w, h, func(memDC uintptr) {
		if memDC != 0 && paint != nil {
			paint(memDC)
		}
	})
	showModalPairAtomically(hwnd, backdrop, x, y, w, h, preRendered, activate)
}

// showModalPairAtomically 是“遮罩 + 卡片”双窗口模态显示的唯一 SSOT。
//
// 调用前：遮罩已完成 UpdateLayeredWindow，卡片已完成 popupRenderOffscreen，
// 两层均已 disableWindowTransitions，需要在首帧出现的子 EDIT 已定位并可见。
// 本函数用 BeginDeferWindowPos 在同一批原子提交中同时显示两层并锁定 Z 序：
// 卡片位于 HWND_TOP，遮罩紧随其正下方。批量失败时退化为先显示卡片，再把
// 遮罩用 SetWindowPos 放到卡片下方（不再单独提前显示遮罩）。
func showModalPairAtomically(hwnd, backdrop uintptr, x, y, w, h int32, preRendered, activate bool) {
	if hwnd == 0 {
		return
	}
	flags := swpShowWindow
	if !activate {
		flags |= swpNoActivate
	}
	if preRendered {
		flags |= popupSwinNoRedraw
	}
	if backdrop == 0 {
		popupShowFirstFrame(hwnd, x, y, w, h, preRendered, activate)
		return
	}
	batch, _, _ := procBeginDeferWindowPos.Call(2)
	if batch != 0 {
		batch, _, _ = procDeferWindowPos.Call(batch, hwnd, hwndTop, uintptr(x), uintptr(y), uintptr(w), uintptr(h), flags)
	}
	if batch != 0 {
		batch, _, _ = procDeferWindowPos.Call(batch, backdrop, hwnd, 0, 0, 0, 0,
			swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
	}
	if batch != 0 {
		if ok, _, _ := procEndDeferWindowPos.Call(batch); ok != 0 {
			if preRendered {
				procRedrawWindow.Call(hwnd, 0, 0, popupRdwInvalidate|popupRdwErase|popupRdwUpdateNow|popupRdwAllChildren)
			} else {
				invalidatePopup(hwnd, nil)
			}
			return
		}
	}
	// 批量调用失败：先显示卡片，再把遮罩放到卡片正下方。
	popupShowFirstFrame(hwnd, x, y, w, h, preRendered, activate)
	procSetWindowPos.Call(backdrop, hwnd, 0, 0, 0, 0, swpNoMove|swpNoSize|swpNoActivate|swpShowWindow)
}

// hideModalPairAtomically 在同一个 Z 序提交批次里隐藏卡片与遮罩，让两层在
// 同一 DWM 帧从屏幕上消失。调用前需完成主窗使能与前台恢复。两层不可见后，
// 调用方再按既有顺序 DestroyWindow(hwnd) 与 DestroyWindow(backdrop)。
func hideModalPairAtomically(hwnd, backdrop uintptr) {
	const hideFlags = uintptr(0x0080 | 0x0010 | 0x0002 | 0x0001 | 0x0004) // SWP_HIDEWINDOW|NOACTIVATE|NOMOVE|NOSIZE|NOZORDER
	if hwnd == 0 && backdrop == 0 {
		return
	}
	if hwnd != 0 && backdrop != 0 {
		batch, _, _ := procBeginDeferWindowPos.Call(2)
		if batch != 0 {
			batch, _, _ = procDeferWindowPos.Call(batch, hwnd, 0, 0, 0, 0, 0, hideFlags)
		}
		if batch != 0 {
			batch, _, _ = procDeferWindowPos.Call(batch, backdrop, 0, 0, 0, 0, 0, hideFlags)
		}
		if batch != 0 {
			if ok, _, _ := procEndDeferWindowPos.Call(batch); ok != 0 {
				return
			}
		}
	}
	if hwnd != 0 {
		showWindowNative.Call(hwnd, 0)
	}
	if backdrop != 0 {
		showWindowNative.Call(backdrop, 0)
	}
}
