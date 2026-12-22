package main

// snippet_dialog_windows.go · 520px GDI+ SQL 片段保存/编辑弹窗。
//
// 自绘面板包含标题和 SQL 输入框，收藏另有分组，快捷输入另有触发词。方言胶囊、错误提示与底部
// 保存/取消按钮均由 GDI+ 绘制，命中与主题跟随主窗口。

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/twgh/xcgui/wapi"
	"github.com/twgh/xcgui/xcc"
	"golang.org/x/sys/windows"

	"opstool/internal/sqlstore"
)

type snippetDialogState struct {
	hwnd        uintptr
	backdrop    uintptr
	owner       uintptr
	prevFocus   uintptr
	open        bool
	titleEdit   uintptr
	groupEdit   uintptr
	triggerEdit uintptr
	sqlEdit     uintptr
	dialect     int
	hover       int
	pressed     int
	err         string
	editingID   string
	editingPath string
	persistFile bool
	shortcut    bool
	sessionID   int
	onSaved     func(sqlstore.FavoriteItem)
	layout      snippetDialogLayout
}

type snippetDialogLayout struct {
	width, height             int32
	titleLabel, titleEdit     wapi.RECT
	groupLabel, groupEdit     wapi.RECT
	triggerLabel, triggerEdit wapi.RECT
	dialectLabel              wapi.RECT
	chips                     [5]wapi.RECT
	sqlLabel, sqlEdit         wapi.RECT
	hint                      wapi.RECT
	cancelR, saveR            wapi.RECT
	closeR                    wapi.RECT
}

const (
	snippetCancelControl = 1
	snippetSaveControl   = 2
	snippetDialectStart  = 3
	snippetCloseControl  = snippetDialectStart + 5
)

var (
	snippetDialogOnce    sync.Once
	snippetDialogOK      bool
	snippetDialogClass   = "OpsToolSnippetDialogV40"
	snippetDialogOwners  sync.Map
	snippetEditOwners    sync.Map
	snippetDialectLabels = [5]string{"全部 (any)", "PostgreSQL", "MySQL", "SQL Server", "Oracle"}
	snippetDialectValues = [5]string{"any", "postgres", "mysql", "mssql", "oracle"}
)

func ensureSnippetDialogClass(instance uintptr) bool {
	snippetDialogOnce.Do(func() {
		name, err := windows.UTF16PtrFromString(snippetDialogClass)
		if err != nil {
			return
		}
		wc := wapi.WNDCLASSEX{
			CbSize:        uint32(unsafe.Sizeof(wapi.WNDCLASSEX{})),
			Style:         0x0008,
			HbrBackground: 0,
			LpfnWndProc:   syscall.NewCallback(snippetDialogProc),
			HInstance:     instance,
			LpszClassName: uintptr(unsafe.Pointer(name)),
		}
		if atom, _, _ := registerMenuClass.Call(uintptr(unsafe.Pointer(&wc))); atom != 0 {
			snippetDialogOK = true
		}
	})
	return snippetDialogOK
}

func (d *nativeWindow) snippetLayout() snippetDialogLayout {
	return d.snippetLayoutSized(d.px(520), d.px(560))
}

// snippetLayoutSized 在屏幕高度不足时压缩 SQL 编辑区，保证底部按钮仍可见。
func (d *nativeWindow) snippetLayoutSized(w, h int32) snippetDialogLayout {
	px := d.px
	if h < px(450) {
		h = px(450)
	}
	l := snippetDialogLayout{width: w, height: h}
	left, right := px(24), w-px(24)
	l.titleLabel = box(left, px(68), right-left, px(18))
	l.titleEdit = box(left, px(88), right-left, px(32))
	l.groupLabel = box(left, px(130), right-left, px(18))
	l.groupEdit = box(left, px(150), right-left, px(32))
	l.dialectLabel = box(left, px(192), right-left, px(18))
	chipW := (right - left - px(4*6)) / 5
	for i := 0; i < 5; i++ {
		l.chips[i] = box(left+int32(i)*(chipW+px(6)), px(212), chipW, px(28))
	}
	l.sqlLabel = box(left, px(252), right-left, px(18))
	l.hint = box(left, h-px(74), right-left, px(18))
	l.sqlEdit = box(left, px(272), right-left, max(px(80), l.hint.Top-px(272)-px(8)))
	btnW := px(96)
	l.closeR = box(w-px(40), px(12), px(28), px(28))
	l.cancelR = box(right-btnW*2-px(10), h-px(50), btnW, px(34))
	l.saveR = box(right-btnW, h-px(50), btnW, px(34))
	return l
}

