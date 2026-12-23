package main

// sql_empty_windows.go · SQL 模块「无标签页」上下文感知空态卡片。

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/twgh/xcgui/wapi"
)

type emptySnippet struct {
	modified time.Time
	name     string
	path     string
	sub      string
}

// sqlSnippets 读取本地保存的 SQL 片段（最多 3 条，按修改时间倒序）。
func (d *nativeWindow) sqlSnippets(limit int) []emptySnippet {
	path := d.workspaceConfigPath("ui.json")
	if path == "" {
		return nil
	}
	dir := filepath.Join(filepath.Dir(path), "snippets")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type item struct {
		emptySnippet
		mod time.Time
	}
	var items []item
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".sql") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			continue
		}
		name := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		items = append(items, item{emptySnippet: emptySnippet{modified: info.ModTime(), name: name, path: filepath.Join(dir, entry.Name()),
			sub: info.ModTime().Format("01-02 15:04")}, mod: info.ModTime()})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].mod.After(items[j].mod) })
	out := make([]emptySnippet, 0, limit)
	for i, it := range items {
		if i >= limit {
			break
		}
		out = append(out, it.emptySnippet)
	}
	return out
}

// emptyTargetText 返回左侧选中节点对应的目标文案（无选中返回空）。
func (d *nativeWindow) emptyTargetText() string {
	ctx := d.explorerSelectedNode
	if ctx.ConnID == "" {
		return ""
	}
	a := d.app.assetFor(ctx.ConnID)
	name := ctx.ConnID
	if a != nil {
		name = a.name
	}
	if ctx.Database != "" {
		return "当前目标：" + name + " / " + ctx.Database
	}
	return "当前目标：" + name
}

// paintSQLEmpty 绘制空态卡片（居中、双主题、矮屏降级）。
func (d *nativeWindow) paintSQLEmpty(dc uintptr, card wapi.RECT) {
	p, pal, px := d.painter, d.ws(), d.px
	contentW := px(280)
	cx := (card.Left + card.Right) / 2
	left := cx - contentW/2

	showShortcuts := card.Bottom-card.Top >= px(430)
	snippets := d.sqlSnippets(3)
	showSnippets := len(snippets) > 0 && card.Bottom-card.Top >= px(560)
	target := d.emptyTargetText()

	// 垂直布局：图标 → 标题 → 副标题 → 按钮 →（目标）→（快捷键）→（片段）
	total := px(44 + 14 + 22 + 6 + 20 + 18 + 34)
	if target != "" {
		total += px(10 + 24)
	}
	if showShortcuts {
		total += px(24 + 1 + 16 + 4*26)
	}
	if showSnippets {
		total += px(20 + 20 + int32(len(snippets))*30)
	}
	y := card.Top + (card.Bottom-card.Top)*45/100 - total/2
	minY := card.Top + px(24)
	if y < minY {
		y = minY
	}

	// 图标徽章：与公共空态组件一致的柔和圆底 + 强调色符号。
	c := d.painter.col()
	icon := box(cx-px(22), y, px(44), px(44))
	aaFillRoundRect(dc, p, icon, px(22), blendColor(c.CardSurface, c.AccentSoft, 0.62))
	aaStrokeRoundRect(dc, p, icon, px(22), blendColor(c.CardBorder, c.Accent, 0.16), 1)
	inner := box(icon.Left+px(12), icon.Top+px(12), px(20), px(20))
	aaStrokeRoundRect(dc, p, inner, px(3), pal.Accent, 1)
	p.hLine(dc, inner.Left+px(3), inner.Top+px(6), px(14), pal.Accent)
	p.hLine(dc, inner.Left+px(3), inner.Top+px(11), px(10), pal.Accent)
	y += px(44 + 14)

	// 标题 + 副标题
	p.textCenter(dc, box(card.Left, y, card.Right-card.Left, px(22)), p.font(FontEmptyTitle), pal.Text, "没有打开的查询脚本")
	y += px(22 + 6)
	p.textCenter(dc, box(card.Left, y, card.Right-card.Left, px(20)), p.body, pal.Text2, "从左侧选择数据库，或直接创建新的 SQL 查询")
	y += px(20 + 18)

	// 主操作按钮
	label := "新建查询"
	btnW := px(20) + px(12) + px(6) + textWidth(dc, p.bodyStrong, label) + px(20)
	btn := box(cx-btnW/2, y, btnW, px(34))
	hover := d.hoverIn(btn)
	from := pal.Accent
	to := pal.AccentHover
	if d.mouseDown && hover {
		from, to = pal.AccentPressed, pal.AccentPressed
	} else if hover {
		from, to = pal.AccentHover, pal.Accent
	}
	aaFillRoundRectGradient(dc, p, btn, px(7), from, to)
	aaStrokeRoundRect(dc, p, btn, px(7), blendColor(from, themeShadow, 0.25), 1)
	plus := box(btn.Left+px(20), btn.Top+(px(34)-px(12))/2, px(12), px(12))
	aaLine(dc, plus.Left, plus.Top+px(6), plus.Right, plus.Top+px(6), pal.AccentOnFill, 1.5)
	aaLine(dc, plus.Left+px(6), plus.Top, plus.Left+px(6), plus.Bottom, pal.AccentOnFill, 1.5)
	p.textLeft(dc, box(plus.Right+px(6), btn.Top, btn.Right-plus.Right-px(14), px(34)), p.bodyStrong, pal.AccentOnFill, label)
	d.hits.addFocus(btn, act("empty-new-query", "", 0), "新建查询")
	y += px(34)

	// 目标胶囊
	if target != "" {
		y += px(10)
		dot := themeIdleDot
		if a := d.app.assetFor(d.explorerSelectedNode.ConnID); a != nil {
			dot = themeSuccessMark
		}
		d.paintEmptyTargetPill(dc, cx, y, card.Right-card.Left, target, dot)
		y += px(24)
	}

	// 快捷键速查
	if showShortcuts {
		y = d.paintEmptyShortcutRows(dc, left, y, contentW, [][2]string{
			{"新建查询", "Ctrl + N"},
			{"执行 SQL", "F5 / Ctrl + Enter"},
			{"切换左侧栏", "Ctrl + B"},
			{"切换详情侧栏", "Ctrl + Shift + B"},
		})
	}

	// 最近片段
	if showSnippets {
		y += px(20)
		p.textLeft(dc, box(left, y, contentW, px(18)), p.status, pal.Text3, "最近片段")
		y += px(20)
		for _, snip := range snippets {
			row := box(left, y, contentW, px(30))
			if d.hoverIn(row) {
				aaFillRoundRect(dc, p, row, px(6), pal.Surface2)
			}
			aaStrokeRoundRect(dc, p, box(row.Left+px(4), row.Top+px(7), px(10), px(16)), px(2), pal.Text3, 1)
			p.textLeft(dc, box(row.Left+px(22), row.Top, contentW-px(120), px(30)), p.body, pal.Text, snip.name)
			p.textRight(dc, box(row.Left, row.Top, contentW-px(8), px(30)), p.status, pal.Text3, snip.sub)
			d.hits.addFocus(row, act("empty-snippet", snip.path, 0), "打开片段 "+snip.name)
			y += px(30)
		}
	}
}

