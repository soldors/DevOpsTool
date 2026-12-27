package main

// ssh_sftp_view_windows.go · SFTP 文件列表的排序/隐藏过滤、滚动与可编辑路径栏。
//
// 列表顺序：非根目录时首行固定为虚拟上级目录项「..」（不参与排序、不受隐藏
// 开关影响），其后目录在前、文件在后，组内按名称不区分大小写升序；以 . 开头
// 的隐藏项默认不显示，打开「隐藏文件」后显示。路径栏点击进入原生单行 EDIT
// （createFlatEdit + 子类），Enter 跳转、Esc/失焦退出并还原有效路径。

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
)

// sftpParentName 是虚拟上级目录行的名称。
const sftpParentName = ".."

// sftpHasParent 报告目录是否可返回上级：根目录与尚未解析的空路径除外。
func sftpHasParent(p string) bool {
	return p != "" && strings.TrimRight(p, "/") != ""
}

// sftpParentPath 返回 p 的上级目录：统一处理末尾斜杠与根目录边界（根目录的
// 上级仍是根目录）；相对路径按 SFTP 会话语义求父目录（"." 的上级是 ".."）。
func sftpParentPath(p string) string {
	p = strings.TrimRight(p, "/")
	if p == "" || p == "/" {
		return "/"
	}
	if strings.HasPrefix(p, "/") {
		// 绝对路径先规范化：合并重复斜杠（"///srv" 的上级是 "/" 而不是 "//"）。
		clean := path.Clean(p)
		if i := strings.LastIndex(clean, "/"); i > 0 {
			return clean[:i]
		}
		return "/"
	}
	parent := path.Clean(p + "/..")
	if parent == "" {
		parent = "."
	}
	return parent
}

// sftpVisibleEntries 返回过滤隐藏项并排序后的条目视图（不修改原切片）。
func sftpVisibleEntries(sess *sshSession) []sftpEntry {
	if sess == nil {
		return nil
	}
	out := make([]sftpEntry, 0, len(sess.sftpEntries)+1)
	if sftpHasParent(sess.sftpPath) {
		out = append(out, sftpEntry{name: sftpParentName, isDir: true, isParent: true})
	}
	for _, e := range sess.sftpEntries {
		if e.name == "." || e.name == ".." {
			continue
		}
		if !sftpEntryVisible(sess, e) {
			continue
		}
		out = append(out, e)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.isParent != b.isParent {
			return a.isParent
		}
		if a.isDir != b.isDir {
			return a.isDir
		}
		if sess.sftpSortDesc {
			a, b = b, a
		}
		if sess.sftpSortField == 1 && !a.modTime.Equal(b.modTime) {
			return a.modTime.Before(b.modTime)
		}
		if sess.sftpSortField == 2 && a.size != b.size {
			return a.size < b.size
		}
		la, lb := strings.ToLower(a.name), strings.ToLower(b.name)
		if la != lb {
			return la < lb
		}
		return a.name < b.name
	})
	return out
}

// sftpListHint 返回列表无可点击条目时的提示文案；正常列表返回空串。目录
// 请求在途时只显示加载提示（绝不出现「（空目录）」）；目录只有隐藏项时给出
// 明确提示，而不是误导性的「（空目录）」。
// sftpHiddenHintHow 是「仅有隐藏项」提示的第二行：如何显示这些条目。
const sftpHiddenHintHow = "点击上方眼睛图标或右键显示"

// sftpHiddenOnlyCount 统计目录内以 . 开头的条目数（不含远端的 "."/".."）。
func sftpHiddenOnlyCount(sess *sshSession) int {
	if sess == nil {
		return 0
	}
	hidden := 0
	for _, e := range sess.sftpEntries {
		if e.name != "." && e.name != ".." && strings.HasPrefix(e.name, ".") {
			hidden++
		}
	}
	return hidden
}

func sftpListHint(sess *sshSession) string {
	if sess == nil {
		return ""
	}
	if sess.sftpLoading {
		return "正在加载目录…"
	}
	visible := sftpVisibleEntries(sess)
	if len(visible) > 1 || len(visible) == 1 && !visible[0].isParent {
		return ""
	}
	if sess.sftpFilter != "" {
		return "没有匹配的文件"
	}
	if hidden := sftpHiddenOnlyCount(sess); hidden > 0 {
		return fmt.Sprintf("当前目录仅有 %d 个隐藏项（%s）", hidden, sftpHiddenHintHow)
	}
	return "（空目录）"
}

