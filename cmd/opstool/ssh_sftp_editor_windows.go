package main

// ssh_sftp_editor_windows.go · P1-3 远端小文件在线编辑器（顶部自绘窗口 + Scintilla）。
//
// 窗口为独立顶层自绘窗口（owner 为主窗），复用 internal/editor 的 Library/Pane；
// 标题显示 "host · /remote/path" 与脏标记，底部显示保存状态/编码/行列。
// Ctrl+S 保存（带在途保护），远端冲突弹覆盖确认，关闭/Esc 走未保存确认。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"golang.org/x/text/encoding/simplifiedchinese"
	"os"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"

	"opstool/internal/adapters/ssh"
	"opstool/internal/editor"
)

const (
	sftpEditorClass = "OpsToolRemoteEditorV1"
	sciGetModify    = 2159
	sciSetSavePoint = 2014
)

func decodeRemoteText(data []byte) (string, string, bool) {
	bom := bytes.HasPrefix(data, []byte{0xef, 0xbb, 0xbf})
	if bom {
		data = data[3:]
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", "", false
	}
	if utf8.Valid(data) {
		return string(data), "UTF-8", bom
	}
	if !bom {
		decoded, err := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
		if err == nil {
			original, e := simplifiedchinese.GB18030.NewEncoder().Bytes(decoded)
			if e == nil && bytes.Equal(original, data) {
				return string(decoded), "GB18030", false
			}
		}
	}
	return "", "", false
}

func encodeRemoteText(text, encoding string, bom bool) ([]byte, error) {
	if !utf8.ValidString(text) || bytes.IndexByte([]byte(text), 0) >= 0 {
		return nil, errors.New("无效文本")
	}
	switch encoding {
	case "UTF-8":
		if bom {
			text = "\ufeff" + text
		}
		return []byte(text), nil
	case "GB18030":
		data, err := simplifiedchinese.GB18030.NewEncoder().Bytes([]byte(text))
		if err != nil {
			return nil, err
		}
		check, e := simplifiedchinese.GB18030.NewDecoder().Bytes(data)
		if e != nil || string(check) != text {
			return nil, errors.New("GB18030 无法无损保存")
		}
		return data, nil
	}
	return nil, errors.New("未知编码")
}

type sftpEditorWindow struct {
	monitorDPI   int32
	localPainter *nativePainter
	localDPI     int32
	encoding     string
	hasBOM       bool
	hwnd         uintptr
	owner        uintptr
	prevFocus    uintptr
	d            *nativeWindow
	baseline     [32]byte
	originalHost sshHost
	originalGen  int
	sessionID    int
	hostID       string
	hostName     string
	remotePath   string
	pane         *editor.Pane
	width        int32
	height       int32
	modTime      time.Time
	mode         os.FileMode
	dirty        bool
	saving       bool
	saveStatus   string
	line, col    int
	closeRect    wapi.RECT
	hoverClose   bool
}

var (
	sftpEditorOnce    sync.Once
	sftpEditorClassOK bool
	sftpEditorOwners  sync.Map // hwnd -> *nativeWindow
	sftpEditorPanes   sync.Map // Scintilla hwnd -> *sftpEditorWindow
)

func ensureSFTPEditorClass(instance uintptr) bool {
	sftpEditorOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(sftpEditorClass)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0x0008,
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(sftpEditorProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			sftpEditorClassOK = true
		}
	})
	return sftpEditorClassOK
}

func (d *nativeWindow) ensureEditorLibrary() bool {
	if d.editorLib != nil {
		return true
	}
	lib, err := editor.Load()
	if err != nil {
		return false
	}
	d.editorLib = lib
	return true
}

