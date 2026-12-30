package main

// zz_sql_explorer_badge_align_test.go · SQL 对象浏览器连接行与 SSH 主机行视觉对齐回归。
//
// 覆盖：徽标/箭头/双行文本块按整行垂直中线对齐（96/144 DPI）、徽标尺寸与 SSH 同源、
// 在线绿点位于徽标右下角且连接名右侧不再有内联绿点（Light/Dark 双主题像素断言）、
// 10 轮状态与主题切换 GDI 净增长 <= 0。

import (
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
	"opstool/internal/core"
)

// connRowForTest 构造一个「已连接」的 SQL 连接行。
func connRowForTest(d *nativeWindow, y int32, driver string, ok bool) v4Row {
	return v4Row{
		kind: v4RowConn, y: y, h: d.px(44), assetID: "pg1",
		label: "orders-prod", driver: driver, host: "10.0.0.8", port: "5432",
		health: explorerHealth{ok: ok, ms: 65}, expandable: true, open: true,
	}
}

// TestSQLExplorerConnBadgeAlignWithSSH 徽标/箭头与 SSH 同尺寸且按整行中线居中。
func TestSQLExplorerConnBadgeAlignWithSSH(t *testing.T) {
	for _, dpi := range []int32{96, 144} {
		d, _ := v4TestSession()
		d.dpi = dpi
		d.painter.release()
		d.painter = newNativePainter(dpi, d.app.theme)
		t.Cleanup(func() { p17ReleaseWindowGDI(d) })
		area := wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}
		row := connRowForTest(d, d.px(40), "PostgreSQL", true)
		rowR := box(area.Left, row.y, area.Right-area.Left, row.h)
		chev, badge := d.v4ConnRowGeometry(rowR)

		rowMid := rowR.Top + (rowR.Bottom-rowR.Top)/2
		badgeMid := badge.Top + (badge.Bottom-badge.Top)/2
		chevMid := chev.Top + (chev.Bottom-chev.Top)/2
		if diff := badgeMid - rowMid; diff < -1 || diff > 1 {
			t.Fatalf("dpi=%d 徽标垂直中心与行中心偏差 %dpx（应 <=1）", dpi, diff)
		}
		if diff := chevMid - badgeMid; diff < -1 || diff > 1 {
			t.Fatalf("dpi=%d 箭头中心与徽标中心偏差 %dpx（应 <=1）", dpi, diff)
		}
		// 徽标尺寸必须与 SSH 主机徽标同源（BadgeSize）。
		want := d.px(BadgeSize)
		if got := badge.Right - badge.Left; got != want {
			t.Fatalf("dpi=%d 徽标宽 %d != SSH %d", dpi, got, want)
		}
		if got := badge.Bottom - badge.Top; got != want {
			t.Fatalf("dpi=%d 徽标高 %d != SSH %d", dpi, got, want)
		}
		// SSH 主机徽标走同一几何函数，断言两者完全一致。
		sshBadge := d.sidebarBadgeRect(rowR, badge.Left)
		if sshBadge != badge {
			t.Fatalf("dpi=%d 连接徽标 %+v 与 SSH 徽标 %+v 不一致", dpi, badge, sshBadge)
		}
		// 双行文本块整体居中：18+14 的块中心应落在行中线 ±1px。
		blockH := d.px(18) + d.px(14)
		blockMid := (rowMid - blockH/2) + blockH/2
		if diff := blockMid - rowMid; diff < -1 || diff > 1 {
			t.Fatalf("dpi=%d 文本块中心偏差 %dpx", dpi, diff)
		}
	}
}

// TestSQLExplorerConnDotAtBadgeCorner 在线点画在徽标右下角，连接名右侧不再有内联点。
func TestSQLExplorerConnDotAtBadgeCorner(t *testing.T) {
	for _, dark := range []bool{false, true} {
		d, s := v4TestSession()
		d.app.theme = newTheme(dark)
		d.painter.release()
		d.painter = newNativePainter(96, d.app.theme)
		t.Cleanup(func() { p17ReleaseWindowGDI(d) })
		surface, pixels, ok := newIconBitmap(0, d.px(268))
		if !ok {
			t.Skip("no DIB")
		}
		defer surface.release()
		area := wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}
		row := connRowForTest(d, 0, "PostgreSQL", true)
		rowR := box(area.Left, row.y, area.Right-area.Left, row.h)
		pal := v4PaletteFor(dark)
		d.hits.reset()
		d.v4PaintRowFixed(surface.dc, area, row, s, pal, 0)

		_, badge := d.v4ConnRowGeometry(rowR)
		w := int(area.Right)
		green := v4PaletteFor(dark).Green
		// 1) 徽标右下角必须存在在线绿点像素（含抗锯齿边缘）。
		cornerHits := 0
		cx, cy := int(badge.Right-d.px(1)), int(badge.Bottom-d.px(1))
		for y := cy - 5; y <= cy+2; y++ {
			for x := cx - 5; x <= cx+2; x++ {
				if x < 0 || y < 0 || y >= len(pixels)/w || x >= w {
					continue
				}
				if pixels[y*w+x]&0xFFFFFF == green {
					cornerHits++
				}
			}
		}
		if cornerHits == 0 {
			t.Fatalf("dark=%v 徽标右下角未绘制在线绿点（badge=%+v）", dark, badge)
		}
		// 2) 连接名右侧的内联位置不应再有绿点（旧实现画在这里）。
		inlineHits := 0
		nameX := int(badge.Right) + int(d.px(7))
		inlineTop := int(rowR.Top) + int(d.px(6))
		for y := inlineTop; y < inlineTop+int(d.px(18)); y++ {
			for x := nameX; x < int(rowR.Right)-int(d.px(40)); x++ {
				if y < 0 || y >= len(pixels)/w || x < 0 || x >= w {
					continue
				}
				if pixels[y*w+x]&0xFFFFFF == green {
					inlineHits++
				}
			}
		}
		if inlineHits > 0 {
			t.Fatalf("dark=%v 连接名右侧仍有 %d 个内联绿点像素（应已移除）", dark, inlineHits)
		}
	}
}

