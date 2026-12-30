//go:build windows

package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"

	"github.com/twgh/xcgui/wapi"
)

func auditLayoutHistory() []historyEntry {
	samples := []historyEntry{
		{title: "run-query", module: "SQL", env: core.EnvProduction, target: "orders / master", sqlPreview: "SELECT TOP 100 * FROM dbo.biz_charge WHERE status = 1", detail: "对象名 dbo.biz_charge 无效", countsSummary: "rows=0", status: statusFailed, elapsed: 17 * time.Millisecond},
		{title: "ssh-session", module: "SSH", env: core.EnvTesting, target: "ops@127.0.0.1:22", status: statusDone, elapsed: 9*time.Minute + 27*time.Second},
		{title: "sftp-chmod", module: "SFTP", env: core.EnvTesting, target: "127.0.0.1:22 · /etc", status: statusDone},
		{title: "http-request", module: "API", env: core.EnvTesting, target: "GET https://api.example.org/orders", status: statusDone, elapsed: 230 * time.Millisecond},
		{title: "run-query", module: "SQL", env: core.EnvProduction, target: "orders / master", sqlPreview: "SELECT count(*) FROM sys.tables", status: statusDone, elapsed: 2 * time.Millisecond},
		{title: "http-request", module: "API", env: core.EnvDevelopment, target: "POST https://api.example.org/items", status: statusCanceled, elapsed: 145 * time.Millisecond},
		{title: "run-query", module: "SQL", env: core.EnvTesting, target: "orders / master", sqlPreview: "SELECT TOP 10 * FROM biz_user", status: statusDone, elapsed: 3 * time.Millisecond},
		{title: "ssh-session", module: "SSH", env: core.EnvProduction, target: "ops@192.0.2.1:22", status: statusFailed, elapsed: 2*time.Hour + 14*time.Minute},
		{title: "sftp-upload", module: "SFTP", env: core.EnvProduction, target: "192.0.2.1:22 · /app/deploy.tar.gz", status: statusDone, elapsed: 1240 * time.Millisecond},
	}
	now := time.Now().Add(-3 * time.Hour)
	var history []historyEntry
	for i := 0; i < 36; i++ {
		h := samples[i%len(samples)]
		h.id = fmt.Sprintf("audit_%03d", i)
		h.refID = fmt.Sprintf("request_%03d", i)
		h.source = "local"
		h.corrID = fmt.Sprintf("run_%06x", 0x9f3a8c+i/3)
		h.startedAt = now.Add(-time.Duration(i) * 17 * time.Minute)
		h.finishedAt = h.startedAt.Add(h.elapsed)
		h.time = h.startedAt.Format("15:04:05")
		history = append(history, h)
	}
	return history
}