// sftpRowColumns 是一行的非重叠分段矩形。目录行只有名称；文件行从左到右依次
// 为名称与元信息、大小（右对齐）、下载图标，任意面板宽度下都满足
// name.Right + 间距 ≤ size.Left 且 size.Right + 间距 ≤ download.Left。
type sftpRowColumns struct {
	name, size, download wapi.RECT
}

func sftpRowLayout(row wapi.RECT, rowH int32, isDir bool, px func(int32) int32) sftpRowColumns {
	left := row.Left + px(30)
	if isDir {
		return sftpRowColumns{name: box(left, row.Top, max(0, row.Right-px(10)-left), rowH)}
	}
	dlW := px(24)
	download := box(row.Right-px(6)-dlW, row.Top+max(0, (rowH-px(22))/2), dlW, px(22))
	sizeW := px(58)
	size := box(download.Left-px(6)-sizeW, row.Top, sizeW, rowH)
	name := box(left, row.Top, max(0, size.Left-px(8)-left), rowH)
	return sftpRowColumns{name: name, size: size, download: download}
}

// sftpTooltipRect 计算图标按钮提示框矩形：紧贴按钮正下方并水平居中，夹紧在
// 面板 [panel.Left+4, panel.Right-4] 内；下方放不下时翻转到按钮正上方。
func sftpTooltipRect(panel, anchor wapi.RECT, w, h int32, px func(int32) int32) wapi.RECT {
	x := anchor.Left + (anchor.Right-anchor.Left)/2 - w/2
	x = min(max(x, panel.Left+px(4)), max(panel.Left+px(4), panel.Right-px(4)-w))
	y := anchor.Bottom + px(4)
	if y+h > panel.Bottom-px(4) {
		y = anchor.Top - px(4) - h
	}
	return box(x, max(panel.Top+px(4), y), w, h)
}

// sftpRowHeight 返回列表单行高度：宽面板显示双行元信息时用 40px，窄面板保持 32px。
func (d *nativeWindow) sftpRowHeight(rowWidth int32) int32 {
	if d.sftpMetaVisible(rowWidth) {
		return d.px(40)
	}
	return d.px(32)
}

// sftpNameMetaRects 返回名称与元信息的绘制矩形：双行态严格不重叠，其余态名称整行垂直居中。
func sftpNameMetaRects(rowR wapi.RECT, nameLeft, nameW, rowH int32, showMeta, isParent bool, px func(int32) int32) (nameRect, metaRect wapi.RECT) {
	if showMeta && !isParent {
		return box(nameLeft, rowR.Top+px(3), nameW, px(18)), box(nameLeft, rowR.Top+px(22), nameW, px(14))
	}
	return box(nameLeft, rowR.Top, nameW, rowH), wapi.RECT{}
}

// sftpChromeLayout 计算 SFTP 面板内路径栏/列表/底部传输条矩形（绘制与命中共用）。
func (d *nativeWindow) sftpChromeLayout(r wapi.RECT) (title, pathR, list, footer wapi.RECT, rowH int32) {
	return d.sftpChromeLayoutFor(r, d.app.ssh.activeSession())
}

// sftpChromeLayoutFor 按会话底部实际显示元素（传输卡片 / 多选计数）动态预留底部空间。
func (d *nativeWindow) sftpChromeLayoutFor(r wapi.RECT, sess *sshSession) (title, pathR, list, footer wapi.RECT, rowH int32) {
	px := d.px
	title = box(r.Left+px(14), r.Top+px(8), px(56), px(22))
	// 路径框右侧预留 56px 给「上级目录 / 刷新」图标按钮。
	pathR = box(r.Left+px(14), r.Top+px(38), max(0, r.Right-r.Left-px(28)-px(56)), px(26))
	listW := max(0, r.Right-r.Left-px(30))
	rowH = d.sftpRowHeight(listW)
	top := pathR.Bottom + px(40)
	hasTrans := sess != nil && sess.sftpTrans != nil
	hasMultiSel := sess != nil && len(sess.sftpSelectedSet) > 1
	bottomPad := px(10)
	switch {
	case hasTrans && hasMultiSel:
		bottomPad = px(84)
	case hasTrans:
		bottomPad = px(66)
	case hasMultiSel:
		bottomPad = px(28)
	}
	bottom := max(top, r.Bottom-bottomPad)
	list = box(r.Left+px(10), top, listW, bottom-top)
	footer = box(r.Left+px(12), r.Bottom-px(60), max(0, r.Right-r.Left-px(24)), px(50))
	return
}

