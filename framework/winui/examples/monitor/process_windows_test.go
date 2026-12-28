package main

import (
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/soldors/winui/gfx"
	"github.com/soldors/winui/host"
)

func TestMonitorProcessSource(t *testing.T) {
	rows, err := readProcesses(nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if int(row.pid) == os.Getpid() {
			if !strings.EqualFold(row.name, filepath.Base(os.Args[0])) || row.threads == 0 || !row.known || row.workingSet == 0 {
				t.Fatalf("current process counters unavailable %+v", row)
			}
			return
		}
	}
	t.Fatal("self missing")
}

func fixtureTable() processTable {
	p := processTable{dirty: true, when: time.Date(2026, 1, 1, 12, 34, 56, 0, time.Local)}
	for i, name := range []string{"WinUI-Monitor.exe", "资源管理器.exe", "Code.exe", "网页浏览器.exe", "notepad.exe", "terminal.exe", "desktop.exe", "输入法.exe", "taskmgr.exe", "Photos.exe", "WindowsTerminal.exe", "SnippingTool.exe", "explorer.exe", "Settings.exe", "System", "服务主机.exe", "OneDrive.exe", "SearchHost.exe", "TextInputHost.exe", "LockApp.exe", "音频服务.exe"} {
		pid := uint32(400 + 72*i)
		p.rows = append(p.rows, processRow{pid: pid, name: name, lower: strings.ToLower(name), pidText: strconv.Itoa(int(pid)), threads: uint32(8 + i*5%31), known: i != 14, workingSet: uint64(3650/(i+2)) << 17})
	}
	return p
}

func TestMonitorProcessFilter(t *testing.T) {
	d := dashboard{processes: true, list: fixtureTable()}
	p := &d.list
	p.capacity = 5
	p.prepare()
	if len(p.filtered) != 21 || p.filtered[0].pid != 400 || p.filtered[20].known {
		t.Fatal("default order")
	}
	p.activate(byMemory)
	p.prepare()
	if p.filtered[0].pid != 1840 || p.filtered[20].known {
		t.Fatal("missing memory sorted as zero")
	}
	p.activate(byPID)
	p.prepare()
	for range 4 {
		p.activate(nextPage)
	}
	p.scroll(0)
	if p.offset != 20 {
		t.Fatal("last page repeated rows")
	}
	for range 4 {
		p.activate(previous)
	}
	p.activate(nextPage)
	if p.offset != 5 {
		t.Fatal("paging")
	}
	p.body = gfx.Rect{Right: 300, Bottom: 100}
	d.Wheel(gfx.Point{}, 60)
	if p.offset != 5 {
		t.Fatal("fractional delta")
	}
	d.Wheel(gfx.Point{}, 60)
	if p.offset != 2 {
		t.Fatal("wheel")
	}
	for _, q := range []string{"  wINuI ", "资源", "472"} {
		p.query.Value = q
		p.prepare()
		if p.offset != 0 || len(p.filtered) != 1 {
			t.Errorf("query %q matched %d", q, len(p.filtered))
		}
	}
	p.query.Value = "看不到这条"
	p.prepare()
	if len(p.filtered) != 0 {
		t.Error("expected empty")
	}
	p.activate(clearSearch)
	p.prepare()
	if len(p.filtered) != 21 {
		t.Error("clear search")
	}
}

func preview(t *testing.T, w *host.Window, name string) {
	t.Helper()
	img := w.Snapshot()
	if img == nil {
		t.Fatal("missing image")
	}
	dir := os.Getenv("WINUI_PREVIEW_DIR")
	if dir == "" {
		return
	}
	h, err := os.OpenFile(filepath.Join(dir, name+".png"), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		t.Fatal(err)
	}
	err = png.Encode(h, img)
	if closeErr := h.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
}

func TestMonitorProcessWindow(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		for i, mode := range []string{"light", "dark"} {
			d := &dashboard{app: a, title: "资源监控    ·    WinUI", processes: true, list: fixtureTable(), dark: i == 1}
			o := host.Options{Title: d.title, Width: 880, Height: 600, Theme: gfx.DefaultTheme(d.dark)}
			w, err := a.Open(o, d)
			if err != nil {
				return err
			}
			d.stop = make(chan struct{})
			w.Invalidate()
			preview(t, w, "process-"+mode)
			if !d.openRates(w) {
				t.Fatal("open rates")
			}
			preview(t, w, "menu-"+mode)
			w.CloseOverlay()
			d.list.query.Value = "资源"
			w.Invalidate()
			preview(t, w, "query-"+mode)
			if len(d.list.filtered) != 1 {
				t.Fatal("query")
			}
			d.Activate(w, 0, pause)
			d.Activate(w, 0, intervalTwo)
			if d.stop != nil || d.rate() != 2*time.Second || d.list.query.Value != "资源" {
				t.Fatal("rate change restarted a paused sampler or changed the query")
			}
			d.Activate(w, 0, intervalOne)
			p := &preferences{d: d, owner: w, title: host.Edit{Value: d.title}, interval: d.rate()}
			p.title.RequestFocus()
			m, err := w.OpenModal(host.Options{Title: "监控设置", Width: 420, Height: 294}, p)
			if err != nil {
				return err
			}
			preview(t, m, "settings-"+mode)
			p.Activate(m, 0, intervalFive)
			p.title.Value = "   "
			p.Activate(m, 0, applySettings)
			if p.problem == "" || d.rate() != time.Second || d.title != o.Title {
				t.Fatal("invalid title changed settings")
			}
			p.title.Value = "项目监控"
			p.Activate(m, 0, applySettings)
			if d.title != p.title.Value || d.rate() != 5*time.Second || d.stop != nil {
				t.Fatal("apply or pause state")
			}
			w.Close()
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMonitorCompactMenu(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		d := &dashboard{app: a, title: "资源监控", processes: true, list: fixtureTable(), interval: 5 * time.Second}
		d.list.query.Value = "exe"
		w, err := a.Open(host.Options{Title: d.title, Width: 640, Height: 450}, d)
		if err != nil {
			return err
		}
		defer w.Close()
		if !d.openRates(w) {
			t.Fatal("menu unavailable at minimum width")
		}
		preview(t, w, "compact")
		w.CloseOverlay()
		if w.Snapshot() == nil || d.rate() != 5*time.Second || d.list.query.Value != "exe" {
			t.Fatal("menu changed paused window")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestMonitorLongInterval(t *testing.T) {
	old := counters{when: time.Now(), kernel: 800, user: 200, idle: 100}
	newer := counters{when: old.when.Add(5 * time.Second), kernel: 900, user: 300, idle: 150}
	s := differenceAt(old, newer, 5*time.Second)
	if !s.valid[cpu] || s.values[cpu] != 75 {
		t.Fatal("5s interval dropped CPU")
	}
}

func TestMonitorCancelSettings(t *testing.T) {
	err := host.Run(func(a *host.App) error {
		d := &dashboard{title: "原窗口", interval: 2 * time.Second}
		w, err := a.Open(host.Options{Title: d.title}, d)
		if err != nil {
			return err
		}
		defer w.Close()
		p := &preferences{d: d, owner: w, title: host.Edit{Value: "草稿"}, interval: d.rate()}
		m, err := w.OpenModal(host.Options{Title: "设置", Width: 420, Height: 294}, p)
		if err != nil {
			return err
		}
		p.Activate(m, 0, intervalFive)
		p.Activate(m, 0, cancelSettings)
		if d.rate() != 2*time.Second || d.title != "原窗口" {
			t.Error("cancel changed settings")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
