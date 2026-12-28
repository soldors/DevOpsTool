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
	"strconv"
	"strings"
	"syscall"
	"time"

	"unicode/utf16"
	"unsafe"
)

// nullMarker 是 NULL 在界面与复制文本中的显式标记。
const nullMarker = "NULL"

// 实时查询直接读取原始单元格。演示数据沿用有名称的列键。
func (r *resultSnapshot) rowCount() int {
	if r == nil {
		return 0
	}
	if r.raw != nil && r.rows == nil {
		return len(r.raw.Rows)
	}
	return len(r.rows)
}
func cellOriginal(r *resultSnapshot, row int, key string) (string, bool) {
	if row < 0 || row >= r.rowCount() {
		return "", false
	}
	if r.raw != nil && r.rows == nil {
		col, err := strconv.Atoi(key)
		if err != nil || col < 0 || col >= len(r.raw.Rows[row]) {
			return "", false
		}
		c := r.raw.Rows[row][col]
		if c.Value == nil {
			return nullMarker, true
		}
		return c.Text, false
	}
	if row < len(r.nulls) && r.nulls[row][key] {
		return nullMarker, true
	}
	return r.rows[row][key], false
}
func (r *resultSnapshot) isNull(row int, key string) bool {
	_, null := cellOriginal(r, row, key)
	return null
}
func cellText(r *resultSnapshot, row int, key string) string {
	text, null := cellOriginal(r, row, key)
	if null {
		return ""
	}
	return text
}
func (r *resultSnapshot) displayText(row int, key string) string {
	text, _ := cellOriginal(r, row, key)
	return text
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
	// 与异步路径一致只重试获取：外部剪贴板监听/RDP 短暂占用不应导致同步复制立即失败。
	opened := retryClipboard(func() bool { return openTextClipboard(owner) }, time.Sleep)
	if !opened {
		return false
	}
	defer closeTextClipboard()
	return writeOpenClipboard(text)
}

func writeOpenClipboard(text string) bool {
	if isolatedClipboard != nil {
		isolatedClipboard.text = text
		return true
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
	if r, _, _ := procEmptyClipboard.Call(); r == 0 {
		procGlobalFree.Call(h)
		return false
	}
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
	order := visibleRowOrder(s.result.active(), s.view)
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
	s.view.selSnapshot = s.result.active()
	d.invalidate()
	return true
}
