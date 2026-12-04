package main

// sql_explorer_v4_fix_windows.go · 对象树对齐 / 状态灯 / 双滚动条 / 图标修正。
//
// 统一基准：每行以 midY = row.Top + row.h/2 垂直居中放置箭头、图标与胶囊；
// 选中/Hover 背景通栏铺满，主题色竖条固定在容器左边缘；双滚动条按需显示并支持拖拽。

import (
	"fmt"
	"math"
	"strings"
	"unsafe"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/core/browse"
	"opstool/internal/sqlstore"
)

// v4ScrollMetrics 描述当前视口、内容尺寸、滚动范围与滚动条几何。
type v4ScrollMetrics struct {
	viewport           wapi.RECT // 扣除滚动条占位后的绘制区域
	contentH, contentW int32
	maxY, maxX         int32
	needV, needH       bool
	vTrack, vThumb     wapi.RECT
	hTrack, hThumb     wapi.RECT
}

// v4RowWidth 计算单行完整宽度（缩进 + 图标 + 文本 + 右侧信息 + 内边距）。
func (d *nativeWindow) v4RowWidth(dc uintptr, row v4Row, s *session, content wapi.RECT) int32 {
	p, px := d.painter, d.px
	var w int32
	if row.kind == v4RowConn {
		w = px(14) + px(7) + px(20) + px(7) // 箭头 + 徽章 + 间距
		w += textWidth(dc, p.table, row.label)
		w += px(6) + px(10) + px(52) // 状态灯 + 延迟胶囊 + 边距
		w += textWidth(dc, p.status, row.host+":"+row.port)
	} else if row.kind == v4RowDir || row.kind == v4RowLeaf {
		w = d.v4RowIndent(content, row.depth) - content.Left
		w += px(12) + px(6) + px(13) + px(6) // 箭头 + 图标 + 间距
		w += textWidth(dc, p.status, row.label)
		w += px(10) + px(40) // 计数/星标 + 右边距
	} else {
		w = content.Right - content.Left
	}
	return w
}

// v4ScrollMetricsOf 依据行与视口计算滚动条是否出现及滑块位置。
func (d *nativeWindow) v4ScrollMetricsOf(dc uintptr, content wapi.RECT, rows []v4Row, s *session) v4ScrollMetrics {
	px := d.px
	var m v4ScrollMetrics
	m.viewport = content
	if len(rows) == 0 {
		return m
	}
	last := rows[len(rows)-1]
	m.contentH = last.y + last.h - content.Top
	for _, row := range rows {
		if w := d.v4RowWidth(dc, row, s, content); w > m.contentW {
			m.contentW = w
		}
	}
	bar := px(10)
	viewH := content.Bottom - content.Top
	m.needV = m.contentH > viewH
	if m.needV {
		m.viewport.Right -= bar
	}
	m.needH = m.contentW > m.viewport.Right-m.viewport.Left
	if m.needH {
		m.viewport.Bottom -= bar
	}
	// 横向滚动条出现后再复核纵向。
	m.needV = m.contentH > m.viewport.Bottom-m.viewport.Top
	if m.needV && m.viewport.Right == content.Right {
		m.viewport.Right -= bar
	}
	m.maxX = max(0, m.contentW-(m.viewport.Right-m.viewport.Left))
	m.maxY = max(0, m.contentH-(m.viewport.Bottom-m.viewport.Top))
	if m.needV {
		m.vTrack = box(content.Right-bar, m.viewport.Top, bar, m.viewport.Bottom-m.viewport.Top)
		thumbH := max(px(28), (m.viewport.Bottom-m.viewport.Top)*(m.viewport.Bottom-m.viewport.Top)/max(1, m.contentH))
		thumbH = min(thumbH, m.vTrack.Bottom-m.vTrack.Top)
		m.vThumb = box(m.vTrack.Left+px(2), m.vTrack.Top, bar-px(4), thumbH)
	}
	if m.needH {
		m.hTrack = box(m.viewport.Left, content.Bottom-bar, m.viewport.Right-m.viewport.Left, bar)
		thumbW := max(px(28), (m.viewport.Right-m.viewport.Left)*(m.viewport.Right-m.viewport.Left)/max(1, m.contentW))
		thumbW = min(thumbW, m.hTrack.Right-m.hTrack.Left)
		m.hThumb = box(m.hTrack.Left, m.hTrack.Top+px(2), thumbW, bar-px(4))
	}
	return m
}

