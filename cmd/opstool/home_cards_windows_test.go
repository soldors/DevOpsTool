package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/twgh/xcgui/wapi"

	"opstool/internal/homemon"
)

func TestHomeOverviewNavigation(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	for _, key := range []string{"sql", "api", "ssh", "all"} {
		d.app.module = moduleHome
		inv := &d.app.inventory
		inv.search, inv.env, inv.cardRow, inv.detailsOpen = "old", "prod", 9, true
		d.homeAction(act2("home", "overview", key))
		if d.app.module != moduleAssets || inv.kind != key || inv.env != "all" || inv.search != "" || inv.cardRow != 0 || inv.detailsOpen {
			t.Fatal(key, *inv)
		}
	}
}
func TestHomeTraceSources(t *testing.T) {
	d := &nativeWindow{dpi: 96, app: newAppState()}
	dir := t.TempDir()
	d.app.tracer.snapshotDir = dir
	d.app.tracer.sessions = []*tracerSession{{id: 4, connName: "active", started: time.Now()}}
	file := filepath.Join(dir, "db-a-20261216-101112.json")
	for _, path := range []string{file, filepath.Join(dir, "other.json")} {
		if err := os.WriteFile(path, []byte("not decoded"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	d.app.module = moduleHome
	d.enterHome()
	d.home.sideOffset = 3
	d.homeAction(act("home", "filter", 4))
	rows := d.home.items
	if len(rows) != 2 || d.home.sideOffset != 0 {
		t.Fatal(rows)
	}
	found := false
	for _, v := range rows {
		if v.id == file && v.name == "快照 · db-a" && v.at.Hour() == 10 {
			found = true
		} else if v.traceID != 4 {
			t.Fatal(v)
		}
	}
	if !found {
		t.Fatal(rows)
	}
}
func TestHomeIndependentScroll(t *testing.T) {
	d := &nativeWindow{app: newAppState()}
	h := &d.home
	h.pinList, h.side = box(100, 10, 80, 100), box(10, 10, 80, 100)
	h.pinLimit, h.sideLimit = 2, 2
	d.scrollHome(wapi.POINT{X: 120, Y: 30}, -120)
	if h.pinOffset != 1 || h.sideOffset != 0 {
		t.Fatal("pin scroll")
	}
	d.scrollHome(wapi.POINT{X: 20, Y: 30}, -120)
	if h.pinOffset != 1 || h.sideOffset != 1 {
		t.Fatal("recent scroll")
	}
}

func TestHomeStatusBarDotFollowsPauseAndError(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dark := range []bool{false, true} {
		d := uiGateWindow(96, dark)
		d.app.module = moduleHome
		c := d.painter.col()
		cases := []struct {
			name    string
			paused  bool
			warning string
			text    string
			dot     uint32
		}{
			{"ready", false, "", "首页 · 就绪", c.Success},
			{"paused", true, "", "首页 · 已暂停", c.Warning},
			{"paused beats warning", true, "采集失败", "首页 · 已暂停", c.Warning},
			{"error", false, "采集失败", "首页 · 采集失败", c.Danger},
		}
		edge := d.px(600)
		surface, pixels, ok := newIconBitmap(0, edge)
		if !ok {
			t.Fatal("DIB")
		}
		bar := box(0, 0, d.px(400), d.px(28))
		mid := (bar.Top + bar.Bottom) / 2
		dotX, dotY := bar.Left+d.px(14)+d.px(3), mid
		for _, tc := range cases {
			d.home.mon.Paused = tc.paused
			d.home.mon.History = []homemon.Snapshot{{At: time.Now(), Warning: tc.warning}}
			text, dot := d.homeStatusBarSummary()
			if text != tc.text || dot != tc.dot {
				t.Fatalf("dark=%v %s summary=(%q,%06x) want (%q,%06x)", dark, tc.name, text, dot, tc.text, tc.dot)
			}
			d.painter.fillRect(surface.dc, box(0, 0, edge, edge), c.Rail)
			d.paintStatusBar(surface.dc, layout{statusBar: bar})
			flushIconGDI.Call()
			// Find a pixel near the status dot matching the semantic dot color.
			found := false
			for y := dotY - 2; y <= dotY+2; y++ {
				for x := dotX - 2; x <= dotX+2; x++ {
					if pixels[y*edge+x]&0xffffff == tc.dot {
						found = true
					}
				}
			}
			if !found {
				t.Fatalf("dark=%v %s: status bar dot not painted with %06x", dark, tc.name, tc.dot)
			}
		}
		surface.release()
		d.painter.release()
	}
}

func TestHomeChartHoverAndNetworkSplitRender(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := &nativeWindow{dpi: dpi, app: newAppState()}
			d.app.module = moduleHome
			d.app.theme = newTheme(dark)
			d.painter = newNativePainter(dpi, d.app.theme)
			d.paintHover = &d.windowHover
			c := d.painter.col()
			now := time.Now()
			// 2.5 minutes of history -> adaptive window should be ~3 minutes rather than 5.
			for i := 0; i < 31; i++ {
				at := now.Add(-time.Duration(30-i) * 5 * time.Second)
				d.home.mon.History = append(d.home.mon.History, homemon.Snapshot{
					At:        at,
					Values:    [5]float64{20, 30, 40, 0.03 + float64(i)*0.005, 0.5 + float64(i)*0.01},
					DiskDrive: "C:",
				})
			}
			win := d.home.homeChartWindow()
			if win >= 5*time.Minute || win < time.Minute {
				t.Fatalf("dpi=%d expected adaptive window < 5m, got %v", dpi, win)
			}

			area := box(0, 0, d.px(1200), d.px(780))
			surface, pixels, ok := newIconBitmap(0, area.Right)
			if !ok {
				t.Fatal("DIB")
			}
			d.paintHome(surface.dc, area)
			pr := d.home.plotRects[3]
			if pr.Bottom <= pr.Top || pr.Right <= pr.Left {
				t.Fatalf("network plot rect empty: %+v", pr)
			}

			// 曲线区顶边是数值行顶边 + px(50)（其中数值行占 px(20)..px(44)）。
			valLeft := pr.Left
			valRight := pr.Right
			valTop := pr.Top - d.px(30)
			valBottom := valTop + d.px(24)

			// Scan value row for AccentText (upload) and Success (download) ink columns.
			maxUpX, minDownX := int32(-1), int32(1<<30)
			upCols, downCols := 0, 0
			for y := valTop; y < valBottom; y++ {
				for x := valLeft; x < valRight; x++ {
					cl := pixels[y*area.Right+x] & 0xffffff
					if cl == c.AccentText {
						upCols++
						if x > maxUpX {
							maxUpX = x
						}
					}
					if cl == c.Success {
						downCols++
						if x < minDownX {
							minDownX = x
						}
					}
				}
			}
			if upCols == 0 || downCols == 0 {
				t.Fatalf("dpi=%d dark=%v missing network split colors (up=%d down=%d)", dpi, dark, upCols, downCols)
			}
			if maxUpX >= minDownX {
				t.Fatalf("dpi=%d dark=%v upload/download text overlap: maxUp=%d minDown=%d", dpi, dark, maxUpX, minDownX)
			}

			// Hover crosshair renders extra vertical guide + bubble pixels inside plotRect.
			beforePixels := append([]uint32(nil), pixels[:int(area.Right)*int(area.Bottom)]...)
			hx := (pr.Left + pr.Right) / 2
			hy := (pr.Top + pr.Bottom) / 2
			d.windowHover.update(hx, hy, true)
			d.painter.fillRect(surface.dc, area, c.PageCanvas)
			d.paintHome(surface.dc, area)
			flushIconGDI.Call()
			diff := 0
			for y := pr.Top; y < pr.Bottom; y++ {
				for x := pr.Left; x < pr.Right; x++ {
					if pixels[y*area.Right+x] != beforePixels[y*area.Right+x] {
						diff++
					}
				}
			}
			if diff < int(d.px(40)) {
				t.Fatalf("dpi=%d dark=%v hover did not draw crosshair/readout (diff=%d)", dpi, dark, diff)
			}
			t.Logf("dpi=%d dark=%v net value split gap=%d px, hover diff=%d px, win=%v", dpi, dark, minDownX-maxUpX, diff, win)

			surface.release()
			d.painter.release()
		}
	}
}

func TestHomePlotFillsFullWidthLeftEdge(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 144, 192} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			defer p17ReleaseWindowGDI(d, d.painter)
			d.paintHover = &d.windowHover
			d.app.module = moduleHome
			d.home.target = ""
			end := time.Now()
			d.home.mon.History = nil
			for i := 0; i < 31; i++ {
				vals := [5]float64{50, 50, 50, 1.2, 0.8}
				d.home.mon.History = append(d.home.mon.History, homemon.Snapshot{
					At:     end.Add(time.Duration((i-30)*5) * time.Second),
					Values: vals,
				})
			}
			plot := box(d.px(12), d.px(16), d.px(336), d.px(120))
			edge := d.px(400)
			surface, pixels, ok := newIconBitmap(0, edge)
			if !ok {
				t.Fatal("DIB")
			}
			defer surface.release()
			c := d.painter.col()

			// GDI 稳态净增长检查（含 hover 切换）。
			d.homePlot(surface.dc, plot, 0, c.Accent)
			flushIconGDI.Call()
			before := gdiHandleCount()
			for i := 0; i < 20; i++ {
				if i%2 == 0 {
					d.windowHover.update((plot.Left+plot.Right)/2, (plot.Top+plot.Bottom)/2, true)
				} else {
					d.windowHover.update(0, 0, false)
				}
				d.painter.fillRect(surface.dc, box(0, 0, edge, edge), c.CardSurface)
				d.homePlot(surface.dc, plot, 0, c.Accent)
			}
			d.windowHover.update(0, 0, false)
			flushIconGDI.Call()
			after := gdiHandleCount()
			if after > before {
				t.Fatalf("dpi=%d dark=%v homePlot GDI leak: before=%d after=%d", dpi, dark, before, after)
			}

			d.painter.fillRect(surface.dc, box(0, 0, edge, edge), c.CardSurface)
			d.homePlot(surface.dc, plot, 0, c.Accent)
			flushIconGDI.Call()
			if d.home.plotRects[0] != plot {
				t.Fatalf("dpi=%d dark=%v plotRects[0]=%+v want full plot %+v", dpi, dark, d.home.plotRects[0], plot)
			}

			// 最左侧靠近 plot.Left+px(6)、中线附近存在 50% 曲线/渐变墨迹。
			midY := (plot.Top + plot.Bottom) / 2
			nonBg := 0
			for y := midY - d.px(12); y <= midY+d.px(12); y++ {
				for x := plot.Left + d.px(2); x <= plot.Left+d.px(10); x++ {
					if pixels[int(y)*int(edge)+int(x)]&0xffffff != c.CardSurface {
						nonBg++
					}
				}
			}
			if nonBg < int(d.px(6)) {
				t.Fatalf("dpi=%d dark=%v curve did not reach left edge (nonBg=%d)", dpi, dark, nonBg)
			}
			// 不越界画到 plot.Left 左侧（左侧外 2px 处保持纯背景）。
			for y := midY - d.px(12); y <= midY+d.px(12); y++ {
				x := plot.Left - d.px(2)
				if got := pixels[int(y)*int(edge)+int(x)] & 0xffffff; got != c.CardSurface {
					t.Fatalf("dpi=%d dark=%v curve bled left of plot.Left: x=%d got=%#x", dpi, dark, x, got)
				}
			}
			// 顶部刻度文字实际绘出（c.Muted 字色像素存在）。
			mutedPx := 0
			for y := plot.Top + d.px(2); y < plot.Top+d.px(16); y++ {
				for x := plot.Left + d.px(2); x < plot.Left+d.px(44); x++ {
					if pixels[int(y)*int(edge)+int(x)]&0xffffff == c.Muted {
						mutedPx++
					}
				}
			}
			if mutedPx == 0 {
				t.Fatalf("dpi=%d dark=%v top-left axis text not drawn", dpi, dark)
			}
			t.Logf("dpi=%d dark=%v full-width homePlot left nonBg=%d mutedPx=%d GDI %d->%d", dpi, dark, nonBg, mutedPx, before, after)
		}
	}
}