// sftpBeginEdit 从 SFTP 菜单读取远端文件并打开在线编辑器。
func (d *nativeWindow) sftpBeginEdit(sess *sshSession, dirPath, name string) {
	if d == nil || sess == nil {
		return
	}
	remote := sftpJoinPath(dirPath, name)
	if d.sftpEditor != nil {
		if d.sftpEditor.remotePath == remote && wapi.IsWindow(d.sftpEditor.hwnd) {
			d.sftpEditor.focus()
			return
		}
		d.setToast("请先关闭当前远端编辑器")
		d.invalidate()
		return
	}
	if sess.status != sshConnected {
		d.setToast("请先连接主机再在线编辑")
		d.invalidate()
		return
	}
	if d.sshLive != nil {
		if _, ok := d.sftpLiveReady(sess, "在线编辑"); !ok {
			return
		}
	}
	host := d.sshHostByID(sess.hostID)
	hostName := sess.title
	if host != nil && host.name != "" {
		hostName = host.name
	}
	if d.sshLive == nil || host == nil {
		// 演示模式：不访问远端，以占位文本打开，保存仍走同一窗口生命周期。
		d.openSFTPEditorWindow(sess.id, sess.hostID, hostName, remote,
			[]byte("# 演示模式："+remote+"\n"), time.Time{}, 0o644)
		return
	}
	uiID, gen := sess.id, sess.gen
	d.sftpEditorReadSeq++
	readSeq := d.sftpEditorReadSeq
	hostSnap := *host
	b := d.sshLive
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		parent := b.ctx
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithTimeout(parent, sftpManageTimeout)
		defer cancel()
		data, mod, mode, err := b.sftpReadSmall(ctx, &hostSnap, remote)
		d.postToUI(func() {
			if readSeq != d.sftpEditorReadSeq {
				return
			}
			cur := d.sshSessionByID(uiID)
			if cur == nil || cur.gen != gen || cur.status != sshConnected {
				return
			}
			if err != nil {
				d.setToast("打开远端文件失败：" + sshErrText(err))
				d.invalidate()
				return
			}
			if d.openSFTPEditorWindow(uiID, hostSnap.id, hostName, remote, data, mod, mode) {
				ed := d.sftpEditor
				ed.baseline = sha256.Sum256(data)
				ed.originalHost = hostSnap
				ed.originalGen = gen
			}
		})
	}()
}

// openSFTPEditorWindow 创建自绘窗口与 Scintilla 面板。
func (d *nativeWindow) openSFTPEditorWindow(sessionID int, hostID, hostName, remote string,
	data []byte, modTime time.Time, mode os.FileMode) bool {
	if d == nil {
		return false
	}
	text, enc, bom := decodeRemoteText(data)
	if enc == "" {
		d.setToast("无法无损识别远端文件编码，已停止打开")
		return false
	}
	if d == nil || d.hwnd == 0 || !ensureSFTPEditorClass(d.instance) || !d.ensureEditorLibrary() {
		return false
	}
	if d.sftpEditor != nil {
		d.closeSFTPEditor()
	}
	owner := d.modalOwnerHWND()
	if owner == 0 {
		owner = d.hwnd
	}
	px := d.px
	work := monitorInfo(owner).RcWork
	var mainRect wapi.RECT
	wapi.GetWindowRect(d.hwnd, &mainRect)
	width := min(px(900), max(px(560), work.Right-work.Left-px(32)))
	height := min(px(640), max(px(360), work.Bottom-work.Top-px(32)))
	x := mainRect.Left + (mainRect.Right-mainRect.Left-width)/2
	y := mainRect.Top + (mainRect.Bottom-mainRect.Top-height)/2
	if x < work.Left+px(8) {
		x = work.Left + px(8)
	}
	if y < work.Top+px(8) {
		y = work.Top + px(8)
	}
	prevFocus, _, _ := settingsGetFocus.Call()
	hwnd := wapi.CreateWindowEx(0x00000080, sftpEditorClass, "", 0x80000000|0x04000000,
		x, y, width, height, owner, 0, d.instance, 0)
	if hwnd == 0 {
		return false
	}
	ed := &sftpEditorWindow{
		hwnd: hwnd, owner: owner, prevFocus: prevFocus, d: d,
		encoding: enc, hasBOM: bom, sessionID: sessionID, hostID: hostID, hostName: hostName, remotePath: remote,
		width: width, height: height, modTime: modTime, mode: mode, saveStatus: "已保存",
	}
	d.sftpEditor = ed
	sftpEditorOwners.Store(hwnd, d)
	pane, err := d.editorLib.NewPane(hwnd, text, d.dpi, d.app.settings.EditorDirectWrite, func(editor.Shortcut) bool { return false })
	if err != nil {
		sftpEditorOwners.Delete(hwnd)
		d.sftpEditor = nil
		procDestroyWindow.Call(hwnd)
		return false
	}
	pane.AttachLexerForFilename(remote)
	ed.pane = pane
	sftpEditorPanes.Store(pane.Hwnd(), ed)
	pane.SurfaceColors = func() (uint32, uint32) {
		t := d.activeTheme()
		return t.WorkspaceSurface, t.EditorGutter
	}
	applyScintillaTheme(pane.Hwnd(), d.app.theme.dark)
	pane.ApplyTheme(d.app.theme.dark, d.dpi)
	d.applyPaneAccent(pane)
	editSubclass.Call(pane.Hwnd(), sftpEditorSciCallback, 2, 0)
	d.sftpEditorLayoutPane(ed)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, width, height, px(8))
	preRendered := popupRenderOffscreen(hwnd, width, height, func(mem uintptr) { d.paintSFTPEditor(mem) })
	popupShowFirstFrame(hwnd, x, y, width, height, preRendered, true)
	pane.Show()
	pane.Focus()
	ed.refreshMeta()
	invalidate(hwnd)
	return true
}

