package main

// 资产页分类/卡片/详情视觉回归：纯布局几何 + 真实绘制命中。
//
// 覆盖常规与紧凑宽度、96–192 DPI、亮暗主题，断言分类行、
// 卡片动作和详情字段不重叠、不越界，且鼠标命中落到同一真实动作。

import (
	"runtime"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func assetsVisualScale(dpi int32) func(int32) int32 {
	return func(v int32) int32 { return (v*dpi + 48) / 96 }
}

func assetsVisualWindow(t *testing.T, dpi int32, dark bool) *nativeWindow {
	t.Helper()
	d := &nativeWindow{dpi: dpi, app: newAppState()}
	d.app.theme = newTheme(dark)
	d.painter = newNativePainter(dpi, d.app.theme)
	d.paintHover = &hoverState{}
	t.Cleanup(func() { p17ReleaseWindowGDI(d) })
	return d
}

func assetsVisualInside(child, parent wapi.RECT) bool {
	return child.Right > child.Left && child.Bottom > child.Top &&
		child.Left >= parent.Left && child.Top >= parent.Top &&
		child.Right <= parent.Right && child.Bottom <= parent.Bottom
}

func assetsVisualOverlap(a, b wapi.RECT) bool {
	return a.Right > a.Left && a.Bottom > a.Top && b.Right > b.Left && b.Bottom > b.Top &&
		a.Left < b.Right && b.Left < a.Right && a.Top < b.Bottom && b.Top < a.Bottom
}

func assetsVisualHit(d *nativeWindow, kind, id string) (hitRegion, bool) {
	for _, h := range d.hits.regions {
		if h.action.kind == kind && h.action.a == id {
			return h, true
		}
	}
	return hitRegion{}, false
}

func assetsVisualActionAt(d *nativeWindow, r wapi.RECT) (hitRegion, bool) {
	return d.hits.at((r.Left+r.Right)/2, (r.Top+r.Bottom)/2)
}

func assetsVisualSameAction(a, b action) bool {
	return a.kind == b.kind && a.a == b.a && a.b == b.b && a.n == b.n
}

func TestAssetsVisualCategoryGeometry(t *testing.T) {
	assets := []asset{
		{id: "sql-1", kind: moduleSQL},
		{id: "sql-2", kind: moduleSQL},
		{id: "api-1", kind: moduleAPI},
		{id: "ssh-1", kind: moduleSSH},
	}
	counts := assetCategoryCounts(assets)
	if counts["all"] != 4 || counts["sql"] != 2 || counts["api"] != 1 || counts["ssh"] != 1 {
		t.Fatalf("category counts = %+v", counts)
	}

	for _, dpi := range []int32{96, 120, 144, 192} {
		px := assetsVisualScale(dpi)
		for _, width := range []int32{268, 208} {
			area := box(0, 0, px(width), px(420))
			title, rows := assetCategoryLayout(area, "api", counts, px)
			if !assetsVisualInside(title, area) {
				t.Fatalf("%d DPI/%d 宽: category title %+v outside %+v", dpi, width, title, area)
			}
			if len(rows) != 4 {
				t.Fatalf("%d DPI/%d 宽: category rows = %d, want 4", dpi, width, len(rows))
			}
			seen := map[string]bool{}
			var previous wapi.RECT
			for i, row := range rows {
				seen[row.key] = true
				if !assetsVisualInside(row.row, area) {
					t.Fatalf("%d DPI/%d 宽: row %s outside area: %+v", dpi, width, row.key, row.row)
				}
				if i == 0 && row.row.Top < title.Bottom {
					t.Fatalf("%d DPI/%d 宽: first row overlaps title", dpi, width)
				}
				if i > 0 && row.row.Top < previous.Bottom {
					t.Fatalf("%d DPI/%d 宽: row %s overlaps previous row", dpi, width, row.key)
				}
				if !assetsVisualInside(row.icon, row.row) || !assetsVisualInside(row.labelRect, row.row) ||
					!assetsVisualInside(row.countRect, row.row) || !assetsVisualInside(row.accent, row.row) {
					t.Fatalf("%d DPI/%d 宽: row %s children outside row: %+v", dpi, width, row.key, row)
				}
				if row.labelRect.Right > row.countRect.Left {
					t.Fatalf("%d DPI/%d 宽: row %s label overlaps count", dpi, width, row.key)
				}
				if row.count != counts[row.key] {
					t.Fatalf("%d DPI/%d 宽: row %s count = %d, want %d", dpi, width, row.key, row.count, counts[row.key])
				}
				if row.selected != (row.key == "api") {
					t.Fatalf("%d DPI/%d 宽: row %s selected = %v", dpi, width, row.key, row.selected)
				}
				previous = row.row
			}
			for _, key := range []string{"all", "sql", "api", "ssh"} {
				if !seen[key] {
					t.Fatalf("%d DPI/%d 宽: category %q missing", dpi, width, key)
				}
			}
		}

		// 空间不足时不得登记越界行。
		tiny := box(0, 0, px(208), px(44))
		_, rows := assetCategoryLayout(tiny, "all", counts, px)
		for _, row := range rows {
			if !assetsVisualInside(row.row, tiny) {
				t.Fatalf("%d DPI 紧凑高度: row %s outside: %+v", dpi, row.key, row.row)
			}
		}
	}
}

func TestAssetsVisualCardGeometry(t *testing.T) {
	assets := []asset{
		{id: "sql", kind: moduleSQL, driver: "PostgreSQL", host: "orders.db.example", port: "5432", db: "orders", readOnly: true},
		{id: "api", kind: moduleAPI, driver: "API 集合", host: "123 个请求"},
		{id: "ssh", kind: moduleSSH, driver: "SSH 私钥", host: "2001:db8::1", port: "22"},
	}
	for _, dpi := range []int32{96, 120, 144, 192} {
		px := assetsVisualScale(dpi)
		for _, width := range []int32{300, 240, 208} {
			card := box(0, 0, px(width), px(assetTileHeight))
			for _, a := range assets {
				l := assetCardLayoutFor(card, a, a.readOnly, px)
				for name, r := range map[string]wapi.RECT{
					"icon": l.icon, "title": l.title, "status": l.status,
					"meta": l.meta, "address": l.address,
				} {
					if !assetsVisualInside(r, card) {
						t.Fatalf("%d DPI/%d 宽/%s: %s outside card: %+v", dpi, width, a.id, name, r)
					}
				}
				if l.title.Right > l.status.Left {
					t.Fatalf("%d DPI/%d 宽/%s: title overlaps status", dpi, width, a.id)
				}
				if a.readOnly {
					if !assetsVisualInside(l.readOnly, card) {
						t.Fatalf("%d DPI/%d 宽/%s: read-only badge outside card", dpi, width, a.id)
					}
					if assetsVisualOverlap(l.meta, l.readOnly) {
						t.Fatalf("%d DPI/%d 宽/%s: meta overlaps read-only badge", dpi, width, a.id)
					}
				}
				if !assetsVisualInside(l.actions.detail, card) ||
					!assetsVisualInside(l.actions.open, card) ||
					!assetsVisualInside(l.actions.more, card) {
					t.Fatalf("%d DPI/%d 宽/%s: action outside card: %+v", dpi, width, a.id, l.actions)
				}
				if assetsVisualOverlap(l.actions.detail, l.actions.open) ||
					assetsVisualOverlap(l.actions.open, l.actions.more) ||
					assetsVisualOverlap(l.actions.detail, l.actions.more) {
					t.Fatalf("%d DPI/%d 宽/%s: actions overlap: %+v", dpi, width, a.id, l.actions)
				}
				if l.actions.detail.Right > l.actions.open.Left || l.actions.open.Right > l.actions.more.Left {
					t.Fatalf("%d DPI/%d 宽/%s: actions not left-to-right: %+v", dpi, width, a.id, l.actions)
				}
				if assetsVisualOverlap(l.address, l.actions.detail) ||
					assetsVisualOverlap(l.address, l.actions.open) ||
					assetsVisualOverlap(l.address, l.actions.more) {
					t.Fatalf("%d DPI/%d 宽/%s: address overlaps actions", dpi, width, a.id)
				}
			}
		}
	}
}

func TestAssetsVisualAPIText(t *testing.T) {
	counted := asset{id: "api", kind: moduleAPI, driver: "API 集合", host: "7 个请求"}
	status, tone := assetStatusFor(counted, false)
	if status != "7 个请求" || tone != assetStatusAccent {
		t.Fatalf("API status = %q/%d", status, tone)
	}
	if got := assetAddressText(counted); got != "" {
		t.Fatalf("API request count leaked into address: %q", got)
	}
	if got := assetCardMeta(counted); strings.Contains(got, "个请求") {
		t.Fatalf("API request count duplicated in card meta: %q", got)
	}
	if n, ok := assetAPIRequestCount(counted); !ok || n != 7 {
		t.Fatalf("API request count = %d/%v", n, ok)
	}
	for _, field := range assetInfoFields(counted) {
		if strings.Contains(field.value, "个请求") {
			t.Fatalf("API request count duplicated in detail field %q=%q", field.label, field.value)
		}
	}

	for _, a := range []asset{
		{kind: moduleSQL, host: "db.example"},
		{kind: moduleSSH, host: "worker.example"},
		{kind: moduleAPI, host: "gateway.example", port: "443"},
	} {
		if got := assetAddressText(a); strings.HasSuffix(got, ":") {
			t.Fatalf("address %q has a trailing colon", got)
		}
	}

	ipv6 := asset{kind: moduleSSH, host: "2001:db8::1", port: "22"}
	if got, want := assetAddressText(ipv6), "[2001:db8::1]:22"; got != want {
		t.Fatalf("IPv6 address = %q, want %q", got, want)
	}
	redacted := asset{kind: moduleSSH, host: "ops:secret@db.example", port: "22"}
	if got := assetAddressText(redacted); strings.Contains(got, "secret") || got != "db.example:22" {
		t.Fatalf("credential-bearing address not redacted: %q", got)
	}

	sql := asset{kind: moduleSQL, driver: "PostgreSQL", host: "orders.db.example", port: "5432", db: "orders", readOnly: true}
	labels := map[string]bool{}
	for _, field := range assetInfoFields(sql) {
		labels[field.label] = true
	}
	for _, want := range []string{"驱动", "地址", "数据库", "权限"} {
		if !labels[want] {
			t.Fatalf("SQL detail field %q missing: %+v", want, assetInfoFields(sql))
		}
	}
}

func TestAssetsVisualActionHits(t *testing.T) {
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := assetsVisualWindow(t, dpi, dark)
			d.app.module = moduleAssets
			d.app.assets = []asset{
				{id: "sql", name: "orders-prod", kind: moduleSQL, driver: "PostgreSQL", host: "orders.db.example", port: "5432", db: "orders", readOnly: true},
				{id: "api", name: "gateway", kind: moduleAPI, driver: "API 集合", host: "7 个请求"},
				{id: "ssh", name: "worker", kind: moduleSSH, driver: "SSH 私钥", host: "worker.example", port: "22"},
			}
			d.hits.reset()
			d.paintAssets(0, box(0, 0, d.px(1200), d.px(800)))

			for _, a := range d.app.assets {
				card, ok := assetsVisualHit(d, "asset-select", a.id)
				if !ok {
					t.Fatalf("%d DPI dark=%v: card hit for %s missing", dpi, dark, a.id)
				}
				rects := map[string]wapi.RECT{}
				for _, kind := range []string{"asset-detail", "asset-open", "asset-more"} {
					h, found := assetsVisualHit(d, kind, a.id)
					if !found {
						t.Fatalf("%d DPI dark=%v: %s hit for %s missing", dpi, dark, kind, a.id)
					}
					if !assetsVisualInside(h.rect, card.rect) {
						t.Fatalf("%d DPI dark=%v: %s outside card: %+v", dpi, dark, kind, h.rect)
					}
					hit, found := assetsVisualActionAt(d, h.rect)
					if !found || !assetsVisualSameAction(hit.action, h.action) {
						t.Fatalf("%d DPI dark=%v: %s center resolves to %+v", dpi, dark, kind, hit.action)
					}
					rects[kind] = h.rect
				}
				for i, first := range []string{"asset-detail", "asset-open"} {
					second := []string{"asset-open", "asset-more"}[i]
					if assetsVisualOverlap(rects[first], rects[second]) {
						t.Fatalf("%d DPI dark=%v: %s overlaps %s", dpi, dark, first, second)
					}
				}
			}

			d.app.assetSelection = "sql"
			d.app.inventory.detailsOpen = true
			d.hits.reset()
			inspector := box(0, 0, d.px(320), d.px(520))
			d.paintAssetInspector(0, inspector)
			for _, kind := range []string{"asset-detail-close", "asset-detail", "asset-open", "asset-more"} {
				h, ok := assetsVisualHit(d, kind, condStr(kind == "asset-detail-close", "", "sql"))
				if !ok {
					t.Fatalf("%d DPI dark=%v: inspector %s missing", dpi, dark, kind)
				}
				if !assetsVisualInside(h.rect, inspector) {
					t.Fatalf("%d DPI dark=%v: inspector %s outside: %+v", dpi, dark, kind, h.rect)
				}
				hit, found := assetsVisualActionAt(d, h.rect)
				if !found || !assetsVisualSameAction(hit.action, h.action) {
					t.Fatalf("%d DPI dark=%v: inspector %s center resolves to %+v", dpi, dark, kind, hit.action)
				}
			}
			detail, _ := assetsVisualHit(d, "asset-detail", "sql")
			open, _ := assetsVisualHit(d, "asset-open", "sql")
			more, _ := assetsVisualHit(d, "asset-more", "sql")
			if assetsVisualOverlap(detail.rect, open.rect) || assetsVisualOverlap(open.rect, more.rect) ||
				assetsVisualOverlap(detail.rect, more.rect) {
				t.Fatalf("%d DPI dark=%v: inspector actions overlap", dpi, dark)
			}
		}
	}
}

