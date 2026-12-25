package main

// snippet_manager_model_windows.go · 管理弹窗的纯逻辑：筛选与行/按钮几何。
//
// 与绘制共用同一套计算，保证 -scrollY 偏移与命中区严格一致。

import (
	"strings"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/sqlstore"
)

const (
	snippetMgrRowHeight = 44
	snippetMgrActionW   = 24
	snippetMgrActionGap = 6
)

// snippetManagerFilterItems 按 Trigger / SQL / Title 大小写不敏感过滤；空词返回全部。
func snippetManagerFilterItems(items []sqlstore.FavoriteItem, query string) []sqlstore.FavoriteItem {
	q := strings.ToLower(strings.TrimSpace(query))
	out := make([]sqlstore.FavoriteItem, 0, len(items))
	for _, it := range items {
		if it.Kind != "" && it.Kind != sqlstore.FavoriteKindSnippet {
			continue
		}
		if q == "" || strings.Contains(strings.ToLower(it.Trigger), q) ||
			strings.Contains(strings.ToLower(it.SQL), q) ||
			strings.Contains(strings.ToLower(it.Title), q) {
			out = append(out, it)
		}
	}
	return out
}

// snippetManagerSnippets 返回本地全部片段。
func snippetManagerSnippets(store *sqlstore.FavoritesStore) []sqlstore.FavoriteItem {
	if store == nil {
		return nil
	}
	items := store.Items()
	out := make([]sqlstore.FavoriteItem, 0, len(items))
	for _, it := range items {
		if it.Kind == sqlstore.FavoriteKindSnippet {
			out = append(out, it)
		}
	}
	return out
}

// snippetManagerScrollClamp 把滚动偏移钳位在 [0, max]。
func snippetManagerScrollClamp(scroll, contentH, viewH int32) int32 {
	maxScroll := contentH - viewH
	if maxScroll < 0 {
		maxScroll = 0
	}
	if scroll < 0 {
		return 0
	}
	if scroll > maxScroll {
		return maxScroll
	}
	return scroll
}

// snippetManagerRow 返回第 index 行（含 3 个动作按钮）在屏幕/list 坐标下的矩形。
// scrollY 为当前纵向偏移；不可见行返回 ok=false。
func snippetManagerRow(list wapi.RECT, scrollY, dpi int32, index int) (row, copyBtn, editBtn, delBtn wapi.RECT, ok bool) {
	if index < 0 || list.Right <= list.Left || list.Bottom <= list.Top {
		return wapi.RECT{}, wapi.RECT{}, wapi.RECT{}, wapi.RECT{}, false
	}
	rowH := coreScale(snippetMgrRowHeight, dpi)
	buttonW := coreScale(snippetMgrActionW, dpi)
	gap := coreScale(snippetMgrActionGap, dpi)
	top := list.Top + int32(index)*rowH - scrollY
	row = wapi.RECT{Left: list.Left, Top: top, Right: list.Right, Bottom: top + rowH}
	if row.Bottom <= list.Top || row.Top >= list.Bottom {
		return wapi.RECT{}, wapi.RECT{}, wapi.RECT{}, wapi.RECT{}, false
	}
	btnY := top + (rowH-buttonW)/2
	// 右侧预留滚动条(8px)与间距，避免删除按钮被裁切/覆盖。
	base := list.Right - coreScale(20, dpi) - buttonW
	delBtn = box(base, btnY, buttonW, buttonW)
	editBtn = box(base-buttonW-gap, btnY, buttonW, buttonW)
	copyBtn = box(base-2*(buttonW+gap), btnY, buttonW, buttonW)
	return row, copyBtn, editBtn, delBtn, true
}

// snippetManagerActionAt 返回某点命中的行下标与动作（copy/edit/del）。
func snippetManagerActionAt(list wapi.RECT, scrollY, dpi int32, count int, x, y int32) (int, string) {
	if !insideRect(list, x, y) {
		return -1, ""
	}
	i := int((y - list.Top + scrollY) / coreScale(snippetMgrRowHeight, dpi))
	if i < 0 || i >= count {
		return -1, ""
	}
	_, cp, ed, del, _ := snippetManagerRow(list, scrollY, dpi, i)
	switch {
	case insideRect(cp, x, y):
		return i, "copy"
	case insideRect(ed, x, y):
		return i, "edit"
	case insideRect(del, x, y):
		return i, "del"
	}
	if x >= list.Right-coreScale(20, dpi) {
		return -1, "" // 右侧滚动条沟槽不属于行主体
	}
	return i, "row"
}