func (ed *sftpEditorWindow) contentRect() wapi.RECT {
	px := ed.px
	return box(0, px(38), ed.width, max(1, ed.height-px(38)-px(26)))
}

func (d *nativeWindow) sftpEditorLayoutPane(ed *sftpEditorWindow) {
	if ed == nil || ed.pane == nil {
		return
	}
	r := ed.contentRect()
	if r.Bottom > ed.height || r.Right <= r.Left {
		ed.pane.Hide()
		return
	}
	ed.pane.Resize(r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top)
	ed.pane.Show()
}

func (ed *sftpEditorWindow) focus() {
	if ed != nil && ed.pane != nil && wapi.IsWindow(ed.hwnd) {
		ed.pane.Focus()
		wapi.SetForegroundWindow(ed.hwnd)
	}
}

func (ed *sftpEditorWindow) refreshMeta() {
	if ed == nil || ed.pane == nil {
		return
	}
	line, col := ed.pane.CaretLineCol()
	ed.line, ed.col = line, col
	modified := wapi.SendMessageW(ed.pane.Hwnd(), sciGetModify, 0, 0) != 0
	ed.dirty = modified
}

// paintSFTPEditor 绘制标题栏（host · path + 脏点）与页脚（保存状态/编码/行列）。
func (d *nativeWindow) paintSFTPEditor(dc uintptr) {
	ed := d.sftpEditor
	if ed == nil {
		return
	}
	p, pal, px := d.painter, d.ws(), ed.px
	if ed.localPainter != nil {
		p = *ed.localPainter
	}
	r := box(0, 0, ed.width, ed.height)
	p.fillRect(dc, r, pal.Surface)
	titleH := px(38)
	p.fillRect(dc, box(0, 0, ed.width, titleH), pal.Surface2)
	p.hLine(dc, 0, titleH-1, ed.width, pal.Border)
	enc := ed.encoding
	if ed.hasBOM {
		enc += " BOM"
	}
	title := "[" + enc + "] " + ed.hostName + " · " + ed.remotePath
	titleW := ed.width - px(64)
	p.textLeft(dc, box(px(14), 0, titleW, titleH), p.bodyStrong, pal.Text, title)
	if ed.dirty {
		dotX := min(ed.width-px(56), px(14)+textWidth(dc, p.bodyStrong, title)+px(10))
		p.dot(dc, dotX, titleH/2, px(3), pal.Accent)
	}
	ed.closeRect = box(ed.width-px(36), px(7), px(24), px(24))
	if ed.hoverClose {
		aaFillRoundRect(dc, p, ed.closeRect, px(5), pal.Surface3)
	}
	xr := box(ed.closeRect.Left+px(7), ed.closeRect.Top+px(7), px(10), px(10))
	aaLine(dc, xr.Left, xr.Top, xr.Right, xr.Bottom, pal.Text2, 1.2)
	aaLine(dc, xr.Right, xr.Top, xr.Left, xr.Bottom, pal.Text2, 1.2)

	footH := px(26)
	footTop := ed.height - footH
	p.fillRect(dc, box(0, footTop, ed.width, footH), pal.Surface2)
	p.hLine(dc, 0, footTop, ed.width, pal.Border)
	status := ed.saveStatus
	if status == "" {
		if ed.dirty {
			status = "未保存"
		} else {
			status = "已保存"
		}
	}
	p.textLeft(dc, box(px(12), footTop, ed.width/2, footH), p.status, pal.Text2, status+" · "+enc)
	p.textRight(dc, box(ed.width/2, footTop, ed.width/2-px(12), footH), p.status, pal.Text2,
		fmt.Sprintf("Ln %d, Col %d", max(1, ed.line), max(1, ed.col)))
}