func TestAssetsVisualInspectorGeometry(t *testing.T) {
	assets := []asset{
		{id: "sql", name: "orders-prod", kind: moduleSQL, driver: "PostgreSQL", host: "orders.db.example", port: "5432", db: "orders", readOnly: true},
		{id: "api", name: "gateway", kind: moduleAPI, driver: "REST API", host: "gateway.example", port: "443", db: "API 集合"},
		{id: "ssh", name: "worker", kind: moduleSSH, driver: "SSH 私钥", host: "2001:db8::1", port: "22"},
	}
	for _, dpi := range []int32{96, 120, 144, 192} {
		px := assetsVisualScale(dpi)
		for _, width := range []int32{320, 253} {
			panel := box(0, 0, px(width), px(520))
			for _, a := range assets {
				l := assetInspectorLayoutFor(panel, a, px)
				for name, r := range map[string]wapi.RECT{
					"title": l.title, "close": l.close, "icon": l.icon, "name": l.name,
					"status": l.status, "kind": l.kind, "identity divider": l.identityDivider,
					"actions divider": l.actionsDivider,
				} {
					if !assetsVisualInside(r, panel) {
						t.Fatalf("%d DPI/%d 宽/%s: %s outside panel: %+v", dpi, width, a.id, name, r)
					}
				}
				if l.title.Right > l.close.Left || l.name.Right > l.status.Left {
					t.Fatalf("%d DPI/%d 宽/%s: title/status header overlap", dpi, width, a.id)
				}
				if a.readOnly {
					if !assetsVisualInside(l.readOnly, panel) || l.kind.Right > l.readOnly.Left {
						t.Fatalf("%d DPI/%d 宽/%s: read-only badge overlaps kind line", dpi, width, a.id)
					}
				}
				if !assetsVisualInside(l.actions.detail, panel) ||
					!assetsVisualInside(l.actions.open, panel) ||
					!assetsVisualInside(l.actions.more, panel) {
					t.Fatalf("%d DPI/%d 宽/%s: inspector actions outside panel", dpi, width, a.id)
				}
				if assetsVisualOverlap(l.actions.detail, l.actions.open) ||
					assetsVisualOverlap(l.actions.open, l.actions.more) ||
					assetsVisualOverlap(l.actions.detail, l.actions.more) {
					t.Fatalf("%d DPI/%d 宽/%s: inspector actions overlap", dpi, width, a.id)
				}
				var lastField wapi.RECT
				for _, field := range l.fields {
					if !assetsVisualInside(field.label, panel) || !assetsVisualInside(field.value, panel) {
						t.Fatalf("%d DPI/%d 宽/%s: field outside panel: %+v", dpi, width, a.id, field)
					}
					if field.label.Right > field.value.Left {
						t.Fatalf("%d DPI/%d 宽/%s: field label overlaps value", dpi, width, a.id)
					}
					if assetsVisualOverlap(field.value, l.actions.detail) ||
						assetsVisualOverlap(field.value, l.actionsDivider) {
						t.Fatalf("%d DPI/%d 宽/%s: field overlaps footer", dpi, width, a.id)
					}
					lastField = field.value
				}
				if lastField.Bottom > 0 && lastField.Bottom > l.actionsDivider.Top {
					t.Fatalf("%d DPI/%d 宽/%s: fields cross actions divider", dpi, width, a.id)
				}
			}
		}
	}
}