// v4ThumbOffset 计算滑块沿轨道可移动距离并按滚动比例定位。
func v4ThumbOffset(trackLen, thumbLen, maxScroll, scroll int32) int32 {
	if maxScroll <= 0 || trackLen <= thumbLen {
		return 0
	}
	return (trackLen - thumbLen) * scroll / maxScroll
}

// v4ScrollFromThumb 把滑块位移换算为滚动值。
func v4ScrollFromThumb(trackLen, thumbLen, maxScroll, offset int32) int32 {
	if trackLen <= thumbLen {
		return 0
	}
	v := offset * maxScroll / (trackLen - thumbLen)
	return max(0, min(maxScroll, v))
}

// v4PaintScrollbars 绘制按需出现的纵向/横向滚动条并注册拖拽/翻页命中。
func (d *nativeWindow) v4PaintScrollbars(dc uintptr, m v4ScrollMetrics, s *session, pal v4Palette) {
	p, px := d.painter, d.px
	if m.needV {
		aaFillRoundRect(dc, p, m.vTrack, px(3), pal.Surface3)
		off := v4ThumbOffset(m.vTrack.Bottom-m.vTrack.Top, m.vThumb.Bottom-m.vThumb.Top, m.maxY, d.app.sidebarScroll)
		thumb := box(m.vThumb.Left, m.vThumb.Top+off, m.vThumb.Right-m.vThumb.Left, m.vThumb.Bottom-m.vThumb.Top)
		thick := px(6)
		if d.hoverIn(m.vTrack) || s.explorer.scrollDrag == 1 {
			thick = px(8)
			thumb.Left = m.vTrack.Right - px(1) - thick
			thumb.Right = m.vTrack.Right - px(1)
		}
		col := v4SlimThumbColor(pal, d.app.theme.dark, s.explorer.scrollDrag == 1, d.hoverIn(m.vTrack))
		aaFillRoundRect(dc, p, thumb, max(1, thick/2), col)
		d.hits.add(m.vTrack, act("explorer-scroll-v-page", "", s.id), "纵向翻页")
		d.hits.addFocus(thumb, act("explorer-scroll-v", "", s.id), "拖动纵向滚动条")
		s.explorer.vTrack, s.explorer.vThumb = m.vTrack, thumb
	}
	if m.needH {
		aaFillRoundRect(dc, p, m.hTrack, px(3), pal.Surface3)
		off := v4ThumbOffset(m.hTrack.Right-m.hTrack.Left, m.hThumb.Right-m.hThumb.Left, m.maxX, s.explorer.scrollX)
		thumb := box(m.hThumb.Left+off, m.hThumb.Top, m.hThumb.Right-m.hThumb.Left, m.hThumb.Bottom-m.hThumb.Top)
		thick := px(6)
		if d.hoverIn(m.hTrack) || s.explorer.scrollDrag == 2 {
			thick = px(8)
			thumb.Top = m.hTrack.Bottom - px(1) - thick
			thumb.Bottom = m.hTrack.Bottom - px(1)
		}
		col := v4SlimThumbColor(pal, d.app.theme.dark, s.explorer.scrollDrag == 2, d.hoverIn(m.hTrack))
		aaFillRoundRect(dc, p, thumb, max(1, thick/2), col)
		d.hits.add(m.hTrack, act("explorer-scroll-h-page", "", s.id), "横向翻页")
		d.hits.addFocus(thumb, act("explorer-scroll-h", "", s.id), "拖动横向滚动条")
		s.explorer.hTrack, s.explorer.hThumb = m.hTrack, thumb
	}
}

func v4SlimThumbColor(pal v4Palette, dark, dragging, hover bool) uint32 {
	base := uint32(0x475569)
	alpha := 0.30
	if dark {
		base, alpha = 0x94A3B8, 0.28
	}
	if hover {
		alpha += 0.20
	}
	if dragging {
		alpha = 0.68
	}
	return blendColor(pal.Surface3, base, alpha)
}

// v4ObjectIconFixed 字段用列图标、表/视图等用对象图标；表节点不再使用文件夹图标。
func v4ObjectIconFixed(dc uintptr, r wapi.RECT, n *explorerNode, color uint32) {
	if n == nil {
		v4TableIcon(dc, r, color)
		return
	}
	switch n.entry.Kind {
	case browse.ExplorerColumn:
		v4ColumnIcon(dc, r, color)
	case browse.ExplorerTable:
		v4TableIcon(dc, r, color)
	case browse.ExplorerView:
		v4ViewIcon(dc, r, color)
	case browse.ExplorerFunction:
		v4FunctionIcon(dc, r, color)
	case browse.ExplorerProcedure:
		v4ProcedureIcon(dc, r, color)
	case browse.ExplorerTrigger:
		v4TriggerIcon(dc, r, color)
	case browse.ExplorerDatabase, browse.ExplorerSchema:
		v4FolderIcon(dc, r, color)
	default:
		if n.request.Kind != "" || len(n.children) > 0 {
			v4FolderIcon(dc, r, color)
		} else {
			v4TableIcon(dc, r, color)
		}
	}
}

