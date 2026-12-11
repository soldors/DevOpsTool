package main

// D56 · 结果长值：原值查看与复制，保留 NULL 与空串区别。
//
// 设计：结果快照新增 nulls（与 rows 平行），显式记录单元格是否为数据库 NULL，
// 从而区分 NULL（显示/复制为 "NULL" 标记）与空串（显示/复制为 ""）。
// - 显示层：格内 NULL 用 Muted 色显示 "NULL"，空串显示空白。
// - 复制/原值：cellOriginal 返回 (原值, 是否NULL)；行原值以 \t 连接，NULL→"NULL"，空串→""。
// - 排序/导出：统一走 cellText(res,row,key)；NULL 作为最小值参与排序；导出写原值
//   （NULL 写空、空串写空——导出文件不携带标记，但排序/筛选口径与显示一致）。
//
// 渲染走可视行，键盘用上下键移动选中行、Ctrl+C 复制选中行原值，无新 SQL 执行。

import (
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

// nullMarker 是 NULL 在界面与复制文本中的显式标记。
const nullMarker = "NULL"

// isNull 判断某行某列是否为 NULL。
func (r *resultSnapshot) isNull(rowIdx int, key string) bool {
	if r == nil || rowIdx < 0 || rowIdx >= len(r.nulls) {
		return false
	}
	return r.nulls[rowIdx][key]
}

// cellText 返回单元格用于显示/排序/导出的文本（NULL 返回空串，供排序/导出口径统一）。
func cellText(r *resultSnapshot, rowIdx int, key string) string {
	if r.isNull(rowIdx, key) {
		return ""
	}
	if rowIdx < 0 || rowIdx >= len(r.rows) {
		return ""
	}
	return r.rows[rowIdx][key]
}

// cellOriginal 返回单元格原值用于“原值查看/复制”：
// display 为 NULL 时返回 "NULL" 标记，isNull 为 true；空串返回 ""，isNull 为 false。
func cellOriginal(r *resultSnapshot, rowIdx int, key string) (display string, isNull bool) {
	if r.isNull(rowIdx, key) {
		return nullMarker, true
	}
	if rowIdx < 0 || rowIdx >= len(r.rows) {
		return "", false
	}
	return r.rows[rowIdx][key], false
}

// rowOriginal 返回整行原值文本（\t 连接），NULL 用 "NULL" 标记、空串保留为空，二者可区分。
func rowOriginal(r *resultSnapshot, rowIdx int, cols []column) string {
	parts := make([]string, len(cols))
	for i, c := range cols {
		parts[i], _ = cellOriginal(r, rowIdx, c.key)
	}
	return strings.Join(parts, "\t")
}

// ---------- 剪贴板 ----------

var (
	user32clip           = syscall.NewLazyDLL("user32.dll")
	procOpenClipboard    = user32clip.NewProc("OpenClipboard")
	procCloseClipboard   = user32clip.NewProc("CloseClipboard")
	procEmptyClipboard   = user32clip.NewProc("EmptyClipboard")
	procSetClipboardData = user32clip.NewProc("SetClipboardData")
	procGetClipboardData = user32clip.NewProc("GetClipboardData")
	kernel32clip         = syscall.NewLazyDLL("kernel32.dll")
	procGlobalAlloc      = kernel32clip.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32clip.NewProc("GlobalLock")
	procGlobalSize       = kernel32clip.NewProc("GlobalSize")
	procGlobalUnlock     = kernel32clip.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32clip.NewProc("GlobalFree")
	procRtlMoveMemory    = kernel32clip.NewProc("RtlMoveMemory")
)

const cfUnicodeText = 13

// setClipboardText 把文本写入 Windows 剪贴板（UTF-16）。失败返回 false。
// 内存所有权：任一失败分支释放临时 HGLOBAL；SetClipboardData 成功后归系统所有。
func setClipboardText(owner uintptr, text string) bool {
	opened := false
	for attempt := 0; attempt < 5; attempt++ {
		if r, _, _ := procOpenClipboard.Call(owner); r != 0 {
			opened = true
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !opened {
		return false
	}
	defer procCloseClipboard.Call()
	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		return false
	}
	utf16 := append(utf16.Encode([]rune(text)), 0)
	n := len(utf16) * 2
	h, _, _ := procGlobalAlloc.Call(0x0042 /*GMEM_MOVEABLE|GMEM_ZEROINIT*/, uintptr(n))
	if h == 0 {
		return false
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		procGlobalFree.Call(h) // 锁定失败：释放临时块
		return false
	}
	procRtlMoveMemory.Call(ptr, uintptr(unsafe.Pointer(&utf16[0])), uintptr(n))
	// 规范要求 SetClipboardData 之前解锁。
	procGlobalUnlock.Call(h)
	if r, _, _ := procSetClipboardData.Call(cfUnicodeText, h); r == 0 {
		procGlobalFree.Call(h) // 移交失败：释放临时块
		return false
	}
	return true
}

// onResultRowKey 在活动结果表中移动选中行。
func (d *nativeWindow) onResultRowKey(vk uintptr) bool {
	s := d.app.currentSession()
	if d.app.module != moduleSQL || s == nil || s.result == nil || s.result.status != statusDone ||
		s.view.resultTab != 0 || d.connPicker.open || d.queryClosePrompt || d.popup != 0 || d.inputTarget().field.kind != "" {
		return false
	}
	if focus, ok := d.hits.focusRect(d.focusIndex); ok {
		switch focus.action.kind {
		case "result-grid", "row", "result-copy-row", "cell", "grid-row":
		default:
			return false
		}
	}
	order := visibleRowOrder(s.result, s.view)
	if len(order) == 0 {
		return false
	}
	sel := s.view.selected
	if sel < 0 {
		sel = 0
	} else if vk == vkDown {
		if sel < len(order)-1 {
			sel++
		}
	} else if vk == vkUp {
		if sel > 0 {
			sel--
		}
	}
	s.view.selected = min(sel, len(order)-1)
	s.view.selSnapshot = s.result
	d.invalidate()
	return true
}
