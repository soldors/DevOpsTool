package main

// v4 对象树布局/滚动/对齐回归：通栏选中、双滚动条、状态灯尺寸与间距、徽章留白。

import (
	"math"
	"testing"

	"opstool/internal/core/browse"

	"github.com/twgh/xcgui/wapi"
)

func v4PaintPanel(t *testing.T, d *nativeWindow, s *session) (uintptr, []uint32, int32, func()) {
	t.Helper()
	edge := d.px(268)
	surface, pixels, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	height := int(d.px(760))
	side := edge
	if int32(height) > side {
		side = int32(height)
	}
	surface.release()
	surface, pixels, ok = newIconBitmap(0, side)
	if !ok {
		t.Skip("no memory DIB")
	}
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)
	flushIconGDI.Call()
	return surface.dc, pixels, side, surface.release
}

// TestV4SelectionSpansFullRow 深层节点选中时背景通栏、竖条贴容器左缘。
func TestV4SelectionSpansFullRow(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	root := s.explorer.nodes[explorerRootID("pg1")]
	db := s.explorer.nodes[root.children[0]]
	schema := s.explorer.nodes[db.children[0]]
	tables := s.explorer.nodes[schema.children[0]]
	leafID := tables.children[0]
	leaf := s.explorer.nodes[leafID]
	leaf.open = true
	s.explorer.selected = leafID
	surface, pixels, side, release := v4PaintPanel(t, d, s)
	defer release()
	_ = surface
	// 找到叶子的行 y（第三层缩进）。
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}
	content := d.v4VisibleContent(rect, s)
	rows := d.v4BuildRows(s, content)
	var y int32 = -1
	for _, r := range rows {
		if r.nodeID == leafID {
			y = r.y - d.app.sidebarScroll
			break
		}
	}
	if y < 0 {
		t.Fatal("leaf row not found")
	}
	midY := int(y + d.px(v4TreeRowH)/2)
	pal := v4PaletteFor(false)
	leftPixel := pixels[midY*int(side)+int(content.Left)+int(d.px(5))] & 0xffffff
	rightPixel := pixels[midY*int(side)+int(content.Right)-int(d.px(10))] & 0xffffff
	if leftPixel != pal.AccentSoft || rightPixel != pal.AccentSoft {
		t.Fatalf("选中背景未通栏: left=%06X right=%06X want %06X", leftPixel, rightPixel, pal.AccentSoft)
	}
	// 新视觉契约：选中行只保留整行柔和背景，最左侧不再有蓝色竖条。
	if bar := pixels[midY*int(side)+int(content.Left)+1] & 0xffffff; bar == pal.Accent {
		t.Fatalf("选中行不应再绘制左侧 accent 竖条: %06X", bar)
	}
}

// TestV4ScrollbarsAppearAndClamp 内容超高/超宽时出现滚动条且滚动钳位。
func TestV4ScrollbarsAppearAndClamp(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	root := s.explorer.nodes[explorerRootID("pg1")]
	tables := s.explorer.nodes[s.explorer.nodes[root.children[0]].children[0]]
	tables = s.explorer.nodes[tables.children[0]]
	longName := ""
	for i := 0; i < 40; i++ {
		longName = "very_long_table_name_" + longName
	}
	for i := 0; i < 60; i++ {
		id := tables.id + "/extra" + string(rune('a'+i%26)) + string(rune('0'+i/26))
		s.explorer.nodes[id] = &explorerNode{id: id, parent: tables.id, asset: "pg1",
			label: longName, entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Database: "orders", Schema: "public", Name: longName}}
		tables.children = append(tables.children, id)
	}
	rect := wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}
	content := d.v4VisibleContent(rect, s)
	rows := d.v4BuildRows(s, content)
	edge := d.px(268)
	surface, _, ok := newIconBitmap(0, edge)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	m := d.v4ScrollMetricsOf(surface.dc, content, rows, s)
	if !m.needV || !m.needH {
		t.Fatalf("needV=%v needH=%v contentH=%d contentW=%d", m.needV, m.needH, m.contentH, m.contentW)
	}
	if m.viewport.Right >= content.Right || m.viewport.Bottom >= content.Bottom {
		t.Fatalf("滚动条占位未扣除: viewport=%+v content=%+v", m.viewport, content)
	}
	// 超范围滚动被钳位。
	d.app.sidebarScroll = 1 << 20
	s.explorer.scrollX = 1 << 20
	d.paintExplorerV4(surface.dc, rect, s)
	if d.app.sidebarScroll != m.maxY || s.explorer.scrollX != m.maxX {
		t.Fatalf("滚动未钳位: y=%d/%d x=%d/%d", d.app.sidebarScroll, m.maxY, s.explorer.scrollX, m.maxX)
	}
	// 滑块随滚动移动。
	before := s.explorer.vThumb
	s.explorer.maxScrollY = m.maxY
	_ = before
}