func TestHomePlotDiskAxisLabelsStayReadable(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int32{96, 120, 144, 168, 192} {
		for _, dark := range []bool{false, true} {
			d := uiGateWindow(dpi, dark)
			defer p17ReleaseWindowGDI(d, d.painter)
			p, c := d.painter, d.painter.col()
			edge := d.px(280)
			surface, pixels, ok := newIconBitmap(0, edge)
			if !ok {
				t.Fatal("DIB")
			}
			defer surface.release()
			plot := box(d.px(8), d.px(8), d.px(254), d.px(98))
			line := d.px(uiFontSpec(FontGroup).line)
			end := time.Now()
			for _, tc := range []struct {
				usage float64
				hover bool
			}{{95.5, false}, {100, false}, {0, false}, {95.5, true}, {100, true}, {0, true}} {
				usage := tc.usage
				values := [5]float64{0, 0, usage}
				d.home.mon.History = []homemon.Snapshot{
					{At: end.Add(-time.Minute), Values: values},
					{At: end, Values: values},
				}
				d.windowHover.update(plot.Left+d.px(2), plot.Top+line, tc.hover)
				p.fillRect(surface.dc, box(0, 0, edge, edge), c.CardSurface)
				d.homePlot(surface.dc, plot, 2, c.Danger)
				flushIconGDI.Call()
				// A flat series must still run under the label's X range, including on hover.
				x := plot.Left + d.px(24)
				found := false
				for y := plot.Top + line; y < plot.Bottom-line; y++ {
					if pixels[y*edge+x]&0xffffff == c.Danger {
						found = true
						break
					}
				}
				if !found {
					t.Fatalf("dpi=%d dark=%v disk=%.1f%% hover=%v: curve missing near left edge", dpi, dark, usage, tc.hover)
				}
				// Compare each label against a full-width text rendering on a clean
				// background. Counting text-colored pixels alone misses "100...".
				for i, label := range []string{"100%", "0%"} {
					y := []int32{plot.Top, plot.Bottom - line}[i]
					refY := plot.Bottom + line
					ref := box(plot.Left, refY, plot.Right-plot.Left, line)
					p.textLeft(surface.dc, ref, p.font(FontGroup), c.Muted, label)
					flushIconGDI.Call()
					for dy := int32(0); dy < line; dy++ {
						for x := plot.Left; x < plot.Left+d.px(48); x++ {
							got := pixels[(y+dy)*edge+x] & 0xffffff
							want := pixels[(refY+dy)*edge+x] & 0xffffff
							if got != want {
								t.Fatalf("dpi=%d dark=%v disk=%.1f%% hover=%v label=%q clipped or obscured at (%d,%d)", dpi, dark, usage, tc.hover, label, x, dy)
							}
						}
					}
					p.fillRect(surface.dc, ref, c.CardSurface)
				}
			}
		}
	}
}

