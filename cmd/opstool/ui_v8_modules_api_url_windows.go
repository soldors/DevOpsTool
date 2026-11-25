package main

import "github.com/twgh/xcgui/wapi"

// V802 · G561–G590 API URL 定位编辑（补齐 v7 G423）。
//
// 光标模型：apiState.urlCaret（rune 下标，int32 存储）+ urlView（可见窗口起始
// rune）。光标随工作稿（apiWorkingDraft）按请求 ID 保存/恢复（R02 身份）。
// 点击映射：按 GDI 字形宽度把鼠标 x 映射到最近 UTF-8 rune 边界（G564/G566）。
// 打字/IME：在光标处插入；退格删除光标前一 rune（G568/G576）。
// Home/End/左右键移动（G567），参数写回后夹取（G574），窄面板横滚（G570）。

// urlRunes 返回 URL 的 rune 切片。
func urlRunes(u string) []rune { return []rune(u) }

// clampCaretInt 把光标夹取到 [0, rune 数]。
func clampCaretInt(u string, caret int) int {
	n := len([]rune(u))
	if caret < 0 {
		return 0
	}
	if caret > n {
		return n
	}
	return caret
}

// apiURLInsertAt 在光标处插入文本并推进光标（rune 安全）。
func apiURLInsertAt(a *apiState, text string) {
	runes := urlRunes(a.url)
	caret := clampCaretInt(a.url, int(a.urlCaret))
	ins := []rune(text)
	out := make([]rune, 0, len(runes)+len(ins))
	out = append(out, runes[:caret]...)
	out = append(out, ins...)
	out = append(out, runes[caret:]...)
	a.url = string(out)
	a.urlCaret = int32(caret + len(ins))
}

// apiURLDeleteBefore 删除光标前一 rune（退格）。
func apiURLDeleteBefore(a *apiState) {
	runes := urlRunes(a.url)
	caret := clampCaretInt(a.url, int(a.urlCaret))
	if caret == 0 {
		return
	}
	out := make([]rune, 0, len(runes))
	out = append(out, runes[:caret-1]...)
	out = append(out, runes[caret:]...)
	a.url = string(out)
	a.urlCaret = int32(caret - 1)
}

// apiURLDeleteAt 删除光标处 rune（Delete 键语义）。
func apiURLDeleteAt(a *apiState) {
	runes := urlRunes(a.url)
	caret := clampCaretInt(a.url, int(a.urlCaret))
	if caret >= len(runes) {
		return
	}
	out := make([]rune, 0, len(runes))
	out = append(out, runes[:caret]...)
	out = append(out, runes[caret+1:]...)
	a.url = string(out)
}

// apiURLCaretMove 左右移动光标（delta<0 左，>0 右），G567。
func apiURLCaretMove(a *apiState, delta int) {
	a.urlCaret = int32(clampCaretInt(a.url, int(a.urlCaret)+delta))
}

// apiURLCaretHome / apiURLCaretEnd：Home/End（G567）。
func apiURLCaretHome(a *apiState) { a.urlCaret = 0 }

func apiURLCaretEnd(a *apiState) { a.urlCaret = int32(len([]rune(a.url))) }

// urlCaretX 计算光标的像素 x（相对文本原点；同字体同 DPI，G571）。
func urlCaretX(dc uintptr, font uintptr, u string, caret int) int32 {
	runes := []rune(u)
	if caret > len(runes) {
		caret = len(runes)
	}
	if caret < 0 {
		caret = 0
	}
	return textWidth(dc, font, string(runes[:caret]))
}

// urlCaretFromX 把鼠标 x 映射到最近 rune 边界（G564/G566）。
func urlCaretFromX(dc uintptr, font uintptr, u string, relX int32) int {
	runes := []rune(u)
	caret, prevDist := 0, int64(1<<62)
	for i := 0; i <= len(runes); i++ {
		w := int64(textWidth(dc, font, string(runes[:i])))
		d := int64(relX) - w
		if d < 0 {
			d = -d
		}
		if d < prevDist {
			prevDist, caret = d, i
		} else if i > 0 && w > int64(relX) {
			break
		}
	}
	return caret
}

// clampCaretAfterURLRewrite 参数/转义写回改写 URL 后夹取光标（G574）。
func clampCaretAfterURLRewrite(a *apiState) {
	newRunes := len([]rune(a.url))
	if a.urlCaret > int32(newRunes) {
		a.urlCaret = int32(newRunes)
	}
	if a.urlCaret < 0 {
		a.urlCaret = 0
	}
	a.urlView = min(max(a.urlView, 0), int32(newRunes))
}

