package main

import (
	"os"
	"runtime"
	"strings"
	"testing"
	"time"

	"opstool/internal/core"
	"opstool/internal/sqlstore"

	"github.com/twgh/xcgui/wapi"
	"golang.org/x/sys/windows"
)

func TestMemoryCycle(t *testing.T) {
	if os.Getenv("OPSTOOL_MEMORY_STRESS") != "1" {
		t.Skip("set OPSTOOL_MEMORY_STRESS=1 for real window stress")
	}
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	d.app.sessions = mockSessions()
	d.hwnd = v22CreateParent(t)
	d.instance = wapi.GetModuleHandleW("")
	procSetWindowPos.Call(d.hwnd, 0, 0, 0, 1700, 1000, 0x14)
	d.windowBuffer = testOffscreenSurface(t, 1700)
	usage := func() (int, uintptr) {
		flushIconGDI.Call()
		n, _, _ := getGuiResources.Call(uintptr(windows.CurrentProcess()), 1)
		return gdiHandleCount(), n
	}
	for _, tc := range []struct {
		name  string
		open  func() uintptr
		close func()
		count int
	}{
		{"SQL", func() uintptr { d.openConnectionDialog(); return d.modal.backdrop }, d.closeModal, 50},
		{"SSH", func() uintptr { d.openSSHHostForm(); return d.modal.backdrop }, d.closeModal, 50},
		{"Snippet", func() uintptr { d.openSnippetDialog(sqlstore.FavoriteItem{}); return d.snippetDlg.backdrop }, d.closeSnippetDialog, 50},
		{"Settings", func() uintptr { d.openSettings(); return d.settingsDlg.hwnd }, d.closeSettings, 50},
		{"Modules", func() uintptr {
			for _, m := range moduleOrder {
				d.switchModule(m)
				d.paintFrame(d.windowBuffer.dc, box(0, 0, 1700, 1000), false)
			}
			return d.hwnd
		}, func() {}, 30},
	} {
		t.Log(tc.name)
		cycle := func() int64 {
			h := tc.open()
			if h == 0 {
				t.Fatal("open failed")
			}
			var size int64
			if v, ok := popupBuffers.Load(h); ok {
				b := v.(*popupBuffer)
				size = int64(b.w) * int64(b.h) * 4
			}
			tc.close()
			if h != d.hwnd {
				if alive, _, _ := modalIsWindow.Call(h); alive != 0 {
					t.Fatal("popup window survived close")
				}
			}
			pumpMessages()
			if _, ok := popupBuffers.Load(h); ok {
				t.Fatal("closed popup retained its buffer")
			}
			return size
		}
		if tc.name == "Settings" {
			h := tc.open()
			for until := time.Now().Add(1200 * time.Millisecond); time.Now().Before(until); {
				pumpMessages()
				time.Sleep(10 * time.Millisecond)
			}
			if _, ok := popupBuffers.Load(h); ok {
				t.Fatal("settings idle buffer")
			}
			d.settingsModalRender()
			if _, ok := popupBuffers.Load(h); !ok {
				t.Fatal("settings redraw")
			}
			tc.close()
		}
		size := cycle()
		if tc.name != "Settings" && size > int64(16*d.px(RadiusModal)*d.px(RadiusModal)) {
			t.Fatal("oversized backdrop", size)
		}
		// Measure after warming the process-wide USER and font caches.
		g, u := usage()
		t.Logf("cold GDI=%d USER=%d", g, u)
		peakUSER := u
		// If USER rises in the measured window, repeat the same three
		// batches to distinguish a plateau from continued growth.
		batches := 6
		for batch := 0; batch < batches; batch++ {
			ws, _ := currentWorkingSet()
			for i := 0; i < tc.count; i++ {
				cycle()
			}
			for i := 0; i < 15; i++ {
				time.Sleep(10 * time.Millisecond)
				pumpMessages()
			}
			runtime.GC()
			g2, u2 := usage()
			ws2, _ := currentWorkingSet()
			t.Logf("cycles=%d active DIB=%d bytes GDI=%d->%d USER=%d->%d WS=%.1f->%.1f MiB", (batch+1)*tc.count, size, g, g2, u, u2, float64(ws)/(1<<20), float64(ws2)/(1<<20))
			if batch < 3 {
				peakUSER = max(peakUSER, u2)
				if batch == 2 {
					g, u = g2, u2
				}
			} else {
				if g2 > g {
					t.Errorf("%s: GDI growth after warmup %d -> %d", tc.name, g, g2)
				}
				if batch == 5 && u2 > peakUSER {
					batches = 9
					peakUSER = u2
				}
				if batch == 8 && u2 > peakUSER {
					t.Errorf("%s: continued USER growth %d -> %d", tc.name, peakUSER, u2)
				}
			}
		}
	}
}

func TestMemoryTabCycles(t *testing.T) {
	d := uiGateWindow(96, false)
	defer p17ReleaseWindowGDI(d, d.painter)
	a := &d.app.api
	a.openTabs = nil
	d.app.ssh.sessions = nil
	d.app.tracer.sessions = nil
	for i := 0; i < 100; i++ {
		base := &apiRequestSpec{id: "history", url: "https://example.invalid"}
		d.app.module = moduleAPI
		a.openTabs = append(a.openTabs, apiRequestTab{history: base})
		d.activateCurrentAPITab(0)
		a.response = &apiResponse{body: strings.Repeat("x", 64<<10), tree: make([]apiJSONNode, 256)}
		tabs := a.openTabs
		d.apiCloseTabAt(0)
		if tabs[0].history != nil || a.activeHistory != nil || a.response != nil || len(a.openTabs) != 0 {
			t.Fatal("retained history tab")
		}
		d.app.module = moduleSQL
		d.newSession()
		sql := d.app.sessions
		sql[0].result = liveSnapshot(&core.ResultSnapshot{Columns: []core.Column{{}}, Rows: make([]core.Row, 5000)})
		d.closeSession(0)
		if sql[0] != nil || len(d.app.sessions) != 0 {
			t.Fatal("retained SQL result")
		}
		d.app.ssh.sessions = append(d.app.ssh.sessions, &sshSession{id: i + 1})
		d.app.tracer.sessions = append(d.app.tracer.sessions, &tracerSession{id: i + 1})
		ssh, tr := d.app.ssh.sessions, d.app.tracer.sessions
		d.closeSSHSession(0)
		d.tracerCloseTab(0)
		if ssh[0] != nil || tr[0] != nil {
			t.Fatal("retained SSH or tracer tab")
		}
	}
}
