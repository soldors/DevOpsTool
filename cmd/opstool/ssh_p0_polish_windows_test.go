package main

import (
	"context"
	"runtime"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

func TestSSHTerminalCJKFontRegistrationAndZeroGDILeak(t *testing.T) {
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	for _, dpi := range []int32{96, 144, 192} {
		d := uiGateWindow(dpi, dpi == 192)
		defer p17ReleaseWindowGDI(d, d.painter)
		defer d.releaseSSHPreferenceFont()
		buf := testOffscreenSurface(t, 1024)
		sess := &sshSession{grid: termGridNew(3, 30, termSGR{})}
		sshTermFeed(sess, "log 中文目录 /tmp/日志")
		cycle := func() {
			f := d.sshTerminalFont()
			if f == 0 || monoCJKFallback(f) == 0 || monoCJKFallback(f) != d.sshPreferenceCJKFont {
				t.Fatal("CJK fallback missing")
			}
			d.paintTermGridArea(buf.dc, sess, 0, 0, d.px(24), d.px(8), 30, 3, d.painter.col(), f, sshTermThemeFor(d.preferences().SSHBackground, d.app.theme.dark))
			d.releaseSSHPreferenceFont()
			if monoCJKFallback(f) != 0 || d.sshPreferenceCJKFont != 0 || d.sshPreferenceFont != 0 {
				t.Fatal("font not released")
			}
		}
		cycle()
		before := gdiHandleCount()
		for range 10 {
			cycle()
		}
		after := gdiHandleCount()
		t.Logf("dpi=%d GDI before=%d after=%d delta=%d", dpi, before, after, after-before)
		if before <= 0 || after <= 0 || after > before {
			t.Fatal("GDI handles")
		}
	}
}

func TestSSHTermDoubleClickWordAndTripleClickLine(t *testing.T) {
	d, sess := gridWindow(t)
	sshTermGridResize(sess, 64, 3)
	line := "中文 192.168.1.10 /var/log/app.log !"
	feedVT(sess, "old\r\n"+line+"   \r\nnext\r\nend")
	d.app.ssh.termMetrics = sshTermMetrics{textX: 100, textY: 200, charW: 8, lineH: 16, cols: 64, rows: 3, start: sshTermViewStart(sess, 3)}
	d.hits.reset()
	d.hits.addFocus(box(100, 200, 512, 48), act("ssh-term-focus", "", 0), "终端")
	for col, want := range map[int]string{1: "中文", 3: "中文", 6: "192.168.1.10", 20: "/var/log/app.log", 4: " ", 35: "!"} {
		x := int32(100 + col*8)
		if !d.sshTermDoubleClick(x, 202) || d.sshTermSelectedText() != want {
			t.Fatalf("col=%d got=%q want=%q", col, d.sshTermSelectedText(), want)
		}
		if !d.sshTermMouseBegin(x, 202, false, 0) || d.app.ssh.selDragging || d.sshTermSelectedText() != line {
			t.Fatalf("triple click: %q", d.sshTermSelectedText())
		}
	}
	sess.scrollBack = 1
	d.app.ssh.termMetrics.start = sshTermViewStart(sess, 3)
	if !d.sshTermDoubleClick(109, 202) || d.sshTermSelectedText() != "old" {
		t.Fatalf("scrollback: %q", d.sshTermSelectedText())
	}
}

func TestSSHToolbarOverflowFitsNarrowAndWideWidths(t *testing.T) {
	buf := testOffscreenSurface(t, 1600)
	for _, dpi := range []int32{96, 144, 192} {
		d := uiGateWindow(dpi, dpi == 192)
		defer p17ReleaseWindowGDI(d, d.painter)
		defer d.releaseSSHPreferenceFont()
		defer d.stopSSHCursorBlink()
		d.app.module = moduleSSH
		nightResetSSH(d)
		d.app.ssh.hosts = sshP2Hosts()
		sess := sshP2Session(t, d, "h1")
		for _, width := range []int32{1024, 1280, 1600} {
			r := box(d.px(268), 0, width-d.px(268), 700)
			d.hits.reset()
			d.paintSSHMain(buf.dc, r)
			more := d.sshMoreAnchor
			if more.Right > r.Right-d.px(10) || more.Left < r.Left || more.Right <= more.Left {
				t.Fatalf("width=%d more=%v", width, more)
			}
			seen := map[string]int{}
			for _, h := range d.hits.regions {
				if h.rect.Top != more.Top {
					continue
				}
				if h.rect.Left < r.Left || h.rect.Right > more.Right || h.action.kind != "ssh-more" && h.rect.Right > more.Left {
					t.Fatalf("%s outside toolbar: %v", h.action.kind, h.rect)
				}
				seen[h.action.kind]++
			}
			menu := d.toolPopupItems("ssh-more")
			for _, item := range menu {
				seen[item.value]++
			}
			for _, tool := range d.sshToolbarActions(sess) {
				if seen[tool.value] != 1 {
					t.Fatalf("width=%d dpi=%d action=%s count=%v", width, dpi, tool.value, seen)
				}
			}
			if seen["ssh-more"] != 1 {
				t.Fatal("missing menu")
			}
			for _, k := range []string{"ssh-record-toggle", "taskcenter-toggle", "ssh-broadcast-toggle"} {
				sshP2FindItem(t, menu, k)
			}
			if dpi == 96 && width == 1600 && len(menu) != 3 {
				t.Fatal("unexpected wide overflow")
			}
			if dpi == 192 && width == 1024 && len(menu) <= 3 {
				t.Fatal("expected overflow")
			}
			i, _ := sshP2FindItem(t, menu, "ssh-broadcast-toggle")
			d.toolPopup = toolPopup{kind: "ssh-more", items: menu}
			prev := d.app.ssh.broadcastOn
			d.toolPopupChoose(i)
			if d.app.ssh.broadcastOn == prev {
				t.Fatal("broadcast not dispatched")
			}
		}
	}
}

func TestSSHHostLegacyCryptoRoundTrip(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	d := sshP2Window(t, sshP2Hosts())
	d.hwnd = parent
	d.instance = wapi.GetModuleHandleW("")
	d.liveDataDir = t.TempDir()
	if err := d.persistLiveSSHHosts(); err != nil {
		t.Fatal(err)
	}
	d.loadLiveSSHHosts(d.liveDataDir)
	if !d.openSSHHostEditForm("h1") || d.app.ssh.hostForm.legacyCrypto {
		t.Fatal("old config must default to false")
	}
	st := sshHostDrawFrame(t, d)
	if st.legacyRect.Right <= st.legacyRect.Left {
		t.Fatal("legacy checkbox rect missing")
	}
	clickOwnedModal(t, d, st.legacyRect)
	sshHostDrawFrame(t, d)
	if !d.app.ssh.hostForm.legacyCrypto || !d.sshHostUpdateExisting() {
		t.Fatalf("edit %s", d.app.ssh.hostForm.err)
	}
	d.closeModal()
	d.loadLiveSSHHosts(d.liveDataDir)
	if !d.openSSHHostEditForm("h1") || !d.app.ssh.hostForm.legacyCrypto {
		t.Fatal("setting lost")
	}
	a, b := *d.sshHostByID("h1"), *d.sshHostByID("h2")
	a.authKind, b.authKind = sshAuthAgent, sshAuthAgent
	for _, pair := range [][2]sshHost{{a, b}, {b, a}} {
		target, hop := pair[0], pair[1]
		target.JumpHostID = hop.id
		live := &sshLive{hosts: []sshHost{hop}}
		opts, err := live.hostDialOptions(context.Background(), target)
		if err != nil || opts.LegacyCrypto != target.LegacyCrypto || len(opts.JumpHosts) != 1 || opts.JumpHosts[0].LegacyCrypto != hop.LegacyCrypto {
			t.Fatalf("per-hop options: %v", err)
		}
	}
}