func (d *nativeWindow) sftpEditorSaveWith(force bool) {
	ed := d.sftpEditor
	if ed == nil || ed.pane == nil || ed.saving {
		return
	}
	ed.refreshMeta()
	if !ed.dirty && !force {
		ed.saveStatus = "没有需要保存的修改"
		invalidate(ed.hwnd)
		return
	}
	text := ed.pane.GetText()
	if d.sshLive == nil || ed.hostID == "" {
		// 演示模式：仅更新窗口状态。
		wapi.SendMessageW(ed.pane.Hwnd(), sciSetSavePoint, 0, 0)
		ed.dirty = false
		ed.saving = false
		ed.saveStatus = "已保存"
		invalidate(ed.hwnd)
		return
	}
	host := d.sshHostByID(ed.hostID)
	cur := d.sshSessionByID(ed.sessionID)
	if host == nil || *host != ed.originalHost || cur == nil || cur.gen != ed.originalGen || cur.status != sshConnected || cur.hostID != ed.hostID || d.sshLive == nil {
		ed.saveStatus = "保存失败：会话不可用"
		d.setToast(ed.saveStatus)
		invalidate(ed.hwnd)
		return
	}
	ed.saving = true
	ed.saveStatus = "保存中…"
	invalidate(ed.hwnd)
	hostSnap := *host
	data, encodeErr := encodeRemoteText(text, ed.encoding, ed.hasBOM)
	if encodeErr != nil {
		ed.saving = false
		ed.saveStatus = "保存失败：" + encodeErr.Error()
		invalidate(ed.hwnd)
		return
	}
	baseline := ed.baseline
	remote, mode, mod := ed.remotePath, ed.mode, ed.modTime
	b := d.sshLive
	b.wg.Add(1)
	go func() {
		defer b.wg.Done()
		parent := b.ctx
		if parent == nil {
			parent = context.Background()
		}
		ctx, cancel := context.WithTimeout(parent, sftpManageTimeout)
		defer cancel()
		newMod, newMode, err := b.sftpWriteSmall(ctx, &hostSnap, remote, data, mode, mod, force, baseline)
		d.postToUI(func() {
			if d.sftpEditor != ed {
				return
			}
			ed.saving = false
			if err != nil {
				if errors.Is(err, ssh.ErrSFTPConflict) {
					ed.saveStatus = "远端文件已变化"
					invalidate(ed.hwnd)
					d.showConfirmWith("远端文件已修改",
						"远端文件在编辑期间已被修改：\n"+ed.remotePath+"\n是否覆盖远端修改？", "覆盖", func() {
							if d.sftpEditor == ed {
								d.sftpEditorSaveWith(true)
							}
						})
					if d.confirm.open {
						d.confirm.restoreHwnd = ed.hwnd
					}
					return
				}
				ed.saveStatus = "保存失败：" + sshErrText(err)
				d.setToast(ed.saveStatus)
				invalidate(ed.hwnd)
				return
			}
			ed.baseline = sha256.Sum256(data)
			ed.modTime = newMod
			if newMode != 0 {
				ed.mode = newMode
			}
			if ed.pane.GetText() != text {
				ed.dirty = true
				ed.saveStatus = "已有新的未保存修改"
				invalidate(ed.hwnd)
				return
			}
			ed.dirty = false
			ed.saveStatus = "已保存"
			wapi.SendMessageW(ed.pane.Hwnd(), sciSetSavePoint, 0, 0)
			d.setToast("已保存到远端 " + ed.remotePath)
			invalidate(ed.hwnd)
			d.invalidate()
		})
	}()
}

func (d *nativeWindow) sftpEditorSave() {
	d.sftpEditorSaveWith(false)
}

