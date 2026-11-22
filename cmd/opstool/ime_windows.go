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
	wmImeSetContext       = 0x0281
	wmImeStartComposition = 0x010D
	wmImeComposition      = 0x010F
	wmImeEndComposition   = 0x010E
	gcsCompStr            = 0x0008
	gcsResultStr          = 0x0800
	gcsCursorPos          = 0x0080

	imeScsSetCandPos = 0x0002
)

var (
	imm32                        = syscall.NewLazyDLL("imm32.dll")
	procImmGetContext            = imm32.NewProc("ImmGetContext")
	procImmReleaseContext        = imm32.NewProc("ImmReleaseContext")
	procImmGetCompositionStringW = imm32.NewProc("ImmGetCompositionStringW")
	procImmSetCompositionWindow  = imm32.NewProc("ImmSetCompositionWindow")
)

// imeState 保存当前组合态（仅 UI 线程访问）。
type imeState struct {
	active bool
	comp   string // 组合中的临时串（GCS_COMPSTR）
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
	switch msg {
	case wmImeSetContext:
		// 默认交给系统创建/管理上下文；组合窗口位置在 COMPOSITION 时更新。
		return false
	case wmImeStartComposition:
		d.ime.active = true
		d.ime.comp = ""
		d.invalidate()
		return true
	case wmImeComposition:
		// lParam 位标记：GCS_COMPSTR 组合串、GCS_RESULTSTR 结果串。
		flags := lParam
		var committed string
		if flags&gcsResultStr != 0 {
			result := d.imeReadString(gcsResultStr)
			_, committed = imeCompose(d.ime.comp, result, "commit")
		}
		if flags&gcsCompStr != 0 {
			comp := d.imeReadString(gcsCompStr)
			d.ime.comp, _ = imeCompose(d.ime.comp, comp, "update")
		} else if flags&gcsResultStr != 0 {
			d.ime.comp = ""
		}
		if committed != "" {
			d.applyTextToFocus(committed)
		}
		d.positionCompositionWindow()
		d.invalidate()
		return true
	case wmImeEndComposition:
		d.ime.active = false
		d.ime.comp = ""
		d.invalidate()
		return true
	}
	return false
}

// imeReadString 读取当前 IME 上下文的指定串（GCS_COMPSTR/GCS_RESULTSTR）。
func (d *nativeWindow) imeReadString(gcs uintptr) string {
	himc, _, _ := procImmGetContext.Call(d.hwnd)
	if himc == 0 {
		return ""
	}
	defer procImmReleaseContext.Call(d.hwnd, himc)
	n, _, _ := procImmGetCompositionStringW.Call(himc, gcs, 0, 0)
	if int32(n) <= 0 {
		return ""
	}
	buf := make([]uint16, int(n)/2+1)
	procImmGetCompositionStringW.Call(himc, gcs, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)*2))
	// 去掉可能的尾部 0。
	length := int(n) / 2
	if length > len(buf) {
		length = len(buf)
	}
	r := make([]rune, 0, length)
	for i := 0; i < length; i++ {
		if buf[i] == 0 {
			break
		}
		r = append(r, rune(buf[i]))
	}
	return string(r)
}

// positionCompositionWindow 把 IME 组合窗口移到当前聚焦文本框附近（光标处）。
func (d *nativeWindow) positionCompositionWindow() {
	if d.ime.comp == "" {
		return
	}
	r, ok := d.hits.focusRect(d.focusIndex)
	if !ok {
		return
	}
	himc, _, _ := procImmGetContext.Call(d.hwnd)
	if himc == 0 {
		return
	}
	defer procImmReleaseContext.Call(d.hwnd, himc)
	type point struct{ X, Y int32 }
	type compositionForm struct {
		dwStyle      uint32
		ptCurrentPos point
		rcArea       [4]int32
	}
	var cf compositionForm
	// CFS_POINT = 0x0002
	cf.dwStyle = 0x0002
	cf.ptCurrentPos = point{X: r.rect.Left + 2, Y: r.rect.Bottom}
	procImmSetCompositionWindow.Call(himc, uintptr(unsafe.Pointer(&cf)))
}

// compositionDisplay 返回聚焦字段应显示的“值 + 组合临时串”（供绘制层使用）。
func (d *nativeWindow) compositionDisplay(base string) string {
	if d.ime.active && d.ime.comp != "" {
		return base + d.ime.comp
	}
	return base
}
