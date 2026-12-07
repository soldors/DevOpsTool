package main

// snippet_manager_list_windows.go · 管理弹窗 2A：筛选输入框、列表绘制、滚轮与行内动作。

import (
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/sqlstore"
)

var (
	snippetMgrEditOwners sync.Map // EDIT hwnd -> *nativeWindow
	snippetMgrEditProc   uintptr
	snippetMgrEditOnce   sync.Once
)

const snippetMgrRowHeight = 44

// snippetManagerCreateFilter 在筛选框外壳内挂载单行 EDIT。
func (d *nativeWindow) snippetManagerCreateFilter(hwnd uintptr) uintptr {
	l := d.snippetManagerLayout()
	edit := d.createFlatEdit(hwnd, 0x0040, flatEditUI)
	if edit == 0 {
		return 0
	}
	snippetMgrEditOwners.Store(edit, d)
	snippetMgrEditOnce.Do(func() { snippetMgrEditProc = syscall.NewCallback(snippetManagerFilterProc) })
	editSubclass.Call(edit, snippetMgrEditProc, 211, 0)
	d.layoutFlatSingleLineEdit(edit, insetRect(l.filterShell, d.px(8), d.px(3)), flatEditUI, 0)
	setEditCue(edit, snippetFieldCues()["filter"])
	d.snippetMgr.filterHwnd = edit
	return edit
}

func (d *nativeWindow) snippetManagerDestroyFilter() {
	h := d.snippetMgr.filterHwnd
	d.snippetMgr.filterHwnd = 0
	if h != 0 {
		snippetMgrEditOwners.Delete(h)
		destroyWindowW.Call(h)
	}
}

// snippetManagerFilterProc 先让默认处理改文本，再读回并刷新列表。
func snippetManagerFilterProc(hwnd, message, key, lParam, id, ref uintptr) uintptr {
	ret, _, _ := defSubclass.Call(hwnd, message, key, lParam)
	owner, ok := snippetMgrEditOwners.Load(hwnd)
	if !ok {
		return ret
	}
	d := owner.(*nativeWindow)
	switch message {
	case 0x0102, 0x0101, 0x0302, 0x0303, 0x0304, 0x0305, 0x0306: // WM_CHAR / KEYUP / PASTE / CUT / CLEAR / UNDO
		d.snippetManagerRefreshFilter(hwnd)
	}
	return ret
}

// snippetManagerRefreshFilter 读回筛选词、重置滚动并重绘。
func (d *nativeWindow) snippetManagerRefreshFilter(hwnd uintptr) {
	filter := nativeEditText(hwnd)
	if filter == d.snippetMgr.filter {
		return
	}
	d.snippetMgr.filter = filter
	d.snippetMgr.scroll = 0
	invalidatePopup(d.snippetMgr.hwnd, nil)
}

// snippetManagerVisibleItems 返回筛选后的可见片段。
func (d *nativeWindow) snippetManagerVisibleItems() []sqlstore.FavoriteItem {
	return snippetManagerFilterItems(snippetManagerSnippets(d.favoritesStore), d.snippetMgr.filter)
}

// paintSnippetManagerList 绘制列表（胶囊 + 预览 + 徽标 + 三枚图标按钮）。
func (d *nativeWindow) paintSnippetManagerList(dc uintptr, l snippetManagerLayout, pal settingsPal) {
	p, px := d.painter, d.px
	items := d.snippetManagerVisibleItems()
	d.snippetMgr.scroll = snippetManagerScrollClamp(d.snippetMgr.scroll,
		int32(len(items))*px(snippetMgrRowHeight), l.list.Bottom-l.list.Top)
	if len(items) == 0 {
		msg := "还没有短语：点击右上角「＋ 新增」创建第一条"
		if strings.TrimSpace(d.snippetMgr.filter) != "" {
			msg = "没有匹配的短语：换个关键词试试"
		}
		p.textCenter(dc, box(l.list.Left, (l.list.Top+l.list.Bottom)/2-px(10), l.list.Right-l.list.Left, px(20)),
			p.body, pal.text3, msg)
		return
	}
	saved, _, _ := gdiSaveDC.Call(dc)
	gdiIntersectClipRect.Call(dc, uintptr(l.list.Left), uintptr(l.list.Top), uintptr(l.list.Right), uintptr(l.list.Bottom))
	defer gdiRestoreDC.Call(dc, saved)
	for i, item := range items {
		row, cp, ed, del, ok := snippetManagerRow(l.list, d.snippetMgr.scroll, px(snippetMgrRowHeight), i)
		if !ok {
			continue
		}
		if i%2 == 1 {
			p.fillRect(dc, row, pal.nav)
		}
		// 胶囊
		capsuleW := min(px(120), max(px(48), px(12)+textWidth(dc, p.tableMono, item.Trigger)+px(12)))
		capsule := box(row.Left+px(10), row.Top+px(10), capsuleW, px(24))
		aaFillRoundRect(dc, p, capsule, px(10), pal.accentSoft)
		p.textCenter(dc, capsule, p.tableMono, pal.accent, item.Trigger)
		// 预览
		previewLeft := capsule.Right + px(10)
		preview := box(previewLeft, row.Top+px(4), max(0, cp.Left-px(8)-previewLeft), px(20))
		p.textLeft(dc, preview, p.tableMono, pal.text, ellipsize(dc, p.tableMono, snippetOneLinePreview(item.SQL), preview.Right-preview.Left))
		// 方言徽标
		if item.Dialect != "" && !strings.EqualFold(item.Dialect, "any") {
			dialectLabel := snippetDialectLabel(item.Dialect)
			badgeW := px(16) + textWidth(dc, p.status, dialectLabel)
			badge := box(previewLeft, row.Top+px(24), badgeW, px(14))
			aaFillRoundRect(dc, p, badge, px(4), pal.nav)
			p.textCenter(dc, badge, p.status, pal.text3, dialectLabel)
		}
		// 三枚按钮
		for _, btn := range []struct {
			r    wapi.RECT
			icon string
			id   string
		}{{cp, "⧉", "copy"}, {ed, "✎", "edit"}, {del, "🗑", "del"}} {
			hover := d.snippetMgr.hover == btn.id+"-"+itoaSmall(i)
			if hover {
				aaFillRoundRect(dc, p, btn.r, px(5), pal.divider)
			}
			ink := pal.text3
			if btn.id == "del" {
				ink = pal.warning
			}
			p.textCenter(dc, btn.r, p.body, ink, btn.icon)
		}
	}
	// 右侧细滚动条（与网格同款 SlimScrollBarCore）。
	contentH := int64(len(items)) * int64(px(snippetMgrRowHeight))
	viewH := int64(l.list.Bottom - l.list.Top)
	d.snippetMgr.scrollBar.SetDPI(d.dpi)
	d.snippetMgr.scrollBar.Vertical = true
	d.snippetMgr.scrollBar.SetMetrics(viewH, contentH, int64(d.snippetMgr.scroll))
	if d.snippetMgr.scrollBar.Visible {
		track := box(l.list.Right-px(8), l.list.Top, px(6), l.list.Bottom-l.list.Top)
		d.snippetMgr.scrollBar.SetTrack(track)
		d.snippetMgr.scrollBar.Draw(p, dc, pal.surface, d.app.theme.dark)
	}
}

