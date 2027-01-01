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
	if isolatedClipboard != nil {
		return getClipboardText(0) != ""
	}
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
		{label: runLabel, kind: "ed-run", icon: menuIconPlay, shortcut: "F5", disabled: !canRun},
		{label: "格式化 SQL", kind: "ed-format", icon: menuIconFormat, shortcut: "Shift+Alt+F"},
		{label: "切换行注释", kind: "ed-comment", icon: menuIconComment, shortcut: "Ctrl+/"},
		{sep: true},
		{label: "撤销", kind: "ed-undo", icon: menuIconUndo, shortcut: "Ctrl+Z", disabled: !pane.CanUndo()},
		{label: "重做", kind: "ed-redo", icon: menuIconRedo, shortcut: "Ctrl+Y", disabled: !pane.CanRedo()},
		{sep: true},
		{label: "剪切", kind: "ed-cut", icon: menuIconCut, shortcut: "Ctrl+X", disabled: !hasSel},
		{label: "复制", kind: "ed-copy", icon: menuIconCopy, shortcut: "Ctrl+C", disabled: !hasSel},
		{label: "粘贴", kind: "ed-paste", icon: menuIconPaste, shortcut: "Ctrl+V", disabled: !clipboardHasText()},
		{label: "全选", kind: "ed-selectall", icon: menuIconSelectAll, shortcut: "Ctrl+A"},
		{sep: true},
		{label: "查找 / 替换", kind: "ed-find", icon: menuIconSearch, shortcut: "Ctrl+F"},
		{label: "保存为片段…", kind: "ed-save-snippet", icon: menuIconBookmark},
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
	d.showResultContextMenuPreserveSelection(x, y, false)
}