func snippetDialectIndex(value string) int {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "postgres", "postgresql", "pg":
		return 1
	case "mysql":
		return 2
	case "mssql", "sql server", "sqlserver":
		return 3
	case "oracle":
		return 4
	}
	return 0
}

func validSnippetTrigger(trigger string) bool {
	if trigger == "" {
		return true
	}
	for _, r := range trigger {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}

func snippetDialectsCompatible(a, b string) bool {
	a, b = strings.ToLower(strings.TrimSpace(a)), strings.ToLower(strings.TrimSpace(b))
	if a == "" || b == "" || a == "any" || b == "any" {
		return true
	}
	return a == b
}

// openSnippetDialog 以现有条目为草稿打开保存/编辑弹窗。
func (d *nativeWindow) openSnippetDialog(seed sqlstore.FavoriteItem) {
	d.openSnippetDialogWithCallback(seed, nil)
}

func (d *nativeWindow) openSnippetDialogWithCallback(seed sqlstore.FavoriteItem, onSaved func(sqlstore.FavoriteItem)) {
	d.openSnippetDialogOwned(seed, onSaved, d.modalOwnerHWND())
}

func (d *nativeWindow) openSnippetDialogOwned(seed sqlstore.FavoriteItem, onSaved func(sqlstore.FavoriteItem), owner uintptr) {
	if d == nil || owner == 0 || !ensureSnippetDialogClass(d.instance) {
		return
	}
	if d.hwnd != 0 {
		d.ensureMainWindowVisibleForModal()
	}
	d.closeSnippetDialog()
	d.clearToast()
	d.closeContextMenu()
	s := d.app.currentSession()
	fromManager := d.snippetMgr.open && d.snippetMgr.hwnd == owner
	if s == nil && !fromManager {
		return
	}
	if seed.Title == "" && strings.TrimSpace(seed.SQL) != "" {
		seed.Title = deriveSnippetTitle(seed.SQL)
	}
	if !fromManager && seed.Group == "" {
		seed.Group = "未分组"
	}
	sessionID := -1
	if s != nil {
		sessionID = s.id
		if seed.Dialect == "" {
			if a := d.app.assetFor(s.assetID); a != nil {
				seed.Dialect = strings.ToLower(a.driver)
			}
		}
	}
	// 新建片段不预填任何示例文本：SQL 保持空串，由 Placeholder 提示。
	layout := d.snippetLayout()
	var main wapi.RECT
	wapi.GetWindowRect(owner, &main)
	work := monitorInfo(owner).RcWork
	prevFocus, _, _ := settingsGetFocus.Call()
	width, height := layout.width, layout.height
	if maxW := work.Right - work.Left - d.px(16); maxW > d.px(380) && width > maxW {
		width = maxW
	}
	if maxH := work.Bottom - work.Top - d.px(16); maxH > 0 && height > maxH {
		height = maxH
	}
	if width != layout.width || height != layout.height {
		layout = d.snippetLayoutSized(width, height)
	}
	if fromManager {
		seed.Path = ""
		layout.triggerLabel, layout.triggerEdit = layout.groupLabel, layout.groupEdit
		layout.groupLabel, layout.groupEdit = wapi.RECT{}, wapi.RECT{}
	}
	x := main.Left + (main.Right-main.Left-layout.width)/2
	y := main.Top + (main.Bottom-main.Top-layout.height)/2
	if x < work.Left+d.px(8) {
		x = work.Left + d.px(8)
	}
	if x+layout.width > work.Right-d.px(8) {
		x = work.Right - d.px(8) - layout.width
	}
	if y < work.Top+d.px(8) {
		y = work.Top + d.px(8)
	}
	if y+layout.height > work.Bottom-d.px(8) {
		y = work.Bottom - d.px(8) - layout.height
	}
	x, y = clampRectToMonitorWork(d.hwnd, x, y, layout.width, layout.height)
	ensureModalClass(d.instance)
	var client wapi.RECT
	wapi.GetClientRect(owner, &client)
	var origin wapi.POINT
	wapi.ClientToScreen(owner, &origin)
	backdrop := wapi.CreateWindowEx(0x00080000|0x00000080, modalBackdropClass, "",
		0x80000000, origin.X, origin.Y, client.Right, client.Bottom, owner, 0, d.instance, 0)
	if backdrop != 0 {
		modalOwners.Store(backdrop, d)
		cardLocal := box(x-origin.X, y-origin.Y, layout.width, layout.height)
		if buf := popupBackBuffer(backdrop, client.Right, client.Bottom); buf != nil {
			pixels := popupPixels(buf)
			DrawSoftShadow(pixels, client.Right, client.Bottom, cardLocal, d.px(RadiusModal), d.dpi, d.app.theme.dark)
			fill := 0xFF000000 | (d.ws().Surface & 0x00FFFFFF)
			for yy := max(0, cardLocal.Top); yy < min(client.Bottom, cardLocal.Bottom); yy++ {
				for xx := max(0, cardLocal.Left); xx < min(client.Right, cardLocal.Right); xx++ {
					if insideRoundRect(cardLocal, xx, yy, d.px(10)) {
						pixels[yy*client.Right+xx] = fill
					}
				}
			}
			dst := wapi.POINT{X: origin.X, Y: origin.Y}
			size := settingsSize{CX: client.Right, CY: client.Bottom}
			src := wapi.POINT{}
			blend := settingsBlend{SourceConstantAlpha: 255, AlphaFormat: 1}
			settingsUpdateULW.Call(backdrop, 0, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&size)),
				buf.mem, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 0x00000002)
			releasePopupBuffer(backdrop)
		}
	}
	hwnd := wapi.CreateWindowEx(0x00000080, snippetDialogClass, "",
		0x80000000|0x04000000, x, y, layout.width, layout.height, owner, 0, d.instance, 0)
	if hwnd == 0 {
		if backdrop != 0 {
			modalOwners.Delete(backdrop)
			destroyWindowW.Call(backdrop)
			releasePopupBuffer(backdrop)
		}
		return
	}
	mk := func(style xcc.WS_, kind flatEditKind) uintptr {
		return d.createFlatEdit(hwnd, style, kind)
	}
	titleEdit := mk(editAutoHScroll, flatEditUI)
	var groupEdit, triggerEdit uintptr
	if fromManager {
		triggerEdit = mk(editAutoHScroll, flatEditUI)
	} else {
		groupEdit = mk(editAutoHScroll, flatEditUI)
	}
	sqlEdit := d.createFlatMultilineEdit(hwnd, xcc.WS_VSCROLL, flatEditCode)
	for _, e := range []uintptr{titleEdit, groupEdit, triggerEdit, sqlEdit} {
		if e == 0 {
			continue
		}
		snippetEditOwners.Store(e, d)
		editSubclass.Call(e, syscall.NewCallback(snippetEditProc), 1, hwnd)
	}
	// 单行三项按真实字高垂直居中；SQL 多行只做统一内边距。
	d.layoutFlatSingleLineEdit(titleEdit, layout.titleEdit, flatEditUI, 0)
	if fromManager {
		d.layoutFlatSingleLineEdit(triggerEdit, layout.triggerEdit, flatEditUI, 0)
	} else {
		d.layoutFlatSingleLineEdit(groupEdit, layout.groupEdit, flatEditUI, 0)
	}
	d.layoutFlatMultiLineEdit(sqlEdit, layout.sqlEdit)
	setEdit := func(e uintptr, text string) {
		if e != 0 {
			wapi.SendMessageW(e, 0x000C, 0, uintptr(unsafe.Pointer(mustUTF16(text))))
		}
	}
	setEdit(titleEdit, seed.Title)
	setEdit(groupEdit, seed.Group)
	setEdit(triggerEdit, seed.Trigger)
	setEdit(sqlEdit, snippetNormalizeSQLForEdit(seed.SQL))
	cues := snippetFieldCues()
	setEditCue(titleEdit, cues["title"])
	setEditCue(groupEdit, cues["group"])
	setEditCue(triggerEdit, cues["trigger"])
	setEditCue(sqlEdit, cues["sql"])
	d.snippetDlg = snippetDialogState{
		hwnd: hwnd, backdrop: backdrop, owner: owner, prevFocus: prevFocus,
		open: true, titleEdit: titleEdit, groupEdit: groupEdit, triggerEdit: triggerEdit,
		sqlEdit: sqlEdit, dialect: snippetDialectIndex(seed.Dialect), editingID: seed.ID, editingPath: seed.Path,
		persistFile: onSaved != nil && !fromManager, shortcut: fromManager, sessionID: sessionID,
		onSaved: onSaved, layout: layout, hover: -1, pressed: -1,
	}
	snippetDialogOwners.Store(hwnd, d)
	disableWindowTransitions(hwnd)
	applyPopupRegion(hwnd, layout.width, layout.height, d.px(10))
	enableWindow.Call(owner, 0)
	if backdrop != 0 {
		showWindowNative.Call(backdrop, 4)
	}
	// 首帧防闪白：先离屏预绘，再一次性亮出。
	d.showModalFirstFrame(hwnd, x, y, layout.width, layout.height, func(dc uintptr) {
		d.paintSnippetDialog(dc)
	})
	if fromManager && triggerEdit != 0 {
		wapi.SetFocus(triggerEdit)
	} else {
		wapi.SetFocus(titleEdit)
	}
	if titleEdit != 0 {
		wapi.SendMessageW(titleEdit, 0x00B1, 0, ^uintptr(0))
	}
	invalidate(hwnd)
}