func (d *nativeWindow) paintEmptyTargetPill(dc uintptr, cx, y, maxWidth int32, target string, dot uint32) {
	p, pal, px := d.painter, d.ws(), d.px
	pillW := min(maxWidth, px(31)+textWidth(dc, p.status, target))
	pill := box(cx-pillW/2, y, pillW, px(24))
	aaFillRoundRect(dc, p, pill, px(12), pal.Surface2)
	aaStrokeRoundRect(dc, p, pill, px(12), pal.Border, 1)
	aaCircleFill(dc, pill.Left+px(12), pill.Top+px(12), px(3), dot)
	p.textLeft(dc, box(pill.Left+px(19), pill.Top, pillW-px(26), px(24)), p.status, pal.Text2, target)
}

func (d *nativeWindow) paintEmptyShortcutRows(dc uintptr, left, y, width int32, rows [][2]string) int32 {
	p, pal, px := d.painter, d.ws(), d.px
	y += px(24)
	p.hLine(dc, left, y, width, pal.Border)
	y += px(1 + 16)
	for _, row := range rows {
		capW := min(width, textWidth(dc, p.font(FontKeycap), row[1])+px(14))
		p.textLeft(dc, box(left, y, max(0, width-max(px(140), capW+px(8))), px(26)), p.body, pal.Text2, row[0])
		cap := box(left+width-capW, y+px(3), capW, px(20))
		d.paintKeycap(dc, cap, row[1])
		y += px(26)
	}
	return y
}

// openEmptySnippet 在空态点击片段：新建标签并填入内容。
func (d *nativeWindow) openEmptySnippet(path string) {
	data, err := os.ReadFile(path)
	if err != nil {
		d.setToast("无法读取片段")
		return
	}
	ctx := d.explorerSelectedNode
	d.newExplorerQuery(ctx.ConnID, ctx.Database, strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), string(data))
	if ns := d.app.currentSession(); ns != nil {
		ns.ctxSchema = ctx.Schema
		ns.sourceKind = 2
		ns.sourcePath = path
	}
}

func (d *nativeWindow) paintKeycap(dc uintptr, r wapi.RECT, label string) {
	p, pal := d.painter, d.ws()
	edge := r
	edge.Top++
	edge.Bottom++
	aaFillRoundRect(dc, p, edge, d.px(4), pal.BorderStrong)
	aaFillRoundRect(dc, p, r, d.px(4), pal.Surface2)
	aaStrokeRoundRect(dc, p, r, d.px(4), pal.Border, 1)
	p.textCenter(dc, r, p.font(FontKeycap), pal.Text2, label)
}
