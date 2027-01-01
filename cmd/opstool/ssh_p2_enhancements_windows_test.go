package main

import (
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/twgh/xcgui/wapi"
)

type sshP2Glyph struct {
	ch    rune
	width uint8
	fg    termColor
	bg    termColor
	attr  termAttr
}

func sshP2GlyphSeq(sess *sshSession) []sshP2Glyph {
	g := sess.mainGrid
	var out []sshP2Glyph
	last := sshTermGridLastUsedRow(g)
	for r := 0; r <= last; r++ {
		used := sshTermUsedCols(g.cells[r])
		if g.wrapCols[r] > 0 {
			used = min(g.wrapCols[r], len(g.cells[r]))
		}
		for c := 0; c < used; c++ {
			cell := g.cells[r][c]
			if cell.width > 0 {
				out = append(out, sshP2Glyph{cell.ch, cell.width, cell.fg, cell.bg, cell.attr})
			}
		}
	}
	return out
}

func TestSSHTermReflowWideAndNarrowPreservesTextColorsAndCJK(t *testing.T) {
	sess := &sshSession{cols: 40, rows: 12, status: sshConnected}
	sshTermGridInit(sess)
	plain := strings.Repeat("中", 20) + strings.Repeat("a", 30) + "END" + strings.Repeat("9", 13) + "日志"
	if sshTermTextWidth(plain) != 90 {
		t.Fatalf("test fixture width=%d want90", sshTermTextWidth(plain))
	}
	ansi := "\x1b[31m" + strings.Repeat("中", 20) + "\x1b[0m\x1b[32m" +
		strings.Repeat("a", 30) + "END" + strings.Repeat("9", 13) + "日志\x1b[0m"
	feedVT(sess, ansi+"\nSECOND LINE")
	if sess.mainGrid.wrapCols[0] == 0 || sess.mainGrid.wrapCols[1] == 0 {
		t.Fatalf("40列初始软折行标记缺失: %v", sess.mainGrid.wrapCols[:4])
	}
	if sess.curRow != 3 || sess.curCol != 11 {
		t.Fatalf("初始光标=(%d,%d) want (3,11)", sess.curRow, sess.curCol)
	}
	before := sshP2GlyphSeq(sess)
	redStart := before[0].fg
	greenStart := before[20].fg
	if redStart == greenStart || redStart.kind == termColorDefault || greenStart.kind == termColorDefault {
		t.Fatalf("ANSI colors not recorded: %+v %+v", redStart, greenStart)
	}

	sshTermGridResize(sess, 100, 12)
	if sess.mainGrid.cols != 100 || sess.mainGrid.rowText(0) != plain || sess.mainGrid.rowText(1) != "SECOND LINE" {
		t.Fatalf("widen failed: cols=%d row0len=%d row1=%q", sess.mainGrid.cols, sshTermTextWidth(sess.mainGrid.rowText(0)), sess.mainGrid.rowText(1))
	}
	if sess.mainGrid.wrapCols[0] != 0 {
		t.Fatalf("widen wrapCols0=%d want0", sess.mainGrid.wrapCols[0])
	}
	if sess.curRow != 1 || sess.curCol != 11 {
		t.Fatalf("widen cursor=(%d,%d) want (1,11)", sess.curRow, sess.curCol)
	}
	if got := sshP2GlyphSeq(sess); !slices.Equal(got, before) {
		t.Fatalf("widen glyph/style sequence changed: before=%d after=%d", len(before), len(got))
	}

	sshTermGridResize(sess, 40, 12)
	if sess.mainGrid.cols != 40 || sess.mainGrid.wrapCols[0] != 40 || sess.mainGrid.wrapCols[1] != 40 || sess.mainGrid.wrapCols[2] != 0 {
		t.Fatalf("narrow wrapCols=%v cols=%d", sess.mainGrid.wrapCols[:4], sess.mainGrid.cols)
	}
	joined := sess.mainGrid.rowText(0) + sess.mainGrid.rowText(1) + sess.mainGrid.rowText(2)
	if joined != plain || sess.mainGrid.rowText(3) != "SECOND LINE" {
		t.Fatalf("narrow reflow text mismatch: %q", joined)
	}
	for r := 0; r < 3; r++ {
		for c := 0; c < sess.mainGrid.cols; c++ {
			cell := sess.mainGrid.cells[r][c]
			if cell.width == 0 && (c == 0 || sess.mainGrid.cells[r][c-1].width != 2) {
				t.Fatalf("broken wide char continuation at row=%d col=%d", r, c)
			}
		}
	}
	if got := sshP2GlyphSeq(sess); !slices.Equal(got, before) {
		t.Fatal("narrow glyph/style sequence changed")
	}

	// 备用屏绝不重排：固定 40 列硬切后拉宽仍然只有前 40 列。
	alt := &sshSession{cols: 40, rows: 8, status: sshConnected}
	sshTermGridInit(alt)
	sshTermEnterAltScreen(alt)
	sshTermGridFeed(alt, strings.Repeat("Z", 90))
	sshTermGridResize(alt, 100, 8)
	if alt.altGrid == nil || alt.altGrid.cols != 100 {
		t.Fatalf("alt grid missing/wrong size: %+v", alt.altGrid)
	}
	if got := alt.altGrid.rowText(0); got == strings.Repeat("Z", 90) || sshTermTextWidth(got) > 40 {
		t.Fatalf("alt grid was reflowed: %q", got)
	}
}