// sftpListRows 返回列表可视行数（至少 1）。
func (d *nativeWindow) sftpListRows(list wapi.RECT) int {
	rowH := d.sftpRowHeight(list.Right - list.Left)
	if rowH <= 0 {
		return 1
	}
	return max(1, int((list.Bottom-list.Top)/rowH))
}

// sftpClampScroll 把当前滚动偏移夹紧到合法范围并返回最大偏移。
func (d *nativeWindow) sftpClampScroll(sess *sshSession, list wapi.RECT) int {
	if sess == nil {
		return 0
	}
	total := len(sftpVisibleEntries(sess))
	rows := d.sftpListRows(list)
	maxScroll := max(0, total-rows)
	if sess.sftpScroll < 0 {
		sess.sftpScroll = 0
	}
	if sess.sftpScroll > maxScroll {
		sess.sftpScroll = maxScroll
	}
	return maxScroll
}

// sftpScrollBy 按滚轮步进滚动 SFTP 列表（仅当鼠标位于 SFTP 面板内）。
func (d *nativeWindow) sftpScrollBy(sess *sshSession, delta int32) bool {
	// 加载期间列表无可点击条目，滚动不生效。
	if sess == nil || !sess.sftpOpen || sess.status != sshConnected || sess.sftpLoading {
		return false
	}
	term := d.sshTerminalRectForPanel()
	sftpRect := d.sshSFTPRect(term)
	_, _, list, _, _ := d.sftpChromeLayout(sftpRect)
	before := sess.sftpScroll
	steps := int(-delta) * 3 / 120
	if steps == 0 {
		if delta > 0 {
			steps = -1
		} else if delta < 0 {
			steps = 1
		}
	}
	sess.sftpScroll += steps
	d.sftpClampScroll(sess, list)
	return sess.sftpScroll != before
}

// SFTP 路径编辑输入框关联与子类。
var sftpPathOwners sync.Map
var sftpPathProcCB uintptr

func init() { sftpPathProcCB = syscall.NewCallback(sftpPathEditProc) }

// destroySFTPPathEdit 销毁路径编辑子窗（不残留浮动子窗）。
func (d *nativeWindow) destroySFTPPathEdit() {
	s := &d.app.ssh
	if s.sftpPathHwnd != 0 {
		hwnd := s.sftpPathHwnd
		s.sftpPathHwnd = 0
		d.sftpComposing = false
		sftpPathOwners.Delete(hwnd)
		procDestroyWindow.Call(hwnd)
	}
}