func (d *nativeWindow) showResultContextMenuPreserveSelection(x, y int32, preserveSelection bool) {
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		return
	}
	snapshot := s.result.active()
	if snapshot == nil {
		return
	}
	resultTab := s.view.resultTab
	previewRoot, previewKey, previewSample := s.result, snapshot.dataKey(), snapshot.sampleCells()
	if !preserveSelection {
		if hit, ok := d.hits.at(x, y); ok && hit.action.kind == "cell" {
			if col := d.columnIndexByKey(snapshot, hit.action.a); col >= 0 {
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
	}
	r0, r1, c0, c1, hasSel := d.selectedBounds(s)
	multi := hasSel && (r1 > r0 || c1 > c0)
	cellLabel := "复制单元格值"
	if multi {
		cellLabel = fmt.Sprintf("复制选中区域 (%d×%d)", r1-r0+1, c1-c0+1)
	}
	targetHit, _ := d.hits.at(x, y)
	var targetAction action
	if !preserveSelection {
		targetAction = targetHit.action
	}
	target, canView := d.viewerCellAt(s, targetAction)
	items := []explorerMenuEntry{
		{label: cellLabel, kind: "rs-cell", icon: menuIconCopy, shortcut: "Ctrl+C"},
		{label: "复制当前整行", kind: "rs-row", icon: menuIconCopy, shortcut: "TSV"},
		{label: "复制当前整行（含表头）", kind: "rs-row-header", icon: menuIconCopy, shortcut: "TSV"},
		{label: "复制选中列为 SQL IN (...)", kind: "rs-sql-in", icon: menuIconCode},
		{sep: true},
		{label: "查看单元格完整内容", kind: "rs-view", icon: menuIconPreview, shortcut: "双击"},
		{label: "在文本查看器中打开", kind: "rs-text", icon: menuIconPreview, disabled: !canView},
		{label: "查看本行详情", kind: "rs-row-detail", icon: menuIconPreview},
		{label: "只读表格预览…", kind: "rs-grid-preview", icon: menuIconPreview, disabled: !p32SQLGridPreviewAllowed(d, s, snapshot, resultTab)},
		{label: "导出当前结果为 CSV…", kind: "rs-export", icon: menuIconExport},
		{label: "导出当前结果为 Excel (.xlsx)…", kind: "rs-export-xlsx", icon: menuIconExport},
		{label: "导出当前结果为 INSERT SQL…", kind: "rs-export-insert", icon: menuIconCode},
	}
	hit, hitOK := d.hits.at(x, y)
	if hitOK && hit.action.kind == "cell" && !preserveSelection && s.gridEdit != nil &&
		s.gridEdit.result == snapshot && s.gridEdit.allowed[d.columnIndexByKey(snapshot, hit.action.a)] {
		items = append([]explorerMenuEntry{{label: "编辑单元格", kind: "rs-edit", icon: menuIconEdit, shortcut: "双击"}, {label: "设为 NULL", kind: "rs-edit-null", icon: menuIconEdit}, {sep: true}}, items...)
	}
	screen := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(d.hwnd, &screen)
	d.openContextMenu(items, screen.X, screen.Y, func(kind string) {
		if d.app.currentSession() != s || s.result.active() != snapshot || s.view.resultTab != resultTab {
			return
		}
		switch kind {
		case "rs-edit":
			d.startGridCellInput(hit)
		case "rs-edit-null":
			if _, ok := d.currentResultRowHit(hit.action); ok {
				d.stageGridCell(s, s.gridEdit, gridEditCell{hit.action.resultRow.sourceIndex, d.columnIndexByKey(snapshot, hit.action.a)}, gridEditValue{null: true})
			}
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
		case "rs-text":
			if canView {
				d.viewResultCell(s, target)
			}
		case "rs-view":
			d.openCellValue(d.selectedCellText())
		case "rs-row-detail":
			d.openRowDetailFromAction(hit.action)
		case "rs-grid-preview":
			if s.result != previewRoot || snapshot.dataKey() != previewKey || !snapshot.sampleMatches(previewSample) {
				return
			}
			d.openSQLGridPreviewMenu(s, snapshot, resultTab)
		case "rs-export":
			d.exportCSV()
		case "rs-export-xlsx":
			d.exportResultXLSX()
		case "rs-export-insert":
			d.exportResultInsert()
		}
	})
	d.explorerMenu.resultBound, d.explorerMenu.result, d.explorerMenu.resultTab = true, snapshot, resultTab
	d.explorerMenu.session = s.id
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

// showColumnContextMenu 结果集列头右键：复制列名 / 整列值。
func (d *nativeWindow) showColumnContextMenu(x, y int32) {
	s := d.app.currentSession()
	if s == nil || s.result == nil {
		return
	}
	snapshot := s.result
	resultTab := s.view.resultTab
	hit, ok := d.hits.at(x, y)
	if !ok || hit.action.kind != "grid-col" {
		return
	}
	key := hit.action.a
	label := key
	for _, col := range s.result.active().columns {
		if col.key == key {
			label = col.label
			break
		}
	}
	items := []explorerMenuEntry{
		{label: "复制列名", kind: "col-name", icon: menuIconCopy},
		{label: "复制该列全部值", kind: "col-values", icon: menuIconCopy},
		{sep: true},
		{label: "按该列升序排序", kind: "col-sort-asc", icon: menuIconSortAsc},
		{label: "按该列降序排序", kind: "col-sort-desc", icon: menuIconSortDesc},
	}
	screen := wapi.POINT{X: x, Y: y}
	wapi.ClientToScreen(d.hwnd, &screen)
	d.openContextMenu(items, screen.X, screen.Y, func(kind string) {
		if d.app.currentSession() != s || s.result.active() != snapshot || s.view.resultTab != resultTab {
			return
		}
		switch kind {
		case "col-name":
			d.copyClipboardNotice(label, "已复制列名 "+label)
		case "col-sort-asc", "col-sort-desc":
			next := s.view
			next.sortKey = key
			next.sortAsc = kind == "col-sort-asc"
			d.updateResultOrder(s, next)
			d.setToast("已按 " + label + " 排序")
		case "col-values":
			order := visibleRowOrder(s.result.active(), s.view)
			var b strings.Builder
			for _, idx := range order {
				b.WriteString(d.resultCellText(s.result.active(), idx, key))
				b.WriteString("\r\n")
			}
			d.copyClipboardNotice(b.String(), fmt.Sprintf("已复制 %d 行整列", len(order)))
		}
	})
	d.explorerMenu.resultBound, d.explorerMenu.result, d.explorerMenu.resultTab = true, snapshot, resultTab
	d.explorerMenu.session = s.id
}