// v4ColumnIcon 列/字段：6×8 竖向单列框 + 列头分隔线（13×13 网格）。
func v4ColumnIcon(dc uintptr, r wapi.RECT, color uint32) {
	c, release := v4IconBegin(dc, r, color)
	defer release()
	if c.pen == 0 {
		return
	}
	c.roundRect(3.5, 2.5, 6.0, 8.0, 1.2)
	c.line(3.5, 5.5, 9.5, 5.5)
}

// v4PaintRowFixed 按统一中线绘制一行：通栏背景、左缘竖条、居中图标与文本、精确状态灯。
func (d *nativeWindow) v4PaintRowFixed(dc uintptr, viewport wapi.RECT, row v4Row, s *session, pal v4Palette, scrollX int32) {
	p, px := d.painter, d.px
	rowR := box(viewport.Left, row.y, viewport.Right-viewport.Left, row.h)
	midY := rowR.Top + (rowR.Bottom-rowR.Top)/2
	hover := d.hoverIn(rowR)
	selectedBar := func(h int32) {
		aaFillRoundRect(dc, p, box(viewport.Left, midY-h/2, px(3), h), px(2), pal.Accent)
	}

	switch row.kind {
	case v4RowSearchAction:
		if hover {
			aaFillRoundRect(dc, p, rowR, px(6), pal.Surface3)
		}
		p.textLeft(dc, inset(rowR, px(8), 0), p.status, pal.Accent, row.label)
		d.hits.addFocus(rowR, d.explorerHit(s, row.meta, row.nodeID), row.label)
		return
	case v4RowHint:
		d.v4TextLeft(dc, box(rowR.Left+px(8), rowR.Top, rowR.Right-rowR.Left-px(16), rowR.Bottom-rowR.Top), p.status, pal.Text3, row.label)
		return
	case v4RowSection:
		d.v4TextLeft(dc, box(rowR.Left+px(4), rowR.Top, rowR.Right-rowR.Left-px(8), rowR.Bottom-rowR.Top), p.tableHead, pal.Text3, row.label)
		if row.hasCount {
			h := px(16)
			v4CountPillAt(d, dc, rowR, midY-h/2, row.count, pal)
		}
		return
	case v4RowFav, v4RowHist:
		fill := pal.Surface
		if hover {
			fill = pal.Surface3
		}
		aaFillRoundRect(dc, p, rowR, px(7), fill)
		iconR := box(rowR.Left+px(9), rowR.Top+px(9), px(14), px(14))
		if row.kind == v4RowFav {
			v4StarIcon(dc, iconR, pal.Orange, true)
		} else {
			v4ClockIcon(dc, iconR, historyStatusColor(row.status, pal))
		}
		// 双行布局：标题 14px / 次行 12px；右侧保留状态与悬停插入按钮。
		titleR := box(iconR.Right+px(9), rowR.Top+px(4), rowR.Right-iconR.Right-px(94), px(22))
		d.v4TextLeft(dc, titleR, p.table, pal.Text, row.label)
		detail := row.meta
		if row.kind == v4RowHist {
			bits := []string{}
			if row.sub != "" {
				bits = append(bits, row.sub)
			}
			if row.db != "" {
				bits = append(bits, row.db)
			}
			if row.durationMs > 0 {
				bits = append(bits, fmt.Sprintf("%d ms", row.durationMs))
			}
			if row.rowCount > 0 {
				bits = append(bits, fmt.Sprintf("%d 行", row.rowCount))
			}
			detail = strings.Join(bits, " · ")
			if row.status != sqlstore.HistorySuccess && row.meta != "" {
				detail = historyStatusLabel(row.status) + " · " + row.meta
			}
		} else if row.sub != "" {
			if detail != "" {
				detail += " · "
			}
			detail += row.sub
		}
		detailR := box(iconR.Right+px(9), rowR.Top+px(26), rowR.Right-iconR.Right-px(94), px(17))
		d.v4TextLeft(dc, detailR, p.status, pal.Text3, detail)
		if row.kind == v4RowHist && !hover {
			label, color := historyStatusLabel(row.status), historyStatusColor(row.status, pal)
			pillW := textWidth(dc, p.status, label) + px(12)
			pill := box(rowR.Right-px(8)-pillW, rowR.Top+px(16), pillW, px(18))
			aaFillRoundRect(dc, p, pill, px(9), blendColor(fill, color, 0.14))
			p.textCenter(dc, pill, p.status, color, label)
		}
		if row.pinned {
			pinR := box(rowR.Right-px(30), rowR.Top+px(4), px(14), px(14))
			v4PinIcon(dc, pinR, pal.Accent)
		}
		kind := "explorer-fav"
		if row.kind == v4RowHist {
			kind = "explorer-hist"
		}
		// 行主体先登记，插入按钮后登记，保证按钮位于命中栈顶。
		d.hits.addFocus(rowR, act(kind, favKey(row), s.id), row.label)
		if hover {
			btn := box(rowR.Right-px(30), rowR.Top+(rowR.Bottom-rowR.Top-px(24))/2, px(24), px(24))
			aaFillRoundRect(dc, p, btn, px(6), pal.AccentSoft)
			v4PlusIcon(dc, box(btn.Left+px(6), btn.Top+px(6), px(12), px(12)), pal.Accent)
			insertKind := "explorer-fav-insert"
			if row.kind == v4RowHist {
				insertKind = "explorer-hist-insert"
			}
			d.hits.addFocus(btn, act(insertKind, favKey(row), s.id), "插入到编辑器")
		}
		return
	}

	if row.kind == v4RowConn {
		fill := pal.Surface
		if s.explorer.selected == explorerRootID(row.assetID) {
			fill = pal.AccentSoft
		} else if hover {
			fill = pal.Surface3
		}
		aaFillRoundRect(dc, p, rowR, px(7), fill)
		if s.explorer.selected == explorerRootID(row.assetID) {
			selectedBar(px(20))
		}
		// 双行连接节点：箭头与驱动徽章对齐第一行（名称）中线，而不是整行中线。
		line1Center := rowR.Top + px(6) + px(9)
		chev := box(rowR.Left+px(8), line1Center-px(14)/2, px(14), px(14))
		v4Chevron(dc, chev, row.open, pal.Text3)
		badgeSize := px(20)
		badge := box(chev.Right+px(7), line1Center-badgeSize/2, badgeSize, badgeSize)
		v4DriverBadge(d, dc, badge, row.driver)
		nameX := badge.Right + px(7) - scrollX
		firstLine := box(nameX, rowR.Top+px(6), rowR.Right-nameX-px(60), px(18))
		// 状态灯横坐标：以实际渲染宽度为基准，且不越过延迟胶囊。
		nameW := textWidth(dc, p.table, row.label)
		maxNameW := firstLine.Right - nameX
		if maxNameW < 0 {
			maxNameW = 0
		}
		shownW := min(nameW, maxNameW)
		if row.health.ok || row.health.bad {
			// 直径约 5px：半径取 (5+1)/2=3（96 DPI 下 6px，含抗锯齿边缘视觉约 5px）。
			dotR := max(2, (px(5)+1)/2)
			haloR := max(dotR+2, px(5))
			dotCX := nameX + shownW + px(6)
			dotColor := pal.Green
			if row.health.bad {
				dotColor = pal.Red
			} else if row.health.ms > 500 {
				dotColor = pal.Orange
			}
			dotCY := rowR.Top + px(6) + px(9)
			aaCircleFill(dc, dotCX, dotCY, haloR, blendColor(fill, dotColor, 0.25))
			aaCircleFill(dc, dotCX, dotCY, dotR, dotColor)
		}
		d.v4TextLeft(dc, firstLine, p.table, pal.Text, row.label)
		host := row.host
		if row.port != "" {
			host += ":" + row.port
		}
		p.textLeft(dc, box(nameX, rowR.Top+px(24), rowR.Right-nameX-px(60), px(14)), p.status, pal.Text3, host)
		latency := "—"
		if row.health.ms > 0 {
			latency = fmtIntMs(row.health.ms)
		}
		pillW := textWidth(dc, p.status, latency) + px(10)
		pill := box(rowR.Right-px(8)-pillW, midY-px(8), pillW, px(16))
		aaFillRoundRect(dc, p, pill, px(4), pal.Surface3)
		latColor := pal.Text3
		if s.explorer.selected == explorerRootID(row.assetID) {
			latColor = pal.Accent
		}
		p.textCenter(dc, pill, p.status, latColor, latency)
		// 行主体：单击仅选中（不展开）；左侧箭头单独负责展开/折叠。
		d.hits.addFocus(rowR, act("explorer-select-conn", row.assetID, s.id), row.label)
		// 箭头热区后加入 -> 命中优先级高于行主体；不小于 20×20 逻辑像素。
		arrowH := max32(px(20), min32(rowR.Bottom-rowR.Top, px(24)))
		arrowW := max32(px(20), px(22))
		d.hits.addFocus(box(rowR.Left+px(2), rowR.Top+(rowR.Bottom-rowR.Top-arrowH)/2, arrowW, arrowH),
			act("explorer-toggle-conn", row.assetID, s.id), row.label+" 展开/折叠")
		d.hits.addFocus(box(rowR.Right-px(22), rowR.Top, px(22), rowR.Bottom-rowR.Top),
			d.explorerHit(s, "explorer-menu", explorerRootID(row.assetID)), row.label+" 菜单")
		return
	}

	// 目录 / 叶子：背景通栏，内容按深度缩进。
	fill := pal.Surface
	selected := row.nodeID != "" && s.explorer.selected == row.nodeID
	if selected {
		fill = pal.AccentSoft
	} else if hover {
		fill = pal.Surface3
	}
	aaFillRoundRect(dc, p, rowR, px(6), fill)
	if selected {
		selectedBar(px(14))
	}
	x := v4RowContentX(d.v4RowIndent(viewport, row.depth), scrollX)
	if row.expandable {
		chevH := px(13)
		chev := box(x, int32(math.Round(float64(midY)-float64(chevH)/2)), chevH, chevH)
		v4Chevron(dc, chev, row.open, pal.Text3)
		x = chev.Right + px(6)
	} else {
		x += px(18)
	}
	// 图标墨迹高度 13px，按 rowMidY 中心取整（避免半像素抖动）。
	iconH := px(13)
	iconTop := int32(math.Round(float64(midY) - float64(iconH)/2))
	iconR := box(x, iconTop, iconH, iconH)
	v4ObjectIconFixed(dc, iconR, s.explorer.nodes[row.nodeID], pal.Text3)
	x = iconR.Right + px(6)
	textColor := pal.Text3
	if row.kind == v4RowLeaf {
		textColor = pal.Text2
	}
	if selected {
		textColor = pal.Accent
	}
	// 右侧保留区：Hover 星标 / 计数胶囊 / 行数元数据，避免文字与胶囊重叠。
	reserve := px(30)
	if hover || row.hasCount || row.meta != "" {
		reserve = px(48)
	}
	nameR := box(x, rowR.Top, rowR.Right-x-reserve, rowR.Bottom-rowR.Top)
	d.v4TextLeft(dc, nameR, p.status, textColor, row.label)

	// 悬停星标已移除：收藏统一从右键菜单进入，避免误触与长表名冲突。
	if row.hasCount {
		h := px(16)
		v4CountPillAt(d, dc, rowR, midY-h/2, row.count, pal)
	} else if row.meta != "" {
		p.textRight(dc, box(rowR.Left, rowR.Top, rowR.Right-rowR.Left-px(8), rowR.Bottom-rowR.Top), p.status, pal.Text3, row.meta)
	}

	if row.nodeID != "" {
		// 行主体：单击仅选中 + 上下文/Inspector，不展开、不发远程目录请求。
		bodyAction := d.explorerHit(s, "explorer-node", row.nodeID)
		d.hits.addFocus(rowR, bodyAction, row.label)
		if row.expandable {
			// 左侧箭头独立命中区（后加入 -> 优先于行主体），不小于 20×20。
			arrowH := max32(px(20), min32(rowR.Bottom-rowR.Top, px(24)))
			arrowW := max32(px(20), px(22))
			d.hits.addFocus(box(rowR.Left, rowR.Top+(rowR.Bottom-rowR.Top-arrowH)/2, arrowW, arrowH),
				d.explorerHit(s, "explorer-toggle", row.nodeID), row.label+" 展开/折叠")
		}
		d.hits.addFocus(box(rowR.Right-px(22), rowR.Top, px(22), rowR.Bottom-rowR.Top),
			d.explorerHit(s, "explorer-menu", row.nodeID), row.label+" 菜单")
	}
}