// apiURLIsRuneBoundary UTF-8 rune 边界判定（G567 辅助）。
func apiURLIsRuneBoundary(u string, byteIdx int) bool {
	if byteIdx <= 0 || byteIdx >= len(u) {
		return true
	}
	return u[byteIdx]&0xC0 != 0x80
}

// fitRunes 计算字符串在 maxW 宽度内可完整显示的 rune 数（二分）。
func fitRunes(dc uintptr, font uintptr, s string, maxW int32) int {
	runes := []rune(s)
	if textWidth(dc, font, s) <= maxW {
		return len(runes)
	}
	lo, hi := 0, len(runes)
	for lo < hi {
		mid := (lo + hi + 1) / 2
		if textWidth(dc, font, string(runes[:mid])) <= maxW {
			lo = mid
		} else {
			hi = mid - 1
		}
	}
	return lo
}

type apiURLGeometry struct {
	url, text string
	start     int
	rect      wapi.RECT
}

func (d *nativeWindow) measureAPIURL(dc uintptr, rect wapi.RECT) apiURLGeometry {
	a := &d.app.api
	clampCaretAfterURLRewrite(a)
	runes := []rune(a.url)
	caret := int(a.urlCaret)
	start := int(a.urlView)
	width := max(0, rect.Right-rect.Left-d.px(2))
	font := d.painter.code
	fitStart := func(end int) int {
		lo, hi := 0, end
		for lo < hi {
			mid := (lo + hi) / 2
			if textWidth(dc, font, string(runes[mid:end])) <= width {
				hi = mid
			} else {
				lo = mid + 1
			}
		}
		return lo
	}
	if a.editField == "url" {
		start = min(start, caret)
		if textWidth(dc, font, string(runes[start:caret])) > width {
			start = fitStart(caret)
		}
	}
	if start > 0 && textWidth(dc, font, string(runes[start:])) < width {
		start = min(start, fitStart(len(runes)))
	}
	a.urlView = int32(start)
	remaining := string(runes[start:])
	n := fitRunes(dc, font, remaining, width)
	return apiURLGeometry{url: a.url, text: string(runes[start : start+n]), start: start, rect: rect}
}

func (d *nativeWindow) apiURLEditEnter() {
	d.app.api.editField = "url"
	d.invalidate()
}

// apiURLEnterSend 在 URL 编辑态触发发送（G3435 修后：真实键盘的 Return 经
// WM_KEYDOWN 与 WM_CHAR 双通道到达，此处统一接线；修前仅聚焦、回环零出站）。
func (d *nativeWindow) apiURLEnterSend() bool {
	if d.app.module != moduleAPI || d.app.api.authModal {
		return false
	}
	h, ok := d.hits.focusRect(d.focusIndex)
	if !ok || h.action.kind != "api-url" || d.app.api.editField != "url" {
		return false
	}
	d.sendAPI()
	return true
}

func (d *nativeWindow) apiURLEditAt(x, y int32) {
	d.apiURLEditEnter()
	g := d.apiURL
	if g.url != d.app.api.url || !inside(g.rect, max(g.rect.Left, min(x, g.rect.Right-1)), y) {
		return
	}
	dc, _, _ := getDC.Call(d.hwnd)
	if dc == 0 {
		return
	}
	defer releaseDC.Call(d.hwnd, dc)
	offset := urlCaretFromX(dc, d.painter.code, g.text, x-g.rect.Left)
	d.app.api.urlCaret = int32(g.start + offset)
}

func (d *nativeWindow) apiURLKeyDown(key uintptr) bool {
	if d.app.module != moduleAPI || d.app.api.authModal {
		return false
	}
	h, ok := d.hits.focusRect(d.focusIndex)
	if !ok || h.action.kind != "api-url" {
		return false
	}
	a := &d.app.api
	switch key {
	case vkLeft:
		apiURLCaretMove(a, -1)
	case vkRight:
		apiURLCaretMove(a, 1)
	case vkHome:
		apiURLCaretHome(a)
	case vkEnd:
		apiURLCaretEnd(a)
	case vkDelete:
		apiURLDeleteAt(a)
	case vkReturn:
		// G3435：URL 编辑态 Enter 触发发送（修前仅聚焦、回环零出站）。
		// 未编辑态返回 false 交回派发链聚焦；WM_CHAR 通道不处理，防一次按键双发。
		if d.apiURLEnterSend() {
			return true
		}
		return false
	default:
		return false
	}
	d.apiURLEditEnter()
	return true
}