func TestAssetsGridSymmetricMargins(t *testing.T) {
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		d := assetsVisualWindow(t, dpi, false)
		d.app.module = moduleAssets
		d.app.assets = nil
		for _, id := range strings.Fields("a b c d e f") {
			d.app.assets = append(d.app.assets, asset{id: id, name: id, kind: moduleSQL})
		}
		for _, tc := range []struct {
			width, sidebar int32
			cols           int
		}{{1707, 268, 4}, {1133, 268, 2}, {760, 257, 1}, {1280, 320, 3}, {1107, 208, 2}, {1108, 208, 2}, {1112, 208, 3}} {
			d.app.inventory.width = int(tc.sidebar)
			for offset := int32(0); offset <= 2; offset++ {
				area := box(7, 3, d.px(tc.width)+offset, d.px(680))
				d.hits.reset()
				d.paintAssets(0, area)
				side, grid := d.assetsFrame(area)
				var cards []wapi.RECT
				for _, h := range d.hits.regions {
					if h.action.kind == "asset-select" {
						cards = append(cards, h.rect)
					}
				}
				if len(cards) < tc.cols || cards[0].Left-side.Right != d.px(16) || area.Right-cards[tc.cols-1].Right != d.px(16) {
					t.Fatalf("dpi=%d width=%d grid=%+v cards=%+v", dpi, tc.width, grid, cards)
				}
				for i, b := range cards {
					first := cards[i%tc.cols]
					if !assetsVisualInside(b, grid) || b.Left != first.Left || b.Right != first.Right {
						t.Fatalf("misaligned card %d %+v", i, b)
					}
					if i%tc.cols != 0 && b.Left-cards[i-1].Right != d.px(assetTileGap) {
						t.Fatalf("gap at %d %+v", i, cards)
					}
					if delta := (b.Right - b.Left) - (cards[0].Right - cards[0].Left); delta < -1 || delta > 1 {
						t.Fatalf("column width delta=%d", delta)
					}
				}
			}
		}
	}
}