func deriveSnippetTitle(sqlText string) string {
	return suggestSnippetTitle(sqlText)
}

// suggestSnippetTitle 优先取首行单行注释；否则按首个主操作目标生成“对象 + 动作”，
// 仅在完全无法解析对象名时回退为前 24 个字符摘要。绝不只返回 SELECT 这类关键字。
func suggestSnippetTitle(sqlText string) string {
	trimmed := strings.TrimSpace(sqlText)
	if trimmed == "" {
		return "SQL 片段"
	}
	lines := strings.Split(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\n")
	for _, line := range lines {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "--") {
			if title := strings.TrimSpace(strings.TrimLeft(line, "-/ ")); title != "" {
				return truncateRunes(title, 40)
			}
		}
		break
	}
	tokens := snippetSQLTokens(trimmed)
	verb, target := "", ""
	for i, tok := range tokens {
		switch strings.ToUpper(tok) {
		case "SELECT", "UPDATE", "INSERT", "DELETE", "MERGE":
			verb = strings.ToUpper(tok)
		}
		if verb == "" {
			continue
		}
		want := ""
		switch verb {
		case "UPDATE":
			want = "UPDATE"
		case "INSERT":
			want = "INTO"
		case "DELETE":
			want = "FROM"
		default:
			want = "FROM"
		}
		if strings.EqualFold(tok, want) && i+1 < len(tokens) {
			target = tokens[i+1]
			break
		}
	}
	if verb == "" || target == "" {
		// 没有 SELECT 包裹的语句也允许直接 FROM / UPDATE / INTO 目标。
		for i, tok := range tokens {
			if i+1 >= len(tokens) {
				break
			}
			switch strings.ToUpper(tok) {
			case "FROM", "UPDATE", "INTO":
				target = tokens[i+1]
				if verb == "" {
					verb = "SELECT"
				}
			}
			if target != "" {
				break
			}
		}
	}
	target = snippetObjectName(target)
	if target == "" {
		flat := strings.Join(strings.Fields(trimmed), " ")
		if isSnippetKeywordOnly(flat) {
			return "SQL 片段"
		}
		return truncateRunes(flat, 24)
	}
	action := "查询"
	switch verb {
	case "UPDATE":
		action = "更新"
	case "INSERT":
		action = "插入"
	case "DELETE":
		action = "删除"
	case "MERGE":
		action = "合并"
	}
	return target + " " + action
}

