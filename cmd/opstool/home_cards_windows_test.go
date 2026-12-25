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
			axis := d.px(36)
			valLeft := pr.Left - axis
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

func TestHomeQuickSSHMenuInfoAndPosition(t *testing.T) {
	d := uiGateWindow(96, false)
	defer d.painter.release()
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
