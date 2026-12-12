package main

// explorer_tooltip_windows.go · 收藏/历史行的 350ms SQL 预览浮层。

import (
	"strconv"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/sqlstore"
)

type explorerTooltip struct {
	key, text string
	x, y      int32
	w, h      int32
	visible   bool
}

const explorerTooltipDelay = 350 * time.Millisecond

func (d *nativeWindow) clearExplorerTooltip() {
	if d.explorerTipTimer != nil {
		d.explorerTipTimer.Stop()
		d.explorerTipTimer = nil
	}
	changed := d.explorerTip.visible || d.explorerTip.key != ""
	d.explorerTip = explorerTooltip{}
	if changed && d.app != nil && d.app.module == moduleSQL {
		d.invalidate()
	}
}

// updateExplorerTooltip 在鼠标移动时维护悬停键，并在 350ms 后显示 SQL 预览。
func (d *nativeWindow) updateExplorerTooltip(x, y int32) {
	if d == nil || d.app == nil || d.app.module != moduleSQL || !d.explorerV4 {
		return
	}
	s := d.app.currentSession()
	if s == nil || d.explorerMenu.open || d.snippetDlg.open || d.modal.open || d.connPicker.open {
		d.clearExplorerTooltip()
		return
	}
	if !inside(d.layout.sidebar, x, y) {
		d.clearExplorerTooltip()
		return
	}
	key, text := "", ""
	var rowRect wapi.RECT
	if h, ok := d.hits.at(x, y); ok {
		switch h.action.kind {
		case "explorer-fav", "explorer-fav-insert":
			key = "fav:" + h.action.a
			text = d.favoriteTooltip(s, h.action.a)
			rowRect = h.rect
		case "explorer-hist", "explorer-hist-insert":
			key = "hist:" + h.action.a
			text = d.historyTooltip(s, h.action.a)
			rowRect = h.rect
		case "explorer-node":
			// 对象树长名称被省略号截断时，悬停给出完整名称。
			if node := s.explorer.nodes[h.action.a]; node != nil {
				if k, t := d.explorerRowTooltip(node.label); k != "" {
					key, text, rowRect = k, t, h.rect
				}
			}
		}
	}
	if key == "" || strings.TrimSpace(text) == "" {
		d.clearExplorerTooltip()
		return
	}
	if d.explorerTip.key == key {
		d.explorerTip.x = x
		return
	}
	if d.explorerTipTimer != nil {
		d.explorerTipTimer.Stop()
	}
	d.explorerTip = explorerTooltip{key: key, text: text, x: x, y: rowRect.Bottom}
	d.explorerTipTimer = time.AfterFunc(explorerTooltipDelay, func() {
		d.postToUI(func() {
			if d.closed || d.explorerTip.key != key || d.app == nil || d.app.currentSession() != s {
				return
			}
			if !inside(d.layout.sidebar, d.windowHover.x, d.windowHover.y) {
				return
			}
			d.explorerTip.visible = true
			d.invalidate()
		})
	})
}

func (d *nativeWindow) favoriteTooltip(s *session, id string) string {
	if s == nil {
		return ""
	}
	if n := s.explorer.nodes[id]; n != nil {
		parts := nonEmptyStrings(n.entry.Database, n.entry.Schema, n.entry.Name)
		head := strings.Join(parts, ".")
		if head == "" {
			head = n.label
		}
		if n.entry.Detail != "" {
			return head + "\n" + n.entry.Detail
		}
		return head
	}
	if d.favoritesStore == nil {
		return ""
	}
	if it, ok := d.favoriteForID(s, id); ok {
		if it.Kind == sqlstore.FavoriteKindSnippet {
			return firstNonEmpty(it.SQL, it.Title)
		}
		return strings.Join(nonEmptyStrings(it.ConnName, it.Database, it.Schema, it.ObjectName), " · ")
	}
	return ""
}

func (d *nativeWindow) historyTooltip(s *session, raw string) string {
	idx, err := strconv.Atoi(raw)
	if err != nil || idx < 0 || idx >= len(s.explorer.hist) {
		return ""
	}
	h := s.explorer.hist[idx]
	if strings.TrimSpace(h.sql) == "" {
		return ""
	}
	return h.sql
}

// paintExplorerTooltip 在内容区绘制 SQL 预览；浮层不注册命中，不阻塞滚动/按钮。
func (d *nativeWindow) paintExplorerTooltip(dc uintptr, panel, content wapi.RECT, pal v4Palette) {
	tip := d.explorerTip
	if !tip.visible || strings.TrimSpace(tip.text) == "" {
		return
	}
	p, px := d.painter, d.px
	w := min(px(340), max(px(180), content.Right-content.Left-px(8)))
	lines := strings.Split(strings.ReplaceAll(tip.text, "\r\n", "\n"), "\n")
	if len(lines) > 7 {
		lines = append(lines[:7], "…")
	}
	h := px(30) + int32(len(lines))*px(15) + px(10)
	x := content.Left + px(4)
	if x+w > panel.Right-px(4) {
		x = panel.Right - w - px(4)
	}
	y := tip.y + px(4)
	if y+h > content.Bottom-px(4) {
		y = tip.y - h - px(18)
	}
	if y < content.Top+px(2) {
		y = content.Top + px(2)
	}
	r := box(x, y, w, h)
	// 阴影用两层偏移半透明底色替代，保持 GDI+ 轻量。
	aaFillRoundRect(dc, p, box(r.Left+px(2), r.Top+px(2), r.Right-r.Left, r.Bottom-r.Top), px(8), blendColor(pal.Surface, themeShadow, 0.18))
	aaFillRoundRect(dc, p, r, px(8), pal.Surface2)
	aaStrokeRoundRect(dc, p, r, px(8), pal.BorderStrong, 1)
	d.v4TextLeft(dc, box(r.Left+px(10), r.Top+px(6), r.Right-r.Left-px(20), px(18)), p.tableHead, pal.Text3, "SQL 预览")
	lineY := r.Top + px(26)
	for _, line := range lines {
		d.v4TextLeft(dc, box(r.Left+px(10), lineY, r.Right-r.Left-px(20), px(15)), p.status, pal.Text2, line)
		lineY += px(15)
	}
	tip.visible, tip.w, tip.h = true, w, h
	d.explorerTip = tip
}

// explorerRowTooltip 判断一行对象树名称是否会被截断；截断时返回 (key, 完整名称)。
func (d *nativeWindow) explorerRowTooltip(label string) (string, string) {
	if d == nil || strings.TrimSpace(label) == "" {
		return "", ""
	}
	dc, _, _ := getDC.Call(0)
	if dc == 0 {
		return "", ""
	}
	defer releaseDC.Call(0, dc)
	width := d.layout.sidebar.Right - d.layout.sidebar.Left
	if width <= 0 {
		width = d.px(268)
	}
	// 缩进 + 箭头 + 图标 + 右侧计数/菜单保留区。
	avail := width - d.px(96)
	if avail < d.px(80) {
		avail = d.px(80)
	}
	if textWidth(dc, d.painter.status, label) <= avail {
		return "", ""
	}
	return "node:" + label, label
}