func assertAssetScrollReachable(t *testing.T, d *nativeWindow, paint func()) {
	t.Helper()
	inv := &d.app.inventory
	seen := map[string]bool{}
	for {
		for _, h := range d.hits.regions {
			if h.action.kind == "asset-select" {
				if !assetsVisualInside(h.rect, inv.viewport) {
					t.Fatal("asset hit outside viewport")
				}
				seen[h.action.a] = true
			}
		}
		if inv.scroll >= inv.scrollMax {
			break
		}
		d.moveAssetRows(1)
		paint()
	}
	if len(seen) != 24 {
		t.Fatalf("reachable cards: %d", len(seen))
	}
	inv.scroll = 0
	paint()
}

func TestAssetsHeaderStripAndCardHoverBottomBorderPixels(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 144} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			d.app.module = moduleAssets
			d.app.assets = []asset{
				{id: "a1", name: "orders-pg", kind: moduleSQL, driver: "PostgreSQL", host: "10.0.0.1", port: "5432", db: "orders"},
				{id: "a2", name: "billing-pg", kind: moduleSQL, driver: "PostgreSQL", host: "10.0.0.2", port: "5432", db: "billing"},
				{id: "a3", name: "audit-pg", kind: moduleSQL, driver: "PostgreSQL", host: "10.0.0.3", port: "5432", db: "audit"},
			}
			c := d.painter.col()
			area := box(0, 0, d.px(1400), d.px(1000))
			edge := area.Right
			surface, pixels, ok := newIconBitmap(0, edge)
			if !ok {
				t.Fatal("DIB")
			}
			pixelAt := func(x, y int32) uint32 { return pixels[int(y)*int(edge)+int(x)] & 0xffffff }
			repaint := func() {
				d.hits.reset()
				d.paintAssets(surface.dc, area)
				flushIconGDI.Call()
			}
			findCard := func(id string) wapi.RECT {
				h, ok := assetsVisualHit(d, "asset-select", id)
				if !ok {
					t.Fatalf("card %s hit missing", id)
				}
				return h.rect
			}

			// 1. Header strip background consistency and canvas side gutters.
			repaint()
			side, cards := d.assetsFrame(area)
			headerTop := cards.Top - d.px(16)
			headerBgLeft := side.Right
			sampleX := headerBgLeft + d.px(520)
			topPixel := pixelAt(sampleX, headerTop+d.px(6))
			botPixel := pixelAt(sampleX, headerTop+d.px(32))
			if topPixel != c.Panel || botPixel != c.Panel || topPixel != botPixel {
				t.Fatalf("dpi=%d dark=%v header strip seam: top=%06x bottom=%06x want Panel=%06x", dpi, dark, topPixel, botPixel, c.Panel)
			}
			if line := pixelAt(sampleX, headerTop+d.px(40)-1); line != c.SoftBorder {
				t.Fatalf("dpi=%d dark=%v header bottom line=%06x want SoftBorder=%06x", dpi, dark, line, c.SoftBorder)
			}
			gutterY := headerTop + d.px(60)
			if got := pixelAt(side.Right+d.px(8), gutterY); got != c.PageCanvas {
				t.Fatalf("dpi=%d dark=%v left gutter=%06x want PageCanvas=%06x", dpi, dark, got, c.PageCanvas)
			}
			if got := pixelAt(area.Right-d.px(8), gutterY); got != c.PageCanvas {
				t.Fatalf("dpi=%d dark=%v right gutter=%06x want PageCanvas=%06x", dpi, dark, got, c.PageCanvas)
			}

			// 2. Normal state keeps its micro bottom edge; hover/selected keep full border loop.
			card := findCard("a1")
			midX := (card.Left + card.Right) / 2
			midY := (card.Top + card.Bottom) / 2
			if got := pixelAt(midX, card.Bottom-1); got != c.CardBottomEdge {
				t.Fatalf("dpi=%d dark=%v normal bottom=%06x want CardBottomEdge=%06x", dpi, dark, got, c.CardBottomEdge)
			}

			d.windowHover.update(midX, midY, true)
			repaint()
			card = findCard("a1")
			if got := pixelAt(midX, card.Bottom-1); got != c.CardHoverBorder || got == c.CardBottomEdge {
				t.Fatalf("dpi=%d dark=%v hover bottom=%06x want CardHoverBorder=%06x (not CardBottomEdge=%06x)", dpi, dark, got, c.CardHoverBorder, c.CardBottomEdge)
			}

			d.windowHover.update(0, 0, false)
			d.app.assetSelection = "a1"
			repaint()
			card = findCard("a1")
			if got := pixelAt(midX, card.Bottom-1); got != c.Accent || got == c.CardBottomEdge {
				t.Fatalf("dpi=%d dark=%v selected bottom=%06x want Accent=%06x (not CardBottomEdge=%06x)", dpi, dark, got, c.Accent, c.CardBottomEdge)
			}

			surface.release()
			d.painter.release()
		}
	}
}