func truncateRunes(text string, limit int) string {
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}

// snippetSQLTokens 只提取关键字和限定对象名；引号/方括号内的点号保留为一个整体。
func snippetSQLTokens(text string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() > 0 {
			out = append(out, b.String())
			b.Reset()
		}
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '-' && i+1 < len(text) && text[i+1] == '-':
			flush()
			if j := strings.IndexByte(text[i:], '\n'); j >= 0 {
				i += j
			} else {
				i = len(text)
			}
		case c == '/' && i+1 < len(text) && text[i+1] == '*':
			flush()
			if j := strings.Index(text[i+2:], "*/"); j >= 0 {
				i += j + 3
			} else {
				i = len(text)
			}
		case isSQLWordByte(c) || c == '.' || c == '[' || c == ']' || c == '"' || c == '`':
			b.WriteByte(c)
		default:
			flush()
		}
	}
	flush()
	return out
}

func isSQLWordByte(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

func isSnippetKeywordOnly(text string) bool {
	switch strings.ToUpper(strings.TrimSpace(text)) {
	case "SELECT", "FROM", "WHERE", "UPDATE", "INSERT", "DELETE", "VALUES", "SET", "WITH":
		return true
	}
	return false
}

func snippetObjectName(token string) string {
	token = strings.TrimSpace(strings.Trim(token, ",;()"))
	token = strings.Trim(token, "[]\"`")
	if idx := strings.LastIndex(token, "."); idx >= 0 {
		token = token[idx+1:]
	}
	return strings.Trim(token, "[]\"`")
}

func (d *nativeWindow) closeSnippetDialog() {
	if d == nil || d.snippetDlg.hwnd == 0 {
		return
	}
	m := d.snippetDlg
	restore := wapi.GetForegroundWindow() == m.hwnd
	for _, e := range []uintptr{m.titleEdit, m.groupEdit, m.triggerEdit, m.sqlEdit} {
		if e != 0 {
			snippetEditOwners.Delete(e)
		}
	}
	d.snippetDlg = snippetDialogState{}
	if m.owner != 0 && wapi.IsWindow(m.owner) {
		enableWindow.Call(m.owner, 1)
	}
	snippetDialogOwners.Delete(m.hwnd)
	destroyWindowW.Call(m.hwnd)
	releasePopupBuffer(m.hwnd)
	if m.backdrop != 0 {
		modalOwners.Delete(m.backdrop)
		destroyWindowW.Call(m.backdrop)
		releasePopupBuffer(m.backdrop)
	}
	if restore {
		restoreSnippetFocus(m.owner, m.prevFocus)
	}
	invalidatePopup(m.owner, nil)
	d.invalidate()
}

// Restore only within the owning window. A popup closed while another
// application is foreground must not bring OpsTool to the front.
func restoreSnippetFocus(owner, focus uintptr) {
	if owner == 0 || !wapi.IsWindowVisible(owner) {
		return
	}
	wapi.SetForegroundWindow(owner)
	if root, _, _ := gaRoot.Call(focus, gaRootFlag); focus == 0 || root != owner {
		focus = owner
	}
	wapi.SetFocus(focus)
}

func nativeEditText(hwnd uintptr) string {
	if hwnd == 0 {
		return ""
	}
	n := int(wapi.SendMessageW(hwnd, 0x000E, 0, 0))
	if n <= 0 {
		return ""
	}
	buf := make([]uint16, n+1)
	wapi.SendMessageW(hwnd, 0x000D, uintptr(n+1), uintptr(unsafe.Pointer(&buf[0])))
	return windows.UTF16ToString(buf)
}

func (d *nativeWindow) snippetDialogSave() {
	m := &d.snippetDlg
	title := strings.TrimSpace(nativeEditText(m.titleEdit))
	sqlText := strings.TrimSpace(snippetNormalizeSQLFromEdit(nativeEditText(m.sqlEdit)))
	if title == "" {
		m.err = "请填写片段标题"
		invalidatePopup(m.hwnd, nil)
		return
	}
	if sqlText == "" {
		m.err = "SQL 不能为空"
		invalidatePopup(m.hwnd, nil)
		return
	}
	store := d.favoritesStore
	group, trigger := "", ""
	if m.shortcut {
		store = d.shortcutStore
		trigger = strings.TrimSpace(nativeEditText(m.triggerEdit))
	} else {
		group = firstNonEmpty(strings.TrimSpace(nativeEditText(m.groupEdit)), "未分组")
	}
	if store == nil {
		m.err = condStr(m.shortcut, "快捷输入存储不可用", "收藏存储不可用")
		invalidatePopup(m.hwnd, nil)
		return
	}
	if m.shortcut {
		if err := sqlstore.ValidateSnippetTrigger(trigger); err != nil {
			m.err = err.Error()
			wapi.SetFocus(m.triggerEdit)
			invalidatePopup(m.hwnd, nil)
			return
		}
		if existing, conflict := store.FindSnippetTriggerConflict(trigger, snippetDialectValues[m.dialect], m.editingID); conflict {
			m.err = "触发词 " + trigger + " 已被快捷输入「" + existing.Title + "」占用"
			invalidatePopup(m.hwnd, nil)
			return
		}
	}
	item := sqlstore.FavoriteItem{
		ID: m.editingID, Kind: sqlstore.FavoriteKindSnippet, Title: title, Group: group,
		Dialect: snippetDialectValues[m.dialect], SQL: sqlText, Trigger: trigger, Path: m.editingPath,
	}
	if s := d.sessionByID(m.sessionID); s != nil {
		item.ConnID, item.ConnName, item.Database = s.assetID, d.nodeAssetName(s.assetID), s.queryDatabase
	}
	if m.persistFile || item.Path != "" {
		if item.Path == "" {
			dir := ""
			if path := d.workspaceConfigPath("ui.json"); path != "" {
				dir = filepath.Join(filepath.Dir(path), "snippets")
			}
			if dir == "" {
				m.err = "无法定位片段目录"
				invalidatePopup(m.hwnd, nil)
				return
			}
			if err := os.MkdirAll(dir, 0o755); err != nil {
				m.err = "保存片段文件失败"
				invalidatePopup(m.hwnd, nil)
				return
			}
			item.Path = filepath.Join(dir, fmt.Sprintf("%s-%s.sql", sanitizeFileName(title), time.Now().Format("20060102-150405")))
		}
		if err := os.WriteFile(item.Path, []byte(sqlText), 0o644); err != nil {
			m.err = "保存片段文件失败：" + err.Error()
			invalidatePopup(m.hwnd, nil)
			return
		}
	}
	if err := store.Upsert(item); err != nil {
		m.err = "保存片段失败：" + err.Error()
		invalidatePopup(m.hwnd, nil)
		return
	}
	callback := m.onSaved
	message := condStr(m.shortcut, "已保存快捷输入：", "已保存 SQL 片段：") + title
	d.closeSnippetDialog()
	d.setToast(message)
	if callback != nil {
		callback(item)
	}
	d.invalidate()
}

func (d *nativeWindow) sessionByID(id int) *session {
	for _, s := range d.app.sessions {
		if s.id == id {
			return s
		}
	}
	return nil
}

func (d *nativeWindow) paintSnippetDialog(dc uintptr) {
	m := &d.snippetDlg
	if !m.open {
		return
	}
	p, pal, px := d.painter, d.ws(), d.px
	r := box(0, 0, m.layout.width, m.layout.height)
	p.fillRect(dc, r, pal.Surface)
	aaFillRoundRect(dc, p, r, px(10), pal.Surface)
	p.fillRect(dc, box(0, 0, r.Right, px(54)), pal.Surface2)
	aaStrokeRoundRect(dc, p, r, px(10), pal.Border, 1)
	p.hLine(dc, 0, px(54), r.Right, pal.Border)
	headerTextWidth := m.layout.closeR.Left - px(32)
	title := condStr(m.editingID != "", "编辑收藏片段", "收藏 SQL 片段")
	subtitle := "标题与分组用于收藏列表检索。"
	saveLabel := "保存片段"
	if m.shortcut {
		title = condStr(m.editingID != "", "编辑 SQL 快捷输入", "新增 SQL 快捷输入")
		subtitle = "设置触发词后，可在 SQL 编辑器中按 Tab 展开。"
		saveLabel = "保存快捷输入"
	}
	p.textLeft(dc, box(px(24), px(12), headerTextWidth, px(24)), p.panelTitle, pal.Text, title)
	p.textLeft(dc, box(px(24), px(34), headerTextWidth, px(16)), p.status, pal.Text3, subtitle)
	p.textLeft(dc, m.layout.titleLabel, p.status, pal.Text2, "标题")
	if m.shortcut {
		p.textLeft(dc, m.layout.triggerLabel, p.status, pal.Text2, "快捷触发词（必填）")
		d.paintModalFieldShell(dc, m.layout.triggerEdit, false, px)
	} else {
		p.textLeft(dc, m.layout.groupLabel, p.status, pal.Text2, "分组")
		d.paintModalFieldShell(dc, m.layout.groupEdit, false, px)
	}
	p.textLeft(dc, m.layout.dialectLabel, p.status, pal.Text2, "方言")
	for _, field := range []wapi.RECT{m.layout.titleEdit, m.layout.sqlEdit} {
		d.paintModalFieldShell(dc, field, false, px)
	}
	for i, chip := range m.layout.chips {
		active := m.dialect == i
		if active {
			aaFillRoundRect(dc, p, chip, px(7), pal.AccentSoft)
			aaStrokeRoundRect(dc, p, chip, px(7), blendColor(pal.AccentSoft, pal.Accent, 0.5), 1)
			p.textCenter(dc, chip, p.status, pal.Accent, snippetDialectLabels[i])
		} else {
			if m.hover == snippetDialectStart+i {
				aaFillRoundRect(dc, p, chip, px(7), pal.Surface3)
			}
			aaStrokeRoundRect(dc, p, chip, px(7), pal.Border, 1)
			p.textCenter(dc, chip, p.status, pal.Text2, snippetDialectLabels[i])
		}
	}
	p.textLeft(dc, m.layout.sqlLabel, p.status, pal.Text2, "SQL")
	if m.err != "" {
		p.textLeft(dc, m.layout.hint, p.status, pal.RedHard, m.err)
	} else {
		p.textLeft(dc, m.layout.hint, p.status, pal.Text3, "Ctrl+Enter 保存 · Esc 取消")
	}
	cancelFill, saveFill := pal.Surface, pal.Accent
	cancelInk, saveInk := pal.Text2, themeWhite
	if m.hover == snippetCancelControl {
		cancelFill = pal.Surface3
	}
	if m.hover == snippetSaveControl {
		saveFill = blendColor(pal.Accent, themeShadow, 0.12)
	}
	aaFillRoundRect(dc, p, m.layout.cancelR, px(8), cancelFill)
	aaStrokeRoundRect(dc, p, m.layout.cancelR, px(8), pal.Border, 1)
	p.textCenter(dc, m.layout.cancelR, p.bodyStrong, cancelInk, "取消")
	aaFillRoundRect(dc, p, m.layout.saveR, px(8), saveFill)
	p.textCenter(dc, m.layout.saveR, p.bodyStrong, saveInk, saveLabel)
	closeInk := pal.Text3
	if m.hover == snippetCloseControl {
		aaFillRoundRect(dc, p, m.layout.closeR, px(6), pal.Surface4)
		closeInk = pal.Text
	}
	xr := centeredSquare(m.layout.closeR, px(10))
	aaLine(dc, xr.Left, xr.Top, xr.Right, xr.Bottom, closeInk, 1.3)
	aaLine(dc, xr.Right, xr.Top, xr.Left, xr.Bottom, closeInk, 1.3)
}

func (d *nativeWindow) snippetDialogControlAt(x, y int32) int {
	m := &d.snippetDlg
	switch {
	case inside(m.layout.closeR, x, y):
		return snippetCloseControl
	case inside(m.layout.cancelR, x, y):
		return snippetCancelControl
	case inside(m.layout.saveR, x, y):
		return snippetSaveControl
	}
	for i, r := range m.layout.chips {
		if inside(r, x, y) {
			return snippetDialectStart + i
		}
	}
	return -1
}

func (d *nativeWindow) snippetDialogMouseMove(x, y int32) {
	m := &d.snippetDlg
	hover := d.snippetDialogControlAt(x, y)
	if hover != m.hover {
		m.hover = hover
		invalidatePopup(m.hwnd, nil)
	}
}

func (d *nativeWindow) snippetDialogClick(control int) {
	m := &d.snippetDlg
	switch control {
	case snippetCloseControl, snippetCancelControl:
		d.closeSnippetDialog()
	case snippetSaveControl:
		d.snippetDialogSave()
	default:
		if control >= snippetDialectStart && control < snippetCloseControl {
			m.dialect = control - snippetDialectStart
			invalidatePopup(m.hwnd, nil)
		}
	}
}

func snippetEditProc(hwnd uintptr, msg uint32, wParam, lParam uintptr, _ uintptr, _ uintptr) uintptr {
	if msg == 0x0100 { // WM_KEYDOWN
		var d *nativeWindow
		if v, ok := snippetEditOwners.Load(hwnd); ok {
			d, _ = v.(*nativeWindow)
		}
		if d != nil {
			if wParam == vkEscape {
				d.closeSnippetDialog()
				return 0
			}
			if wParam == vkReturn && ctrlDown() {
				d.snippetDialogSave()
				return 0
			}
		}
	}
	ret, _, _ := defSubclass.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}

func snippetDialogProc(hwnd uintptr, msg uint32, wParam, lParam uintptr) uintptr {
	var d *nativeWindow
	if v, ok := snippetDialogOwners.Load(hwnd); ok {
		d, _ = v.(*nativeWindow)
	}
	switch msg {
	case 0x0014: // WM_ERASEBKGND
		return 1
	case 0x0133, 0x0138: // WM_CTLCOLOREDIT / WM_CTLCOLORSTATIC
		if d != nil {
			pal := d.ws()
			setTextColor.Call(wParam, colorRef(pal.Text))
			gdiSetBkColor.Call(wParam, colorRef(pal.Surface))
			return d.modalEditBrush()
		}
	case 0x000F: // WM_PAINT
		var ps struct {
			Hdc       uintptr
			Erase     int32
			RcPaint   wapi.RECT
			Restore   int32
			IncUpdate int32
			Reserved  [32]byte
		}
		dc, _, _ := beginPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		if dc != 0 && d != nil {
			popupPaintBuffered(hwnd, dc, d.snippetDlg.layout.width, d.snippetDlg.layout.height, func(mem uintptr) {
				d.paintSnippetDialog(mem)
			})
		}
		endPaintW.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case 0x0200: // WM_MOUSEMOVE
		if d != nil {
			d.snippetDialogMouseMove(msgX(lParam), msgY(lParam))
			trackPopupLeave(hwnd)
		}
		return 0
	case wmMouseLeave:
		if d != nil {
			d.snippetDialogMouseMove(-1, -1)
		}
		return 0
	case 0x0201: // WM_LBUTTONDOWN
		if d != nil {
			if hit := d.snippetDialogControlAt(msgX(lParam), msgY(lParam)); hit >= 0 && captureSnippetMouse(hwnd) {
				d.snippetDlg.pressed = hit
			}
		}
		return 0
	case 0x0202: // WM_LBUTTONUP
		if d != nil {
			pressed := d.snippetDlg.pressed
			d.snippetDlg.pressed = -1
			releaseSnippetMouse(hwnd)
			if pressed >= 0 && pressed == d.snippetDialogControlAt(msgX(lParam), msgY(lParam)) {
				d.snippetDialogClick(pressed)
			}
		}
		return 0
	case wmCaptureChanged:
		if d != nil {
			d.snippetDlg.pressed = -1
		}
		return 0
	case 0x0100: // WM_KEYDOWN
		if wParam == vkEscape && d != nil {
			d.closeSnippetDialog()
			return 0
		}
	case 0x0010: // WM_CLOSE
		if d != nil {
			d.closeSnippetDialog()
			return 0
		}
		destroyWindowW.Call(hwnd)
		return 0
	case 0x0002: // WM_DESTROY
		releasePopupBuffer(hwnd)
		snippetDialogOwners.Delete(hwnd)
		if d != nil && d.snippetDlg.hwnd == hwnd {
			for _, e := range []uintptr{d.snippetDlg.titleEdit, d.snippetDlg.groupEdit, d.snippetDlg.triggerEdit, d.snippetDlg.sqlEdit} {
				if e != 0 {
					snippetEditOwners.Delete(e)
				}
			}
			d.snippetDlg = snippetDialogState{}
			d.invalidate()
		}
		return 0
	}
	ret, _, _ := defWindowProc.Call(hwnd, uintptr(msg), wParam, lParam)
	return ret
}