// sftpEditorRequestClose 关闭前检查未保存修改。
func (d *nativeWindow) sftpEditorRequestClose() {
	ed := d.sftpEditor
	if ed == nil {
		return
	}
	if ed.saving {
		d.setToast("正在保存远端文件，请稍候")
		d.invalidate()
		return
	}
	ed.refreshMeta()
	if ed.dirty {
		d.showConfirmWith("关闭远端编辑器",
			"「"+ed.remotePath+"」有未保存的修改，关闭后本次修改将丢失。", "放弃修改并关闭", func() {
				if d.sftpEditor == ed {
					d.closeSFTPEditor()
				}
			})
		if d.confirm.open {
			d.confirm.restoreHwnd = ed.hwnd
		}
		return
	}
	d.closeSFTPEditor()
}

// closeSFTPEditor 销毁 Scintilla 面板、释放字体/GDI 资源并关闭窗口。
func (d *nativeWindow) closeSFTPEditor() {
	ed := d.sftpEditor
	if ed == nil {
		return
	}
	focusWasHere := wapi.GetForegroundWindow() == ed.hwnd
	var dropped uint64
	if ed.pane != nil {
		if n := ed.pane.TextLength(); n > 0 {
			dropped = uint64(n)
		}
		sftpEditorPanes.Delete(ed.pane.Hwnd())
		ed.pane.Destroy()
		ed.pane = nil
	}
	ed.releaseLocalPainter()
	d.sftpEditor = nil
	sftpEditorOwners.Delete(ed.hwnd)
	if wapi.IsWindow(ed.hwnd) {
		procDestroyWindow.Call(ed.hwnd)
	}
	releasePopupBuffer(ed.hwnd)
	d.memoryDropped(dropped, true)
	if focusWasHere {
		if ed.prevFocus != 0 && wapi.IsWindow(ed.prevFocus) {
			wapi.SetFocus(ed.prevFocus)
		} else if d.hwnd != 0 && wapi.IsWindow(d.hwnd) {
			wapi.SetFocus(d.hwnd)
		}
	}
	d.invalidate()
}

// closeSFTPEditorsForSession 在 SSH 断开/会话关闭时释放该会话的远端编辑器。
func (d *nativeWindow) closeSFTPEditorsForSession(sessionID int) {
	if d.sftpEditor != nil && d.sftpEditor.sessionID == sessionID {
		d.closeSFTPEditor()
	}
}

// sftpEditorUpdate 处理 Scintilla 通知并仅在元数据变化时重绘。
func (d *nativeWindow) sftpEditorUpdate() {
	ed := d.sftpEditor
	if ed == nil {
		return
	}
	oldDirty, oldLine, oldCol := ed.dirty, ed.line, ed.col
	ed.refreshMeta()
	if oldDirty != ed.dirty || oldLine != ed.line || oldCol != ed.col {
		invalidate(ed.hwnd)
	}
}

