package main

// D52 · 原生文本输入：IME 组合态。
//
// 目标：让 URL、请求头、正文、主机、用户等自绘文本字段能正确处理中文 IME
// 的组合、提交与取消，并与直接键盘输入走同一条 applyTextToFocus 路径。
//
// 实现要点：
//   - 主窗 WndProc 处理 WM_IME_STARTCOMPOSITION / WM_IME_COMPOSITION /
//     WM_IME_ENDCOMPOSITION / WM_IME_SETCONTEXT。
//   - 组合中（GCS_COMPSTR）把临时串存到 ime.comp，用于在聚焦字段内绘制组合下划线，
//     不写入真实值；提交（GCS_RESULTSTR）时把结果串追加到聚焦字段。
//   - 取消组合（Esc/焦点变化）不改变字段值。
//   - 由于本机无真实 IME，组合/提交流程用纯函数 imeCompose 覆盖，真实组合按待实机记录。
//
// 运行：go test ./cmd/opstool/ -run 'TestD52'

import (
	"syscall"
	"unsafe"
)

const (
	wmImeChar             = 0x0286
	wmImeSetContext       = 0x0281
	wmImeStartComposition = 0x010D
	wmImeComposition      = 0x010F
	wmImeEndComposition   = 0x010E
	gcsCompStr            = 0x0008
	gcsResultStr          = 0x0800
	gcsCursorPos          = 0x0080
)

var (
	imm32                        = syscall.NewLazyDLL("imm32.dll")
	procImmNotifyIME             = imm32.NewProc("ImmNotifyIME")
	procImmGetContext            = imm32.NewProc("ImmGetContext")
	procImmReleaseContext        = imm32.NewProc("ImmReleaseContext")
	procImmGetCompositionStringW = imm32.NewProc("ImmGetCompositionStringW")
	procImmSetCompositionWindow  = imm32.NewProc("ImmSetCompositionWindow")
)

// imeState 保存当前组合态（仅 UI 线程访问）。
type imeState struct {
	active     bool
	source     uintptr
	charEcho   []uint16
	ended      bool
	canceled   bool
	comp       string // 组合中的临时串（GCS_COMPSTR）
	target     composeTarget
	echo       []uint16
	high       uint16
	highTarget composeTarget
}

// imeCompose 是组合态的纯逻辑核心，便于单测（不依赖真实输入法）。
// 输入：当前组合临时串 cur、本次事件文本 next、事件类型 kind。
// kind: "update" 组合更新（替换临时串）；"commit" 提交（返回要写入字段的文本）；
//
//	"cancel" 取消（不写入）。返回新的临时串与待提交文本。
func imeCompose(cur, next, kind string) (newComp, committed string) {
	switch kind {
	case "update":
		return next, ""
	case "commit":
		// 提交优先使用 result；若 result 为空则回退到当前临时串（部分输入法表现）。
		if next != "" {
			return "", next
		}
		return "", cur
	case "cancel":
		return "", ""
	}
	return cur, ""
}

// handleIME 处理 IME 消息。返回 true 表示消息已消费（不再交给 DefWindowProc 前的默认处理）。
func (d *nativeWindow) handleIME(msg uint32, wParam, lParam uintptr) bool {
	return d.handleIMEWindow(d.hwnd, msg, wParam, lParam)
}

func (d *nativeWindow) handleIMEWindow(hwnd uintptr, msg uint32, wParam, lParam uintptr) bool {
	im := &d.ime
	if msg != wmImeStartComposition && im.source != 0 && hwnd != im.source {
		return false
	}
	switch msg {
	case wmImeSetContext:
		if wParam == 0 {
			d.cancelInputComposition()
		}
	case wmImeStartComposition:
		if !d.beginInputComposition() {
			return false
		}
		im.source = hwnd
		d.positionCompositionWindow()
	case wmImeComposition:
		if im.target.field.kind == "" {
			if !d.beginInputComposition() {
				return false
			}
			im.source = hwnd
		}
		if im.canceled || im.target != d.inputTarget() {
			d.cancelInputComposition()
			return true
		}
		if lParam == 0 {
			d.cancelInputComposition()
			return true
		}
		if lParam&gcsResultStr != 0 {
			result := d.imeReadString(gcsResultStr)
			if result != "" {
				d.applyIMECommit(result)
			}
		}
		if lParam&gcsCompStr != 0 && !im.ended && im.target == d.inputTarget() {
			im.comp = d.imeReadString(gcsCompStr)
			im.active = im.comp != "" || lParam&gcsResultStr == 0
		}
		if im.active {
			d.positionCompositionWindow()
		}
	case wmImeChar:
		if consumeIMEEcho(&im.echo, wParam) {
			return true
		}
		if im.target.field.kind != "" && (im.canceled || im.target != d.inputTarget()) {
			d.cancelInputComposition()
			return true
		}
		// Some IMEs send only WM_IME_CHAR. Consume it here so DefWindowProc
		// cannot translate the same UTF-16 unit a second time.
		if d.inputTarget().field.kind == "" {
			return false
		}
		im.active = false
		im.comp = ""
		if len(im.charEcho) >= 256 {
			im.charEcho = nil
		}
		im.charEcho = append(im.charEcho, uint16(wParam))
		d.dispatchChar(wParam)
		return true
	case wmImeEndComposition:
		if im.target.field.kind == "" {
			return false
		}
		im.active, im.comp, im.ended = false, "", true
	default:
		return false
	}
	d.invalidate()
	return msg != wmImeSetContext
}