// beginSFTPPathEdit 点击路径栏进入编辑态并聚焦全选。
func (d *nativeWindow) sftpFilterRect(pathR wapi.RECT) wapi.RECT {
	return box(pathR.Left, pathR.Bottom+d.px(6), max(0, pathR.Right-pathR.Left-d.px(24)), d.px(26))
}
func (d *nativeWindow) beginSFTPPathEdit(sess *sshSession) { d.beginSFTPInput(sess, false) }
func (d *nativeWindow) beginSFTPInput(sess *sshSession, filter bool) {
	if sess == nil || sess.status != sshConnected || !sess.sftpOpen {
		return
	}
	s := &d.app.ssh
	sess.sftpFiltering = filter
	sess.sftpPathEditing = true
	if d.hwnd == 0 {
		d.invalidate()
		return
	}
	if s.sftpPathHwnd == 0 {
		edit := d.createFlatEdit(d.hwnd, editAutoHScroll, flatEditUI)
		if edit == 0 {
			sess.sftpPathEditing = false
			return
		}
		sftpPathOwners.Store(edit, d)
		if ok, _, _ := editSubclass.Call(edit, sftpPathProcCB, 91, 0); ok == 0 {
			sftpPathOwners.Delete(edit)
			wapi.DestroyWindow(edit)
			sess.sftpPathEditing = false
			return
		}
		s.sftpPathHwnd = edit
	}
	text := sess.sftpPath
	if filter {
		text = sess.sftpFilter
	}
	wapi.SendMessageW(s.sftpPathHwnd, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
	d.syncSSHSFTPPathEdit(true)
	if s.sftpPathHwnd != 0 {
		wapi.SetFocus(s.sftpPathHwnd)
		wapi.SendMessageW(s.sftpPathHwnd, 0x00B1, 0, ^uintptr(0))
	}
	d.invalidate()
}

// cancelSFTPPathEdit 退出编辑态（保留当前有效路径不变）。
func (d *nativeWindow) cancelSFTPPathEdit(sess *sshSession) {
	if sess != nil {
		sess.sftpPathEditing = false
	}
	d.destroySFTPPathEdit()
	if d.hwnd != 0 {
		wapi.SetFocus(d.hwnd)
	}
	d.invalidate()
}

// syncSSHSFTPPathEdit 每帧同步路径编辑框显隐/几何；不满足条件即隐藏销毁。
func (d *nativeWindow) syncSSHSFTPPathEdit(allow bool) {
	s := &d.app.ssh
	hwnd := s.sftpPathHwnd
	if hwnd == 0 {
		return
	}
	sess := s.activeSession()
	if !allow || d.app.module != moduleSSH || sess == nil || !sess.sftpOpen ||
		sess.status != sshConnected || !sess.sftpPathEditing ||
		d.modal.open || d.confirm.open || d.settingsDlg.open || d.app.ssh.prompt.open || d.app.ssh.hostForm.open {
		if sess != nil {
			sess.sftpPathEditing = false
		}
		d.destroySFTPPathEdit()
		return
	}
	term := d.sshTerminalRectForPanel()
	sftpRect := d.sshSFTPRect(term)
	_, pathR, _, _, _ := d.sftpChromeLayout(sftpRect)
	if sess.sftpFiltering {
		pathR = d.sftpFilterRect(pathR)
	}
	if blockedRect(pathR) || intersectRect(pathR, intersectRect(sftpRect, term)) != pathR {
		showWindowNative.Call(hwnd, 0)
		return
	}
	d.layoutFlatSingleLineEdit(hwnd, pathR, flatEditUI, 0)
	showWindowNative.Call(hwnd, 5)
	procInvalidateRect.Call(hwnd, 0, 1)
}

// applySFTPPathSubmit 处理路径栏 Enter：规范化绝对/相对路径并触发 listDir 跳转。
// 失败时由 onLiveBrowseDone 恢复上一目录与列表（保留当前列表 + toast）。
func (d *nativeWindow) applySFTPPathSubmit(sess *sshSession, input string) bool {
	if sess == nil {
		return false
	}
	p := strings.TrimSpace(input)
	if p == "" {
		d.cancelSFTPPathEdit(sess)
		return false
	}
	norm := strings.ReplaceAll(p, "\\", "/")
	if !strings.HasPrefix(norm, "/") {
		if norm == "." || norm == ".." || sess.sftpPath == "" || sess.sftpPath == "." {
			norm = path.Clean(norm)
		} else {
			norm = path.Join(sess.sftpPath, norm)
		}
	} else {
		norm = path.Clean(norm)
	}
	if norm == "" || norm == "." {
		norm = "."
	}
	prev := sess.sftpPath
	if norm == prev {
		d.cancelSFTPPathEdit(sess)
		return true
	}
	sess.sftpPrevPath = prev
	sess.sftpPrevEntries = append([]sftpEntry(nil), sess.sftpEntries...)
	sess.sftpHasPrev = true
	sess.sftpPath = norm
	sess.sftpShownFrom = ""
	sess.clearSFTPSelection()
	sess.sftpScroll = 0
	sess.sftpPathEditing = false
	d.destroySFTPPathEdit()
	if d.hwnd != 0 {
		wapi.SetFocus(d.hwnd)
	}
	sess.sftpGen++
	if d.sshLive != nil {
		d.refreshSFTPDir(sess)
	} else {
		// 演示/离屏模式没有真实远端可校验：接受路径并保留当前列表（live 失败会回退）。
		sess.sftpHasPrev = false
		sess.sftpPrevEntries = nil
	}
	d.invalidate()
	return true
}

// restoreSFTPPrevPath 恢复路径跳转前的目录与条目（失败保留当前列表）。
func (d *nativeWindow) restoreSFTPPrevPath(sess *sshSession, message string) {
	if sess == nil || !sess.sftpHasPrev {
		return
	}
	sess.sftpPath = sess.sftpPrevPath
	sess.sftpEntries = append(sess.sftpEntries[:0], sess.sftpPrevEntries...)
	sess.sftpHasPrev = false
	sess.sftpPrevEntries = nil
	sess.sftpShownFrom = ""
	sess.sftpScroll = 0
	if message != "" {
		d.setToast(message)
	}
}

// sftpPathEditProc 处理 Enter 跳转 / Esc 退出 / 失焦退出。
func sftpPathEditProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	var d *nativeWindow
	if v, ok := sftpPathOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	if msg == 0x0082 { // WM_NCDESTROY
		sftpPathOwners.Delete(hwnd)
		if d != nil && d.app != nil && d.app.ssh.sftpPathHwnd == hwnd {
			d.app.ssh.sftpPathHwnd = 0
		}
	}
	if d == nil || d.app == nil {
		ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
		return ret
	}
	switch msg {
	case 0x0300, 0x0301, 0x0302: // WM_CUT, WM_COPY, WM_PASTE
		if !d.sftpComposing {
			d.sftpEditClipboard(hwnd, msg)
			return 0
		}
	case wmImeStartComposition:
		d.sftpComposing = true
	case wmImeEndComposition, 0x0082:
		d.sftpComposing = false
	case 0x0100:
		if d.sftpComposing {
			if wParam == vkEscape {
				d.sftpComposing = false
				cancelNativeIME(hwnd)
				return 0
			}
			break
		}
		if sess := d.app.ssh.activeSession(); sess != nil && sess.sftpFiltering && (wParam == vkEscape || wParam == vkReturn) {
			if wParam == vkEscape {
				sess.sftpFilter = ""
				sess.clearSFTPSelection()
			}
			d.cancelSFTPPathEdit(sess)
			return 0
		}
		switch wParam {
		case vkEscape:
			d.cancelSFTPPathEdit(d.app.ssh.activeSession())
			return 0
		case vkReturn:
			d.applySFTPPathSubmit(d.app.ssh.activeSession(), nativeEditText(hwnd))
			return 0
		}
	case 0x0102: // WM_CHAR: Ctrl+X/C/V are translated by the EDIT itself.
		if !d.sftpComposing {
			switch wParam {
			case 24:
				d.sftpEditClipboard(hwnd, 0x0300)
				return 0
			case 3:
				d.sftpEditClipboard(hwnd, 0x0301)
				return 0
			case 22:
				d.sftpEditClipboard(hwnd, 0x0302)
				return 0
			}
		}
		if wParam == '\t' || wParam == '\r' || wParam == '\n' {
			return 0
		}
	case 0x0008:
		if d.sftpComposing {
			d.sftpComposing = false
			cancelNativeIME(hwnd)
		} // WM_KILLFOCUS：失焦退出编辑态（路径不改变）
		if sess := d.app.ssh.activeSession(); sess != nil && sess.sftpPathEditing {
			sess.sftpPathEditing = false
			showWindowNative.Call(hwnd, 0)
			d.invalidate()
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

// EDIT selection offsets are UTF-16 code units. Keep native undo and EN_CHANGE.
func (d *nativeWindow) sftpEditClipboard(hwnd, msg uintptr) {
	selection := func() (uint32, uint32) {
		var lo, hi uint32
		wapi.SendMessageW(hwnd, 0x00B0, uintptr(unsafe.Pointer(&lo)), uintptr(unsafe.Pointer(&hi)))
		return lo, hi
	}
	sess := d.app.ssh.activeSession()
	if sess == nil {
		return
	}
	filtering, gen := sess.sftpFiltering, sess.gen
	before := nativeEditText(hwnd)
	lo, hi := selection()
	replace := func(text string) bool {
		focus, _, _ := settingsGetFocus.Call()
		if focus != hwnd || d.app.ssh.sftpPathHwnd != hwnd || d.sftpComposing || d.app.ssh.activeSession() != sess ||
			sess.gen != gen || sess.sftpFiltering != filtering || !sess.sftpPathEditing || nativeEditText(hwnd) != before {
			return false
		}
		if l, h := selection(); l != lo || h != hi {
			return false
		}
		wapi.SendMessageW(hwnd, 0x00C2, 1, uintptr(unsafe.Pointer(mustUTF16(text))))
		return true
	}
	if msg == 0x0302 {
		d.readClipboardForInput(func(text string) bool {
			if i := strings.IndexAny(text, "\r\n"); i >= 0 {
				text = text[:i]
			}
			return text != "" && replace(text)
		})
		return
	}
	units := utf16.Encode([]rune(before))
	if lo >= hi || int(hi) > len(units) {
		return
	}
	d.copyForInput(string(utf16.Decode(units[lo:hi])), func() {
		if msg == 0x0300 && !replace("") {
			d.setToast("选区已变化，仅复制")
		}
	})
}