// sftpEditorProc 窗口过程。
func sftpEditorProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := sftpEditorOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x000F: // WM_PAINT
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil && d.sftpEditor != nil {
			ed := d.sftpEditor
			popupPaintBuffered(hwnd, dc, ed.width, ed.height, func(mem uintptr) {
				d.paintSFTPEditor(mem)
			})
		}
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmDpiChanged:
		if d != nil && d.sftpEditor != nil && d.sftpEditor.hwnd == hwnd {
			ed := d.sftpEditor
			ed.monitorDPI = int32(uint16(wParam))
			ed.refreshScale()
			if ptr := messagePointer[wapi.RECT](lParam); ptr != nil {
				r := *ptr
				if r.Right > r.Left && r.Bottom > r.Top {
					wapi.MoveWindow(hwnd, r.Left, r.Top, r.Right-r.Left, r.Bottom-r.Top, false)
				}
			}
			applyPopupRegion(hwnd, ed.width, ed.height, ed.px(8))
			invalidate(hwnd)
		}
		return 0
	case 0x0005: // WM_SIZE
		if d != nil && d.sftpEditor != nil {
			var rc wapi.RECT
			wapi.GetClientRect(hwnd, &rc)
			if rc.Right > 0 && rc.Bottom > 0 {
				d.sftpEditor.width, d.sftpEditor.height = rc.Right, rc.Bottom
				d.sftpEditorLayoutPane(d.sftpEditor)
				invalidate(hwnd)
			}
		}
		return 0
	case 0x004E: // WM_NOTIFY
		if d != nil {
			d.sftpEditorUpdate()
		}
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if d != nil && d.sftpEditor != nil {
			ed := d.sftpEditor
			hover := inside(ed.closeRect, msgX(lParam), msgY(lParam))
			if hover != ed.hoverClose {
				ed.hoverClose = hover
				invalidate(hwnd)
			}
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if d != nil && d.sftpEditor != nil && inside(d.sftpEditor.closeRect, msgX(lParam), msgY(lParam)) {
			d.sftpEditorRequestClose()
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if d != nil && d.sftpEditor != nil {
			switch wParam {
			case vkEscape:
				d.sftpEditorRequestClose()
				return 0
			case 'S':
				if ctrlDown() {
					d.sftpEditorSave()
					return 0
				}
			}
		}
	case 0x0010: // WM_CLOSE
		if d != nil && d.sftpEditor != nil {
			d.sftpEditorRequestClose()
			return 0
		}
		procDestroyWindow.Call(hwnd)
		return 0
	case 0x0002: // WM_DESTROY
		releasePopupBuffer(hwnd)
		sftpEditorOwners.Delete(hwnd)
		if d != nil && d.sftpEditor != nil && d.sftpEditor.hwnd == hwnd {
			d.sftpEditor.releaseLocalPainter()
			if d.sftpEditor.pane != nil {
				sftpEditorPanes.Delete(d.sftpEditor.pane.Hwnd())
				d.sftpEditor.pane.Destroy()
				d.sftpEditor.pane = nil
			}
			d.sftpEditor = nil
			d.invalidate()
		}
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

var sftpEditorSciCallback = syscall.NewCallback(sftpEditorSciProc)

// sftpEditorSciProc 拦截 Scintilla 的 Ctrl+S / Esc；其余按键交给编辑器默认处理。
func sftpEditorSciProc(hwnd, msg, wParam, lParam, id, ref uintptr) uintptr {
	if v, ok := sftpEditorPanes.Load(hwnd); ok {
		ed, _ := v.(*sftpEditorWindow)
		if ed != nil && ed.d != nil {
			switch msg {
			case 0x0100: // WM_KEYDOWN
				if wParam == vkEscape {
					ed.d.sftpEditorRequestClose()
					return 0
				}
				if wParam == 'S' && ctrlDown() {
					ed.d.sftpEditorSave()
					return 0
				}
			case 0x0102: // WM_CHAR：吞掉 Ctrl+S 产生的控制字符
				if wParam == 19 {
					return 0
				}
			}
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, msg, wParam, lParam)
	return ret
}

// A separately moved editor must never change the owner's DPI or font handles.
func (ed *sftpEditorWindow) px(v int32) int32 {
	if ed.localDPI > 0 {
		return (v*ed.localDPI + 48) / 96
	}
	return ed.d.px(v)
}
func (ed *sftpEditorWindow) releaseLocalPainter() {
	if ed.localPainter != nil {
		ed.localPainter.release()
		ed.localPainter = nil
	}
	ed.localDPI = 0
}
func (ed *sftpEditorWindow) refreshScale() {
	d := ed.d
	dpi := d.dpi
	if ed.monitorDPI > 0 {
		scale := d.app.settings.UIScale
		if scale <= 0 {
			scale = 100
		}
		dpi = max(96, (ed.monitorDPI*int32(scale)+50)/100)
	}
	ed.releaseLocalPainter()
	if dpi != d.dpi {
		p := newNativePainterWithQuality(dpi, d.app.theme, d.painter.fontQuality)
		ed.localPainter = &p
		ed.localDPI = dpi
	}
	if ed.pane != nil {
		ed.pane.ApplyTheme(d.app.theme.dark, dpi)
		d.applyPaneAccent(ed.pane)
		d.sftpEditorLayoutPane(ed)
	}
	ed.closeRect = box(ed.width-ed.px(36), ed.px(7), ed.px(24), ed.px(24))
	invalidate(ed.hwnd)
}