func consumeIMEEcho(queue *[]uint16, key uintptr) bool {
	if len(*queue) > 0 && (*queue)[0] == uint16(key) {
		*queue = (*queue)[1:]
		return true
	}
	*queue = nil
	return false
}

func (d *nativeWindow) imeWindow() uintptr {
	if d.ime.source != 0 {
		return d.ime.source
	}
	return d.hwnd
}

func cancelNativeIME(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	if himc, _, _ := procImmGetContext.Call(hwnd); himc != 0 {
		procImmNotifyIME.Call(himc, 0x15, 4, 0)
		procImmReleaseContext.Call(hwnd, himc)
	}
}

func (d *nativeWindow) cancelInputComposition() {
	active := d.ime.active
	d.ime.active, d.ime.comp, d.ime.high, d.ime.ended = false, "", 0, true
	if active {
		d.ime.canceled = true
		cancelNativeIME(d.imeWindow())
		d.invalidate()
	}
}

// imeReadString 读取当前 IME 上下文的指定串（GCS_COMPSTR/GCS_RESULTSTR）。
func (d *nativeWindow) imeReadString(gcs uintptr) string {
	himc, _, _ := procImmGetContext.Call(d.imeWindow())
	if himc == 0 {
		return ""
	}
	defer procImmReleaseContext.Call(d.imeWindow(), himc)
	n, _, _ := procImmGetCompositionStringW.Call(himc, gcs, 0, 0)
	if int32(n) <= 0 {
		return ""
	}
	buf := make([]uint16, int(n)/2+1)
	read, _, _ := procImmGetCompositionStringW.Call(himc, gcs, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2))
	if int32(read) <= 0 || read%2 != 0 || read/2 > uintptr(len(buf)) {
		return ""
	}
	return decodeIMEText(buf[:read/2])
}

// positionCompositionWindow 把 IME 组合窗口移到当前聚焦文本框附近（光标处）。
func (d *nativeWindow) positionCompositionWindow() {
	if !d.ime.active || d.hwnd == 0 {
		return
	}
	if d.ime.target.field.kind == "ssh-term-focus" {
		d.sshTermCaretsAnchor()
		return
	}
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok {
		return
	}
	himc, _, _ := procImmGetContext.Call(d.imeWindow())
	if himc == 0 {
		return
	}
	defer procImmReleaseContext.Call(d.imeWindow(), himc)
	type point struct{ X, Y int32 }
	type compositionForm struct {
		dwStyle      uint32
		ptCurrentPos point
		rcArea       [4]int32
	}
	var cf compositionForm
	// CFS_POINT = 0x0002
	cf.dwStyle = 0x0002
	x, y := r.rect.Left+d.px(8), r.rect.Bottom
	dc, _, _ := procGetDC.Call(d.hwnd)
	if dc != 0 {
		defer procReleaseDC.Call(d.hwnd, dc)
		switch r.action.kind {
		case "api-body":
			e := d.app.api.editor()
			for i, line := range e.rows {
				if e.pos >= line.start && e.pos <= line.start+len(line.text) {
					x = e.area.Left + textWidth(dc, d.painter.code, line.text[:e.pos-line.start])
					y = e.area.Top + int32(i+1)*d.px(18)
				}
			}
		case "api-url":
			g := d.apiURL
			if g.url == d.app.api.url {
				x = g.rect.Left + urlCaretX(dc, d.painter.code, g.text, int(d.app.api.urlCaret)-g.start)
			}
		case "sql-obj-search":
			if d.objectSearch.field == r.rect && d.objectSearch.caret.Bottom > d.objectSearch.caret.Top {
				x = d.objectSearch.caret.Left
			} else {
				x = r.rect.Left + d.px(28) + textWidth(dc, d.painter.table, d.app.sidebarFilter)
			}
		case "sql-find-input":
			x = r.rect.Left + d.px(6) + textWidth(dc, d.painter.body, d.find.query+d.ime.comp) + d.px(1)
			x = min(x, r.rect.Right-d.px(4))
		case "api-resp-find":
			x = r.rect.Left + d.px(28) + textWidth(dc, d.painter.status, d.app.api.respFindQuery)
		case "filter":
			if s := d.app.currentSession(); s != nil {
				x = r.rect.Left + d.px(28) + textWidth(dc, d.painter.table, s.view.filter)
			}
		}
	}
	cf.ptCurrentPos = point{X: min(x, r.rect.Right-1), Y: min(y, r.rect.Bottom)}
	if d.imeWindow() == d.findBarHwnd && d.findBarHwnd != 0 {
		cf.ptCurrentPos.X -= d.layout.findBar.Left
		cf.ptCurrentPos.Y -= d.layout.findBar.Top
	}
	procImmSetCompositionWindow.Call(himc, uintptr(unsafe.Pointer(&cf)))
}

// compositionText returns the uncommitted display text for its original field.
func (d *nativeWindow) compositionText(kind string) string {
	if !d.ime.active || d.ime.target.field.kind != kind {
		return ""
	}
	// During painting the hit registry may still be empty or belong to a child.
	t := d.ime.target
	if t.field == d.paintFocusAction && t.module == d.app.module {
		switch kind {
		case "api-body", "api-url":
			if t.apiView == d.app.api.viewID {
				return d.ime.comp
			}
			return ""
		case "sql-find-input":
			if d.find.open && t.sqlID == d.sessionID() {
				return d.ime.comp
			}
			return ""
		}
	}
	if t == d.inputTarget() {
		return d.ime.comp
	}
	return ""
}