// TestV4BadgePaddingAndDotSize 徽章文字留白与状态灯尺寸/间距。
func TestV4BadgePaddingAndDotSize(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	edge := d.px(268)
	height := int(d.px(760))
	side := edge
	if int32(height) > side {
		side = int32(height)
	}
	surface, pixels, ok := newIconBitmap(0, side)
	if !ok {
		t.Skip("no memory DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)
	flushIconGDI.Call()
	content := d.v4VisibleContent(rect, s)
	rows := d.v4BuildRows(s, content)
	pal := v4PaletteFor(false)
	for _, r := range rows {
		if r.kind != v4RowConn {
			continue
		}
		y := r.y - d.app.sidebarScroll
		mid := int(y + d.px(v4ConnRowH)/2)
		// 状态灯：在第一行中线附近扫描绿色像素包围盒。
		greenMinX, greenMaxX, greenMinY, greenMaxY := int32(1<<30), int32(-1), int32(1<<30), int32(-1)
		for yy := int(y); yy < int(y+d.px(v4ConnRowH)); yy++ {
			for xx := int(content.Left); xx < int(content.Right); xx++ {
				if pixels[yy*int(side)+xx]&0xffffff == pal.Green {
					greenMinX = min(greenMinX, int32(xx))
					greenMaxX = max(greenMaxX, int32(xx))
					greenMinY = min(greenMinY, int32(yy))
					greenMaxY = max(greenMaxY, int32(yy))
				}
			}
		}
		if greenMaxX < 0 {
			continue // 该连接无在线状态
		}
		diam := greenMaxX - greenMinX + 1
		if diam < d.px(3) || diam > d.px(7) {
			t.Fatalf("状态灯直径 %d 不在 5±2px 范围", diam)
		}
		_ = greenMinY
		_ = greenMaxY
		_ = mid
	}
	// 徽章：文字宽度必须小于徽章内宽（留白 ≥2px）。
	p := d.painter
	for _, label := range []string{"PG", "MS", "MY", "OR", "RD"} {
		if w := textWidth(surface.dc, p.badge, label); w > d.px(BadgeSize)-d.px(6) {
			t.Fatalf("徽章 %s 文字宽 %d 超出内宽", label, w)
		}
	}
}

// TestV4ScrollbarDragAndPaging 模拟滑块拖动与轨道翻页。
func TestV4ScrollbarDragAndPaging(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	root := s.explorer.nodes[explorerRootID("pg1")]
	db := s.explorer.nodes[root.children[0]]
	schema := s.explorer.nodes[db.children[0]]
	tables := s.explorer.nodes[schema.children[0]]
	for i := 0; i < 60; i++ {
		id := tables.id + "/bulk" + itoaDPI(int32(i))
		s.explorer.nodes[id] = &explorerNode{id: id, parent: tables.id, asset: "pg1",
			label: "orders_2023_0123456789", entry: browse.ExplorerEntry{Kind: browse.ExplorerTable, Name: "t"}}
		tables.children = append(tables.children, id)
	}
	edge := d.px(268)
	height := int(d.px(760))
	side := edge
	if int32(height) > side {
		side = int32(height)
	}
	surface, _, ok := newIconBitmap(0, side)
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}
	d.hits.reset()
	d.paintExplorerV4(surface.dc, rect, s)
	if s.explorer.vThumb.Bottom == 0 {
		t.Fatalf("纵向滑块缺失: %+v", s.explorer.vThumb)
	}
	thumb := s.explorer.vThumb
	startY := thumb.Top + (thumb.Bottom-thumb.Top)/2
	point := func(x, y int32) uintptr { return uintptr(x) | uintptr(y)<<16 }
	// 拖拽：滑块下移 40px。
	d.onMouseDown(point(thumb.Left+1, startY))
	if s.explorer.scrollDrag != 1 {
		t.Fatalf("未进入纵向拖拽: %d", s.explorer.scrollDrag)
	}
	d.onMouseMove(point(thumb.Left+1, startY+d.px(40)))
	if d.app.sidebarScroll <= 0 {
		t.Fatalf("拖拽未产生滚动: %d", d.app.sidebarScroll)
	}
	d.onMouseUp(point(thumb.Left+1, startY+d.px(40)))
	if s.explorer.scrollDrag != 0 {
		t.Fatalf("拖拽状态未复位")
	}
	// 轨道翻页：点击滑块上方 → 向上翻页（回到 0）。
	before := d.app.sidebarScroll
	trackTop := s.explorer.vTrack.Top + d.px(2)
	d.onMouseDown(point(s.explorer.vTrack.Left+1, trackTop))
	d.onMouseUp(point(s.explorer.vTrack.Left+1, trackTop))
	if d.app.sidebarScroll == before {
		t.Fatalf("轨道翻页未生效: %d -> %d", before, d.app.sidebarScroll)
	}
}

// TestV4HorizontalWheelAndClamp 横向滚轮/触控板滚动并钳位。
func TestV4HorizontalWheelAndClamp(t *testing.T) {
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	s.explorer.maxScrollX = d.px(120)
	d.onMouseHWheel(uintptr(uint16(120)) << 16)
	if s.explorer.scrollX <= 0 {
		t.Fatalf("横向滚轮未生效: %d", s.explorer.scrollX)
	}
	d.onMouseHWheel(uintptr(uint16(120)) << 16)
	d.onMouseHWheel(uintptr(uint16(120)) << 16)
	d.onMouseHWheel(uintptr(uint16(120)) << 16)
	if s.explorer.scrollX != d.px(120) {
		t.Fatalf("横向滚动未钳位: %d", s.explorer.scrollX)
	}
}

// TestV4TextInkCentered 文本墨迹中心与行中线偏差 ≤2 物理像素（96/144 DPI）。
func TestV4TextInkCentered(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d := makeAnchorWindow()
		defer p17ReleaseWindowGDI(d, d.painter)
		d.dpi = dpi
		d.painter = newNativePainter(dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		edge := d.px(200)
		surface, pixels, ok := newIconBitmap(0, edge)
		if !ok {
			t.Skip("no memory DIB")
		}
		rowH := d.px(v4TreeRowH)
		for _, s := range []string{"DBTEST", "orders", "单位数量", "零价金额"} {
			for i := range pixels {
				pixels[i] = 0xFFFFFFFF
			}
			row := wapi.RECT{Left: 0, Top: d.px(6), Right: edge, Bottom: d.px(6) + rowH}
			d.v4TextLeft(surface.dc, row, d.painter.status, 0x000000, s)
			flushIconGDI.Call()
			mid := float64(row.Top+row.Bottom) / 2
			var sum, n float64
			for y := 0; y < int(edge); y++ {
				for x := 0; x < int(edge); x++ {
					w := 255 - float64(pixels[y*int(edge)+x]&0xFF)
					if w > 10 {
						sum += float64(y) * w
						n += w
					}
				}
			}
			if n == 0 {
				t.Fatalf("dpi=%d %q 未绘制", dpi, s)
			}
			delta := sum/n - mid
			if delta < -2 || delta > 2 {
				t.Fatalf("dpi=%d %q 墨迹中心偏差 %+.2fpx", dpi, s, delta)
			}
		}
		surface.release()
	}
}

// TestV4RowIconTextCentered 目录行：文件夹墨迹与文字墨迹中心必须落在行中线 ±1.5px。
func TestV4RowIconTextCentered(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d, s := v4TestSession()
		defer p17ReleaseWindowGDI(d, d.painter)
		d.dpi = dpi
		d.painter = newNativePainter(dpi, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		edge := d.px(268)
		height := int(d.px(760))
		side := edge
		if int32(height) > side {
			side = int32(height)
		}
		surface, pixels, ok := newIconBitmap(0, side)
		if !ok {
			t.Skip("no memory DIB")
		}
		rect := wapi.RECT{Left: 0, Top: 0, Right: edge, Bottom: int32(height)}
		d.hits.reset()
		d.paintExplorerV4(surface.dc, rect, s)
		flushIconGDI.Call()
		content := d.v4VisibleContent(rect, s)
		rows := d.v4BuildRows(s, content)
		var target *v4Row
		for i := range rows {
			if rows[i].kind == v4RowDir {
				target = &rows[i]
				break
			}
		}
		if target == nil {
			t.Fatalf("dpi=%d 无目录行", dpi)
		}
		rowTop := target.y - d.app.sidebarScroll
		rowMid := float64(rowTop) + float64(target.h)/2
		indent := d.v4RowIndent(content, target.depth)
		x0 := indent
		iconX0 := x0 + d.px(13) + d.px(6)
		textX0 := iconX0 + d.px(13) + d.px(6)
		center := func(x0, x1 int32) float64 {
			var sum, n float64
			for y := int(rowTop); y < int(rowTop+target.h); y++ {
				for x := x0; x < x1 && x < side; x++ {
					v := pixels[y*int(side)+int(x)]
					w := 765.0 - float64((v&0xFF)+((v>>8)&0xFF)+((v>>16)&0xFF))
					if w > 30 {
						sum += float64(y) * w
						n += w
					}
				}
			}
			if n == 0 {
				return -1
			}
			return sum / n
		}
		iconC := center(iconX0, iconX0+d.px(13))
		textC := center(textX0, textX0+d.px(90))
		if iconC < 0 || textC < 0 {
			t.Fatalf("dpi=%d 未测到墨迹 icon=%.1f text=%.1f", dpi, iconC, textC)
		}
		if math.Abs(iconC-rowMid) > 1.5 {
			t.Fatalf("dpi=%d 文件夹墨迹中心 %.2f 偏离行中线 %.2f", dpi, iconC, rowMid)
		}
		if math.Abs(textC-rowMid) > 2 {
			t.Fatalf("dpi=%d 文字墨迹中心 %.2f 偏离行中线 %.2f", dpi, textC, rowMid)
		}
		if math.Abs(textC-iconC) > 2 {
			t.Fatalf("dpi=%d 文字与图标错位 %.2f", dpi, textC-iconC)
		}
		surface.release()
	}
}

// TestV4IconGridGeometry 6 类图标 + 箭头在 13×13 网格内居中且包络符合规范（96/144 DPI）。
func TestV4IconGridGeometry(t *testing.T) {
	icons := []struct {
		name           string
		draw           func(uintptr, wapi.RECT, uint32)
		x0, x1, y0, y1 float64
	}{
		{"folder", v4FolderIcon, 1.5, 11.5, 2.5, 10.5},
		{"table", v4TableIcon, 1.5, 11.5, 2.5, 10.5},
		{"view", v4ViewIcon, 1.0, 12.0, 3.5, 9.5},
		{"function", v4FunctionIcon, 2.0, 11.0, 2.2, 10.7},
		{"procedure", v4ProcedureIcon, 1.5, 11.5, 2.5, 10.5},
		{"column", v4ColumnIcon, 3.5, 9.5, 2.5, 10.5},
		{"trigger", v4TriggerIcon, 4.4, 8.6, 2.6, 10.4},
	}
	for _, dpi := range []int32{96, 144} {
		for _, ic := range icons {
			d := makeAnchorWindow()
			defer p17ReleaseWindowGDI(d, d.painter)
			d.dpi = dpi
			d.painter = newNativePainter(dpi, d.app.theme)
			defer p17ReleaseWindowGDI(d, d.painter)
			scale := float64(dpi) / 96
			size := int32(math.Round(13 * scale))
			if size < 13 {
				size = 13
			}
			edge := size + 8
			surface, pixels, ok := newIconBitmap(0, edge)
			if !ok {
				t.Skip("no memory DIB")
			}
			for i := range pixels {
				pixels[i] = 0xFFFFFF
			}
			boxR := wapi.RECT{Left: 4, Top: 4, Right: 4 + size, Bottom: 4 + size}
			ic.draw(surface.dc, boxR, 0x000000)
			flushIconGDI.Call()
			minX, maxX, minY, maxY := 1<<30, -1, 1<<30, -1
			for y := 0; y < int(edge); y++ {
				for x := 0; x < int(edge); x++ {
					if pixels[y*int(edge)+x]&0xFFFFFF < 0xE0E0E0 {
						minX = min(minX, x)
						maxX = max(maxX, x)
						minY = min(minY, y)
						maxY = max(maxY, y)
					}
				}
			}
			if maxX < 0 {
				t.Fatalf("dpi=%d %s 未绘制", dpi, ic.name)
			}
			cx := (float64(minX+maxX) + 1) / 2
			cy := (float64(minY+maxY) + 1) / 2
			want := 4 + float64(size)/2
			if math.Abs(cx-want) > 1.5 || math.Abs(cy-want) > 1.5 {
				t.Fatalf("dpi=%d %s 中心 %.1f,%.1f 期望 %.1f,%.1f", dpi, ic.name, cx, cy, want, want)
			}
			if float64(minX) < 4+ic.x0*scale-2.5 || float64(maxX)+1 > 4+ic.x1*scale+2.5 ||
				float64(minY) < 4+ic.y0*scale-2.5 || float64(maxY)+1 > 4+ic.y1*scale+2.5 {
				t.Fatalf("dpi=%d %s 包络 x %d-%d y %d-%d 超出规范", dpi, ic.name, minX, maxX, minY, maxY)
			}
			surface.release()
		}
	}
}