func TestHomeQuickSSHMenuInfoAndPosition(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.module = moduleHome
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "web-01", user: "ops", host: "10.20.30.40", port: "22"}}
	d.home.anchors = make(map[string]wapi.RECT)
	card := box(100, 80, d.px(300), d.px(54))
	d.home.anchors["ssh"] = card
	d.homeAction(act("home", "quick", int(moduleSSH)))
	if !d.explorerMenu.open || len(d.explorerMenu.items) != 1 {
		t.Fatalf("quick SSH menu not open: %+v", d.explorerMenu)
	}
	label := d.explorerMenu.items[0].label
	if label != "web-01 · ops@10.20.30.40:22" {
		t.Fatalf("quick SSH label=%q", label)
	}
	d.explorerMenuClose()

	// Clicking near the right side of the card should place the menu anchor further right than card.Left.
	items := []explorerMenuEntry{{kind: "h1", label: label}}
	d.windowHover.update(card.Left+(card.Right-card.Left)*3/4, card.Top+10, true)
	d.homeMenu("ssh", "连接终端", items, func(string) {})
	if !d.explorerMenu.open || !d.explorerMenu.anchorSet {
		t.Fatalf("placed home menu did not open with anchor: %+v", d.explorerMenu)
	}
	if got := d.explorerMenu.anchor.Left; got <= card.Left {
		t.Fatalf("menu anchor left=%d should be right of card.Left=%d", got, card.Left)
	}
	if got := d.explorerMenu.anchor.Left; got > card.Right {
		t.Fatalf("menu anchor left=%d escaped card right=%d", got, card.Right)
	}
	d.explorerMenuClose()
}