func TestSSHTermURLDetectionAndSafeSchemeFilter(t *testing.T) {
	line := "see https://example.com/path?q=1&x=2 now"
	start := sshTermTextWidth("see ")
	raw, sc, ec, ok := termFindURLAt(line, start+5)
	if !ok || raw != "https://example.com/path?q=1&x=2" || sc != start || ec <= sc {
		t.Fatalf("URL detect=%q %d %d %v", raw, sc, ec, ok)
	}
	if _, _, _, ok := termFindURLAt(line, 0); ok {
		t.Fatal("couple non-url col hit")
	}
	if got, _, _, ok := termFindURLAt(`links (https://example.com/a).`, 8); !ok || got != "https://example.com/a" {
		t.Fatalf("trailing punctuation not trimmed: %q %v", got, ok)
	}
	if got, _, _, ok := termFindURLAt(`https://en.wikipedia.org/wiki/Foo_(bar).`, 3); !ok || got != "https://en.wikipedia.org/wiki/Foo_(bar)" {
		t.Fatalf("balanced parens stripped: %q %v", got, ok)
	}
	for _, u := range []string{"file:///C:/Windows/win.ini", "javascript:alert(1)", "cmd:calc", "http://", "http://a b"} {
		if _, ok := validateTerminalURL(u); ok {
			t.Fatalf("unsafe URL accepted: %q", u)
		}
	}
	if err, ok := validateTerminalURL("http://example.com/ok"); !ok || err == "" {
		t.Fatal("http should be allowed")
	}
	if _, _, _, ok := termFindURLAt("file:///C:/Windows/win.ini", 2); ok {
		t.Fatal("file URL found")
	}

	// Ctrl+Click via sshTermMouseBegin uses injected hook, does not start selection.
	d, sess := gridWindow(t)
	sshTermGridResize(sess, 80, 6)
	feedVT(sess, "open https://example.com/a#frag now")
	d.app.ssh.termMetrics = sshTermMetrics{textX: 100, textY: 200, charW: 8, lineH: 16, cols: 80, rows: 6, start: sshTermViewStart(sess, 6)}
	oldHook := openExternalURL
	oldCtrl := ctrlDownOverride
	defer func() { openExternalURL = oldHook; ctrlDownOverride = oldCtrl }()
	gotURL := ""
	openExternalURL = func(_ uintptr, u string) { gotURL = u }
	yes := true
	ctrlDownOverride = &yes
	x := int32(100 + 12*8)
	if !d.sshTermMouseBegin(x, 202, false, 0) {
		t.Fatal("Ctrl+Click URL hit not handled")
	}
	if gotURL != "https://example.com/a#frag" || d.app.ssh.selDragging || d.app.ssh.termSel.active {
		t.Fatalf("CtrlClick hook=%q selDragging=%v selActive=%v", gotURL, d.app.ssh.selDragging, d.app.ssh.termSel.active)
	}
	if !d.sshTermUpdateURLHover(x, 202) || d.app.ssh.hoverURL != gotURL || d.app.ssh.hoverURLEnd <= d.app.ssh.hoverURLStart {
		t.Fatalf("hover state missing: %+v", d.app.ssh.hoverURL)
	}
	no := false
	ctrlDownOverride = &no
	if d.sshTermUpdateURLHover(x, 202) || d.app.ssh.hoverURL != "" || d.app.ssh.hoverURLEnd != 0 {
		t.Fatal("hover not cleared after Ctrl release")
	}
}