// v4CountPillAt 在指定 y 绘制数量胶囊（高度 16px，垂直居中于行中线）。
func v4CountPillAt(d *nativeWindow, dc uintptr, row wapi.RECT, top int32, count int64, pal v4Palette) {
	if count <= 0 {
		return
	}
	p, px := d.painter, d.px
	text := formatCount(count)
	w := textWidth(dc, p.status, text) + px(10)
	pill := box(row.Right-px(8)-w, top, w, px(16))
	aaFillRoundRect(dc, p, pill, px(8), pal.Surface4)
	p.textCenter(dc, pill, p.status, pal.Text3, text)
}

func fmtIntMs(ms int64) string { return fmt.Sprintf("%dms", ms) }

// historyStatusLabel 给历史状态一个短标签，避免只靠颜色传达状态。
func historyStatusLabel(st sqlstore.HistoryStatus) string {
	switch st {
	case sqlstore.HistorySuccess:
		return "成功"
	case sqlstore.HistoryBlockedRO:
		return "只读拦截"
	case sqlstore.HistoryCanceled:
		return "已取消"
	default:
		return "失败"
	}
}

func historyStatusColor(st sqlstore.HistoryStatus, pal v4Palette) uint32 {
	switch st {
	case sqlstore.HistorySuccess:
		return pal.Green
	case sqlstore.HistoryCanceled:
		return pal.Text3
	case sqlstore.HistoryBlockedRO:
		return pal.Orange
	default:
		return pal.Red
	}
}