func writeAuditLayoutPNG(t *testing.T, path string, pixels []uint32, width, height int32) {
	t.Helper()
	flushIconGDI.Call()
	img := image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	// newIconBitmap allocates a top-down square DIB with BGRX pixels.
	for i, p := range pixels[:width*height] {
		dst := img.Pix[i*4 : i*4+4]
		dst[0], dst[1], dst[2], dst[3] = byte(p>>16), byte(p>>8), byte(p), 255
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

func checkAuditLayoutHits(t *testing.T, d *nativeWindow, main wapi.RECT, open bool) {
	t.Helper()
	inside := func(r, area wapi.RECT) bool {
		return r.Left >= area.Left && r.Right <= area.Right && r.Top >= area.Top && r.Bottom <= area.Bottom && r.Left < r.Right && r.Top < r.Bottom
	}
	detail := d.app.audit.detailRect
	if d.app.audit.detailOpen != open || open && (!inside(detail, main) || detail.Bottom != main.Bottom || detail.Left != main.Left || detail.Right != main.Right) {
		t.Fatalf("open=%t detail=%+v main=%+v", open, detail, main)
	}
	rows, closes := 0, 0
	for _, h := range d.hits.regions {
		kind := h.action.kind
		if kind != "histrow" && !strings.HasPrefix(kind, "audit-") {
			continue
		}
		if !inside(h.rect, d.layout.workArea) {
			t.Fatalf("%s hit %+v outside workArea %+v", kind, h.rect, d.layout.workArea)
		}
		switch kind {
		case "histrow":
			rows++
			if !inside(h.rect, main) || open && h.rect.Bottom > detail.Top {
				t.Fatalf("row %+v overlaps detail %+v or escapes main %+v", h.rect, detail, main)
			}
		case "audit-detail-close":
			closes++
			if !inside(h.rect, detail) {
				t.Fatalf("close %+v outside detail %+v", h.rect, detail)
			}
		}
	}
	if rows == 0 || rows != len(d.app.audit.paintedRows) || open && closes != 1 || !open && closes != 0 {
		t.Fatalf("open=%t row hits=%d painted=%d close hits=%d", open, rows, len(d.app.audit.paintedRows), closes)
	}
}

func TestAuditLayoutSnapshots(t *testing.T) {
	dir := os.Getenv("OPSTOOL_AUDIT_SHOTS")
	if dir != "" {
		if err := os.MkdirAll(dir, 0755); err != nil {
			t.Fatal(err)
		}
	}
	for _, dpi := range []int32{96, 144, 192} {
		for _, theme := range []string{"light", "dark"} {
			t.Run(fmt.Sprintf("%ddpi/%s", dpi, theme), func(t *testing.T) {
				runtime.LockOSThread()
				defer runtime.UnlockOSThread()
				d := uiGateWindow(dpi, theme == "dark")
				defer p17ReleaseWindowGDI(d, d.painter)
				d.app.history = auditLayoutHistory()
				widths := []int32{800, 980, 1280}
				if dpi == 144 && dir != "" {
					widths = append(widths, 1440)
				}
				buf, pixels, ok := newIconBitmap(0, d.px(widths[len(widths)-1]))
				if !ok {
					t.Fatal("allocate audit DIB")
				}
				defer buf.release()
				for _, width := range widths {
					client := box(0, 0, d.px(width), d.px(840))
					want := d.px(268)
					if width < 1024 {
						want = d.px(208)
					}
					for _, m := range []module{moduleSQL, moduleAPI, moduleSSH, moduleAssets, moduleAudit} {
						d.app.module = m
						d.paintFrame(buf.dc, client, false)
						l := d.layout
						var side, main wapi.RECT
						switch m {
						case moduleSQL:
							side = l.sidebar
						case moduleAPI:
							side, _ = d.apiFrameRects(l.workArea)
						case moduleSSH:
							side, _ = d.sshCards(l.workArea)
						case moduleAssets:
							side, _ = d.assetsFrame(l.workArea)
						case moduleAudit:
							side, main = d.auditFrame(l.workArea)
							if main.Left != side.Right || main.Right != client.Right || main.Top != l.topBar.Bottom || main.Bottom != l.statusBar.Top {
								t.Fatalf("%dpx main=%+v side=%+v", width, main, side)
							}
						}
						if side.Left != 0 || side.Right != want {
							t.Fatalf("%dpx %v side=%+v divider want %d", width, m, side, want)
						}
					}
					_, main := d.auditFrame(d.layout.workArea)
					draw := func(capture bool) {
						t.Helper()
						for _, state := range []string{"default", "detail"} {
							if state == "detail" {
								d.auditRowOpenByIndex(0)
							}
							d.paintFrame(buf.dc, client, false)
							checkAuditLayoutHits(t, d, main, state == "detail")
							if capture {
								writeAuditLayoutPNG(t, filepath.Join(dir, "audit-"+theme+"-"+state+".png"), pixels, client.Right, client.Bottom)
							}
						}
						d.auditDetailClose(true)
						d.paintFrame(buf.dc, client, false)
						checkAuditLayoutHits(t, d, main, false)
						flushIconGDI.Call()
					}
					draw(width == 1440)
					before := gdiHandleCount()
					for i := 0; i < 3; i++ {
						draw(false)
					}
					after := gdiHandleCount()
					t.Logf("%dpx GDI before=%d after=%d delta=%d", width, before, after, after-before)
					if before <= 0 || after <= 0 || after > before {
						t.Fatalf("invalid GDI reading or growth %d -> %d", before, after)
					}
				}
			})
		}
	}
}