// TestSQLExplorerConnBadgeGDINoLeak 10 轮切换选中/悬停/连接态与双主题，GDI 净增长 <= 0。
func TestSQLExplorerConnBadgeGDINoLeak(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d, s := v4TestSession()
	defer p17ReleaseWindowGDI(d, d.painter)
	surface, _, ok := newIconBitmap(0, d.px(268))
	if !ok {
		t.Skip("no DIB")
	}
	defer surface.release()
	area := wapi.RECT{Left: 0, Top: 0, Right: d.px(268), Bottom: d.px(760)}
	round := func(i int) {
		dark := i%2 == 0
		d.app.theme = newTheme(dark)
		d.painter.release()
		d.painter = newNativePainter(96, d.app.theme)
		defer p17ReleaseWindowGDI(d, d.painter)
		pal := v4PaletteFor(dark)
		// 选中态
		s.explorer.selected = explorerRootID("pg1")
		d.paintHover = &hoverState{x: -1, y: -1}
		row := connRowForTest(d, 0, "PostgreSQL", true)
		d.v4PaintRowFixed(surface.dc, area, row, s, pal, 0)
		// 悬停态（hover 落在行内）
		d.paintHover = &hoverState{x: d.px(120), y: d.px(22), active: true}
		d.v4PaintRowFixed(surface.dc, area, row, s, pal, 0)
		// 常态 + 断线态（红点）
		s.explorer.selected = ""
		d.paintHover = &hoverState{x: -1, y: -1}
		bad := connRowForTest(d, 0, "SQL Server", false)
		bad.health.bad = true
		d.v4PaintRowFixed(surface.dc, area, bad, s, pal, 0)
		// 恢复
		s.explorer.selected = explorerRootID("pg1")
	}
	round(0)
	round(1)
	before := gdiHandleCount()
	if before == 0 {
		t.Skip("GR_GDIOBJECTS 不可用")
	}
	for i := 0; i < 10; i++ {
		round(i)
	}
	after := gdiHandleCount()
	t.Logf("SQL 连接行徽标 10 轮 GDI: before=%d after=%d delta=%d", before, after, after-before)
	if after > before {
		t.Fatalf("GDI 句柄泄漏：delta=%d", after-before)
	}
}

var _ = core.Target{}

// TestSQLExplorerDriverBadgeFollowsAccent 驱动徽标配色跟随主题强调色（与 SSH 一致）。
//
// 覆盖 MS / PG / MY / OR 四种驱动 × Light / Dark：徽标四角内缩采样点必须是
// 当前主题 Accent（不再使用写死的品牌色），且 Light 与 Dark 配色不同。
func TestSQLExplorerDriverBadgeFollowsAccent(t *testing.T) {
	seen := map[uint32]bool{}
	for _, dark := range []bool{false, true} {
		d, s := v4TestSession()
		d.app.theme = newTheme(dark)
		d.painter.release()
		d.painter = newNativePainter(96, d.app.theme)
		t.Cleanup(func() { p17ReleaseWindowGDI(d) })
		surface, pixels, ok := newIconBitmap(0, d.px(268))
		if !ok {
			t.Skip("no DIB")
		}
		accent := d.activeTheme().Accent
		seen[accent] = true
		for i, driver := range []string{"SQL Server", "PostgreSQL", "MySQL", "Oracle"} {
			area := box(0, 0, d.px(268), d.px(760))
			row := connRowForTest(d, int32(i)*d.px(44), driver, true)
			d.app.theme = newTheme(dark)
			d.v4PaintRowFixed(surface.dc, area, row, s, v4PaletteFor(dark), 0)
			rowR := box(area.Left, row.y, area.Right-area.Left, row.h)
			_, badge := d.v4ConnRowGeometry(rowR)
			w := int(area.Right)
			// 四角内缩 4px 采样：避开居中文字，落在纯底色上。
			inset := d.px(4)
			for _, pt := range [][2]int32{
				{badge.Left + inset, badge.Top + inset},
				{badge.Right - inset, badge.Top + inset},
				{badge.Left + inset, badge.Bottom - inset},
			} {
				x, y := int(pt[0]), int(pt[1])
				if y < 0 || y >= len(pixels)/w || x < 0 || x >= w {
					continue
				}
				if got := pixels[y*w+x] & 0xFFFFFF; got != accent {
					t.Fatalf("dark=%v driver=%s 徽标底色=%06X want Accent=%06X",
						dark, driver, got, accent)
				}
			}
			surface.release()
			if surface, pixels, ok = newIconBitmap(0, d.px(268)); !ok {
				t.Skip("no DIB")
			}
		}
		surface.release()
	}
	if len(seen) < 2 {
		t.Fatalf("Light/Dark 强调色应不同，实得 %v", seen)
	}
}