// v4PinIcon 绘制 13×13 置顶图钉（线性描边，避免小块实心色）。
func v4PinIcon(dc uintptr, r wapi.RECT, color uint32) {
	size := r.Right - r.Left
	cx := (r.Left + r.Right) / 2
	top := r.Top + size/10
	half := max(2, size*3/14)
	headH := max(2, size*4/14)
	aaLine(dc, cx-half, top, cx+half, top, color, 1.3)
	aaLine(dc, cx-half, top, cx-half, top+headH, color, 1.3)
	aaLine(dc, cx+half, top, cx+half, top+headH, color, 1.3)
	aaLine(dc, cx-half, top+headH, cx+half, top+headH, color, 1.3)
	aaLine(dc, cx, top+headH, cx, r.Bottom-2, color, 1.3)
}

// v4TextMetrics 返回字体行高与下降部高度（用于 CJK 视觉居中）。
func v4TextMetrics(dc uintptr, font uintptr) (int32, int32) {
	if dc == 0 || font == 0 {
		return 0, 0
	}
	var tm struct {
		Height, Ascent, Descent, InternalLeading, ExternalLeading int32
		AveCharWidth, MaxCharWidth                                int32
		Weight, Overhang, DigitizedAspectX, DigitizedAspectY      int32
		FirstChar, LastChar, DefaultChar, BreakChar               uint16
		Italic, Underlined, StruckOut, PitchAndFamily             byte
		CharSet                                                   byte
		_                                                         [2]byte
	}
	prev, _, _ := selectObject.Call(dc, font)
	if ok, _, _ := v4GetTextMetrics.Call(dc, uintptr(unsafe.Pointer(&tm))); ok == 0 {
		if prev != 0 {
			selectObject.Call(dc, prev)
		}
		return 0, 0
	}
	if prev != 0 {
		selectObject.Call(dc, prev)
	}
	return tm.Height, tm.Descent
}

var v4GetTextMetrics = gdi32.NewProc("GetTextMetricsW")

// v4TextLeft 绘制文本并按下降部下移半个下降部，使中文与图标中线对齐。
func (d *nativeWindow) v4TextLeft(dc uintptr, rect wapi.RECT, font uintptr, color uint32, s string) {
	h, descent := v4TextMetrics(dc, font)
	shift := int32(0)
	if h > 0 && descent > 0 {
		shift = max(0, descent/4) // 实测校准：纯 descent/2 会让中文偏低约 1.5px
	}
	// 统一四舍五入，避免半像素导致上下抖动。
	r := rect
	r.Top = int32(math.Round(float64(rect.Top) + float64(shift)))
	r.Bottom = int32(math.Round(float64(rect.Bottom) + float64(shift)))
	d.painter.textLeft(dc, r, font, color, s)
}

// v4RowContentX 把行缩进与横向滚动偏移合成为内容起点 X。
// 抽出为纯函数，确保"绘制偏移"与"滚动值"使用同一份换算（联审 11）。
func v4RowContentX(indent, scrollX int32) int32 { return indent - scrollX }