func TestSSHHostKeepaliveOverrideAndForwardAgentRoundTrip(t *testing.T) {
	if effectiveSSHKeepaliveSec(0, 30) != 30 || effectiveSSHKeepaliveSec(15, 30) != 15 || effectiveSSHKeepaliveSec(-1, 30) != 0 {
		t.Fatal("effectiveSSHKeepaliveSec three-state logic")
	}
	if effectiveSSHKeepaliveSec(60, 30) != 60 || effectiveSSHKeepaliveSec(-1, 0) != 0 || effectiveSSHKeepaliveSec(0, 0) != 0 {
		t.Fatal("effectiveSSHKeepaliveSec edge cases")
	}

	d := sshUXWindow(t)
	d.app.ssh.hosts = []sshHost{{id: "h1", name: "worker", host: "10.0.0.1", port: "22", user: "root", authKind: sshAuthPassword,
		live: true, KeepaliveSec: 30, ForwardAgent: true}}
	if !d.openSSHHostEditForm("h1") {
		t.Fatal("edit form did not open")
	}
	f := &d.app.ssh.hostForm
	if f.keepaliveSec != 30 || !f.forwardAgent {
		t.Fatalf("host form did not roundtrip: keepalive=%d agent=%v", f.keepaliveSec, f.forwardAgent)
	}
	f.keepaliveSec, f.forwardAgent = -1, false
	if !d.sshHostUpdateExisting() {
		t.Fatalf("host update failed: %s", f.err)
	}
	if h := d.sshHostByID("h1"); h == nil || h.KeepaliveSec != -1 || h.ForwardAgent {
		t.Fatalf("host update lost fields: %+v", h)
	}
	// JSON roundtrip via ssh_hosts.json.
	d.liveDataDir = t.TempDir()
	if err := d.persistLiveSSHHosts(); err != nil {
		t.Fatal(err)
	}
	d2 := sshUXWindow(t)
	d2.liveDataDir = d.liveDataDir
	d2.loadLiveSSHHosts(d2.liveDataDir)
	found := false
	for _, h := range d2.app.ssh.hosts {
		if h.id == "h1" {
			found = true
			if h.KeepaliveSec != -1 || h.ForwardAgent {
				t.Fatalf("ssh_hosts.json roundtrip lost: %+v", h)
			}
		}
	}
	if !found {
		t.Fatal("host missing after load")
	}
	// 16: global update refreshes only follow-global host, not independent/forced-off host.
	b := &sshLive{d: d}
	b.hosts = []sshHost{{id: "h1", KeepaliveSec: -1}, {id: "h2", KeepaliveSec: 0}}
	if got := b.keepaliveHostForUISession(999); got != nil {
		t.Fatal("missing ui session must not match host")
	}

	// GDI: repeated host modal with new controls shows no growth.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	parent := v22CreateParent(t)
	g := sshHostModalTestWindow(t)
	g.hwnd = parent
	g.instance = wapi.GetModuleHandleW("")
	g.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22", keepaliveSec: 30, forwardAgent: true}
	round := func() {
		g.app.ssh.hostForm.open = true
		g.openSSHHostModal()
		if !g.modal.open || g.modal.sshHostUI == nil || g.modal.winuiWin.Snapshot() == nil {
			t.Fatal("SSH host modal did not open")
		}
		st := g.modal.sshHostUI
		if st.keepaliveSeg.Right <= st.keepaliveSeg.Left || st.forwardRect.Right <= st.forwardRect.Left {
			t.Fatal("keepalive/forwardAgent rows missing")
		}
		h := snapshotOwnedModal(t, g)
		wapi.SendMessageW(h, wapi.WM_KEYDOWN, 27, 0)
		if g.modal.open {
			t.Fatal("Esc did not close the SSH host modal")
		}
		g.app.ssh.hostForm = sshHostForm{open: true, authMode: sshAuthPassword, port: "22", keepaliveSec: 30, forwardAgent: true}
	}
	round()
	before := gdiHandleCount()
	for i := 0; i < 3; i++ {
		round()
	}
	after := gdiHandleCount()
	if after > before {
		t.Fatalf("host modal mTLS/agent GDI leak: before=%d after=%d", before, after)
	}
}
