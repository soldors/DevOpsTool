package main

// context_menu_windows.go · 全应用统一自绘右键菜单（编辑器 / 结果集 / 标签栏）。

import (
	"fmt"
	"strings"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/editor"
)

var isClipboardFormatAvailable = user32.NewProc("IsClipboardFormatAvailable")

func clipboardHasText() bool {
	r, _, _ := isClipboardFormatAvailable.Call(13) // CF_UNICODETEXT
	return r != 0
}

// showEditorContextMenu 编辑器右键菜单（禁用 Scintilla 原生菜单后接管）。
func (d *nativeWindow) showEditorContextMenu(pane *editor.Pane, x, y int32, inSelection bool) {
	if pane == nil {
		return
	}
	s := d.app.currentSession()
	screen := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(pane.Hwnd(), &screen)
	start, end := pane.Selection()
	hasSel := start != end
	runLabel := "执行当前 / 选中语句"
	if inSelection || hasSel {
		runLabel = "执行选中 SQL"
	}
	canRun := s != nil && s.assetID != ""
	items := []explorerMenuEntry{
		{label: runLabel, kind: "ed-run", shortcut: "F5", disabled: !canRun},
		{label: "格式化 SQL", kind: "ed-format", shortcut: "Shift+Alt+F"},
		{label: "切换行注释", kind: "ed-comment", shortcut: "Ctrl+/"},
		{sep: true},
		{label: "撤销", kind: "ed-undo", shortcut: "Ctrl+Z", disabled: !pane.CanUndo()},
		{label: "重做", kind: "ed-redo", shortcut: "Ctrl+Y", disabled: !pane.CanRedo()},
		{sep: true},
		{label: "剪切", kind: "ed-cut", shortcut: "Ctrl+X", disabled: !hasSel},
		{label: "复制", kind: "ed-copy", shortcut: "Ctrl+C", disabled: !hasSel},
		{label: "粘贴", kind: "ed-paste", shortcut: "Ctrl+V", disabled: !clipboardHasText()},
		{label: "全选", kind: "ed-selectall", shortcut: "Ctrl+A"},
		{sep: true},
		{label: "查找 / 替换", kind: "ed-find", shortcut: "Ctrl+F"},
		{label: "保存为片段…", kind: "ed-save-snippet"},
	}
	d.openContextMenu(items, screen.X, screen.Y, func(kind string) {
		if d.app.currentSession() != s {
			return
		}
		switch kind {
		case "ed-run":
			d.shortcut(editor.RunQuery)
		case "ed-format":
			d.shortcut(editor.FormatQuery)
		case "ed-comment":
			d.toggleLineComment(pane)
		case "ed-undo":
			pane.Undo()
		case "ed-redo":
			pane.Redo()
		case "ed-cut":
			pane.Cut()
		case "ed-copy":
			pane.Copy()
		case "ed-paste":
			pane.Paste()
		case "ed-selectall":
			pane.SelectAllText()
		case "ed-find":
			d.shortcut(editor.Find)
		case "ed-save-snippet":
			d.saveCurrentSnippet()
		}
	})
}

// toggleLineComment 在选中行前切换 "-- " 行注释。
func (d *nativeWindow) toggleLineComment(pane *editor.Pane) {
	if pane == nil {
		return
	}
	text := pane.GetText()
	start, end := pane.Selection()
	if start == end {
		lineStart := strings.LastIndexByte(text[:min(start, len(text))], '\n') + 1
		if lineEnd := strings.IndexByte(text[start:], '\n'); lineEnd >= 0 {
			end = start + lineEnd
		} else {
			end = len(text)
		}
		start = lineStart
	}
	if start < 0 || end > len(text) || start >= end {
		return
	}
	block := text[start:end]
	lines := strings.Split(block, "\n")
	allCommented := true
	for _, line := range lines {
		if strings.TrimSpace(line) != "" && !strings.HasPrefix(strings.TrimLeft(line, " \t"), "--") {
			allCommented = false
			break
		}
	}
	for i, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if allCommented {
			if idx := strings.Index(line, "-- "); idx >= 0 {
				lines[i] = line[:idx] + line[idx+3:]
			} else if idx := strings.Index(line, "--"); idx >= 0 {
				lines[i] = line[:idx] + line[idx+2:]
			}
		} else {
			trimmed := strings.TrimLeft(line, " \t")
			indent := line[:len(line)-len(trimmed)]
			lines[i] = indent + "-- " + trimmed
		}
	}
	replacement := strings.Join(lines, "\n")
	pane.ReplaceRange(start, end, replacement)
	pane.SetSelection(start, start+len(replacement))
	d.setToast("已切换行注释")
}

// showResultContextMenu 结果集右键菜单。
func (d *nativeWindow) showResultContextMenu(x, y int32) {
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		return
	}
	hit, ok := d.hits.at(x, y)
	if ok && hit.action.kind == "cell" {
		if col := d.columnIndexByKey(s.result, hit.action.a); col >= 0 {
			r0, r1, c0, c1, hasSel := d.selectedBounds(s)
			insideSel := hasSel && hit.action.n >= r0 && hit.action.n <= r1 && col >= c0 && col <= c1
			if !insideSel {
				s.view.selMode = selCell
				s.view.selAnchorRow, s.view.selAnchorCol = hit.action.n, col
				s.view.selRow, s.view.selCol = hit.action.n, col
				s.view.selected = hit.action.n
				d.invalidate()
			}
		}
	}
	r0, r1, c0, c1, hasSel := d.selectedBounds(s)
	multi := hasSel && (r1 > r0 || c1 > c0)
	cellLabel := "复制单元格值"
	if multi {
		cellLabel = fmt.Sprintf("复制选中区域 (%d×%d)", r1-r0+1, c1-c0+1)
	}
	items := []explorerMenuEntry{
		{label: cellLabel, kind: "rs-cell", shortcut: "Ctrl+C"},
		{label: "复制当前整行", kind: "rs-row", shortcut: "TSV"},
		{label: "复制当前整行（含表头）", kind: "rs-row-header", shortcut: "TSV"},
		{label: "复制选中列为 SQL IN (...)", kind: "rs-sql-in"},
		{sep: true},
		{label: "查看单元格完整内容", kind: "rs-view", shortcut: "双击"},
		{label: "导出当前结果为 CSV…", kind: "rs-export"},
	}
	screen := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(d.hwnd, &screen)
	d.openContextMenu(items, screen.X, screen.Y, func(kind string) {
		if d.app.currentSession() != s {
			return
		}
		switch kind {
		case "rs-cell":
			if !multi {
				s.view.selMode = selCell
			}
			d.copySelection(s)
		case "rs-row":
			s.view.selMode = selRow
			d.copySelection(s)
		case "rs-row-header":
			d.copyRowWithHeader(s)
		case "rs-sql-in":
			d.copyAsSQLIn(s)
		case "rs-view":
			d.openCellValue(d.selectedCellText())
		case "rs-export":
			d.exportCSV()
		}
	})
}

func (d *nativeWindow) columnIndexByKey(res *resultSnapshot, key string) int {
	if res == nil {
		return -1
	}
	for i, col := range res.columns {
		if col.key == key {
			return i
		}
	}
	return -1
}