// snippetManagerScrollbarTrack 返回滚动条轨道矩形。
func (d *nativeWindow) snippetManagerScrollbarTrack() wapi.RECT {
	l := d.snippetManagerLayout()
	return box(l.list.Right-d.px(8), l.list.Top, d.px(6), l.list.Bottom-l.list.Top)
}

// snippetManagerClick 处理左键：行内动作与按钮。
func (d *nativeWindow) snippetManagerClick(hwnd uintptr, x, y int32) bool {
	l0 := d.snippetManagerLayout()
	if insideRect(d.snippetManagerScrollbarTrack(), x, y) {
		if d.snippetMgr.scrollBar.OnMouseDown(int(x), int(y)) {
			d.snippetMgr.scrollPressed = true
			setCapture.Call(hwnd)
			d.snippetMgr.scroll = snippetManagerScrollClamp(int32(d.snippetMgr.scrollBar.Pos),
				int32(len(d.snippetManagerVisibleItems()))*d.px(snippetMgrRowHeight), l0.list.Bottom-l0.list.Top)
			invalidatePopup(hwnd, nil)
		}
		return true
	}
	switch d.snippetManagerHit(x, y) {
	case "close", "footer-close":
		d.closeSnippetManager()
		return true
	case "add":
		d.snippetMgrPendingReturn = true
		d.snippetMgrReturnFilter = d.snippetMgr.filter
		d.snippetMgrReturnScroll = d.snippetMgr.scroll
		d.closeSnippetManager()
		d.openSnippetDialog(sqlstore.FavoriteItem{Kind: sqlstore.FavoriteKindSnippet})
		return true
	case "filter":
		if d.snippetMgr.filterHwnd != 0 {
			wapi.SetFocus(d.snippetMgr.filterHwnd)
		}
		return true
	}
	l := d.snippetManagerLayout()
	items := d.snippetManagerVisibleItems()
	idx, action := snippetManagerActionAt(l.list, d.snippetMgr.scroll, d.px(snippetMgrRowHeight), len(items), x, y)
	if idx < 0 || idx >= len(items) {
		return false
	}
	item := items[idx]
	switch action {
	case "copy":
		if clipboardWriter(d.hwnd, item.SQL) {
			d.setToast("已复制短语 SQL：" + firstNonEmpty(item.Trigger, item.Title))
		}
	case "del":
		if d.favoritesStore != nil &&
			snippetDeleteConfirm(d.hwnd, "确定删除 SQL 片段「"+firstNonEmpty(item.Trigger, item.Title)+"」吗？") &&
			d.favoritesStore.Remove(item.ID) == nil {
			d.snippetMgr.scroll = snippetManagerScrollClamp(d.snippetMgr.scroll,
				int32(len(items)-1)*d.px(snippetMgrRowHeight), l.list.Bottom-l.list.Top)
			invalidatePopup(hwnd, nil)
		}
	case "edit":
		d.snippetMgrPendingReturn = true
		d.snippetMgrReturnFilter = d.snippetMgr.filter
		d.snippetMgrReturnScroll = d.snippetMgr.scroll
		d.closeSnippetManager()
		d.openSnippetDialog(item)
	}
	return true
}

var _ = unsafe.Pointer(nil)
var isWindowEnabled = syscall.NewLazyDLL("user32.dll").NewProc("IsWindowEnabled")
