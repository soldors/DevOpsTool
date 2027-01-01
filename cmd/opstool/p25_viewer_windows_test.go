package main

import (
	"context"
	"errors"
	"github.com/soldors/winui/host"
	"github.com/soldors/winui/uitest"
	"github.com/twgh/xcgui/wapi"
	"io"
	"opstool/internal/core"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func p25Owner(t *testing.T) (*nativeWindow, *session) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	d := detailModalWindow(t)
	d.app.active = 0
	s := d.app.currentSession()
	s.status = statusDone
	s.result = &resultSnapshot{status: statusDone, columns: []column{{key: "k"}}, rows: []cellRow{{"k": "乙"}, {"k": "a\r\n中文"}}, message: "完成", serverMessages: []string{"server"}}
	s.batchLog = []string{"batch"}
	s.view = viewState{sortKey: "k", sortAsc: true}
	p19ActivateOwner(d.hwnd)
	t.Cleanup(func() { d.closeModal(); d.closeToolPopup(); d.explorerMenuClose(); pumpMessages() })
	return d, s
}

func p25CellMenu(t *testing.T, d *nativeWindow, s *session, dc uintptr) {
	t.Helper()
	d.app.module = moduleSQL
	s.view.resultTab = resultTabResults
	r := s.result.active()
	d.hits.reset()
	d.paintGridTable(dc, box(0, 0, 760, 410), s, r, visibleRowOrder(r, s.view), 30)
	for _, h := range d.hits.regions {
		if h.action.kind == "cell" && h.action.n == 0 {
			d.showResultContextMenu(h.rect.Left+2, h.rect.Top+2)
			return
		}
	}
	t.Fatal("painted cell missing")
}

func p25ResponseMenu(t *testing.T, d *nativeWindow, dc uintptr) int {
	t.Helper()
	d.app.module = moduleAPI
	d.hits.reset()
	d.paintResponseTools(dc, box(0, 0, 760, 410))
	for _, h := range d.hits.regions {
		if h.action.kind == "api-resp-overflow" {
			d.dispatch(h.action)
			break
		}
	}
	for i, it := range d.toolPopup.items {
		if it.value == "api-view-response" && !it.disabled {
			return i
		}
	}
	t.Fatal("response viewer action unavailable")
	return -1
}
func p25Messages(t *testing.T, d *nativeWindow, s *session, dc uintptr) {
	t.Helper()
	d.app.module = moduleSQL
	s.view.resultTab = resultTabMessages
	d.hits.reset()
	d.paintMessages(dc, box(0, 0, 780, 540), s)
	for _, r := range d.hits.regions {
		if r.action.kind == "sql-view-messages" {
			h, ok := d.hits.at(r.rect.Left+1, r.rect.Top+1)
			if !ok || h.action != r.action {
				t.Fatal("message action covered")
			}
			if s.status == statusTimeout {
				d.focusIndex = 0
				if !d.onKeyDown(vkReturn) {
					t.Fatal("keyboard activation failed")
				}
			} else {
				d.dispatch(h.action)
			}
			return
		}
	}
	t.Fatal("no message action")
}
func p25Ready(t *testing.T, d *nativeWindow) *largeTextView {
	t.Helper()
	snapshotOwnedModal(t, d)
	v := d.modal.largeText
	if v == nil {
		t.Fatal("wrong modal")
	}
	p19WaitUntil(t, 5*time.Second, func() bool { pumpMessages(); return v.src != nil }, "no viewer source")
	return v
}
func p25Text(t *testing.T, v *largeTextView) string {
	t.Helper()
	text, ok := (largeTextRange{v.src, -1, -1}).copyText(v.ctx)
	if !ok {
		t.Fatal("unexpected copy limit")
	}
	return text
}

func TestP25CellMenuIdentityAndSnapshot(t *testing.T) {
	d, s := p25Owner(t)
	b := testOffscreenSurface(t, 800)
	old := clipboardWriter
	defer func() { clipboardWriter = old }()
	writes := 0
	clipboardWriter = func(uintptr, string) bool { writes++; return true }
	original := s.result
	s.result = &resultSnapshot{status: statusDone, sets: []*resultSnapshot{{}, original}, activeSet: 1}
	s.view.filter = "a"
	p25CellMenu(t, d, s, b.dc)
	d.explorerMenuChooseKind("rs-text")
	d.drainPending()
	v := p25Ready(t, d)
	original.rows[1]["k"] = "changed"
	original.revision++
	s.result.activeSet = 0
	if p25Text(t, v) != "a\r\n中文" || writes != 0 {
		t.Fatal("snapshot not frozen or implicit clipboard write")
	}
	d.closeModal()
	s.result = original
	s.view.filter = ""
	for i := 0; i < 3; i++ {
		s.view.sortAsc = true
		p25CellMenu(t, d, s, b.dc)
		switch i {
		case 0:
			s.view.sortAsc = false
		case 1:
			s.result.revision++
		case 2:
			d.app.active = -1
		}
		d.explorerMenuChooseKind("rs-text")
		d.drainPending()
		if d.modal.open {
			t.Fatal("stale cell menu opened")
		}
		d.app.active = 0
	}
	s.view.filter = "no results"
	if _, ok := d.viewerCellAt(s, action{}); ok {
		t.Fatal("missing selection resolved")
	}
	s.view = viewState{}
	original.rows = []cellRow{{"k": ""}}
	original.nulls = []map[string]bool{{"k": true}}
	for i, val := range []string{"NULL", "", " \t "} {
		original.nulls[0]["k"] = i == 0
		if i > 0 {
			original.rows[0]["k"] = val
		}
		original.revision++
		p25CellMenu(t, d, s, b.dc)
		d.explorerMenuChooseKind("rs-text")
		d.drainPending()
		v = p25Ready(t, d)
		if p25Text(t, v) != val || strings.Contains(v.scope, "NULL") != (i == 0) {
			t.Fatalf("value semantics case %d", i)
		}
		d.closeModal()
	}
	s.result = &resultSnapshot{status: statusDone, columns: []column{{key: "0"}}, raw: &core.ResultSnapshot{Rows: []core.Row{{{Value: []byte("abc"), Text: "abc"}}}}}
	p25CellMenu(t, d, s, b.dc)
	d.explorerMenuChooseKind("rs-text")
	d.drainPending()
	if d.modal.open {
		t.Fatal("binary cell treated as text")
	}

}

func TestP25MessagesAndResponseMenus(t *testing.T) {
	d, s := p25Owner(t)
	b := testOffscreenSurface(t, 800)
	for _, st := range []status{statusDone, statusFailed, statusTimeout} {
		s.status = st
		s.result.message = "diagnostic\r\nline2"
		p25Messages(t, d, s, b.dc)
		text := p25Text(t, p25Ready(t, d))
		if !strings.HasSuffix(text, "diagnostic\r\nline2\nbatch\nserver") || strings.Count(text, "diagnostic") != 1 {
			t.Fatal("message order or boundaries changed")
		}
		d.closeModal()
	}
	s.result = nil
	s.status = statusIdle
	p25Messages(t, d, s, b.dc)
	if p25Text(t, p25Ready(t, d)) != "batch" {
		t.Fatal("batch-only messages")
	}
	d.closeModal()
	a := &d.app.api
	a.sent = true
	for _, bad := range []*apiResponse{nil, {}, {body: "abc", isBinary: true}, {body: "abc", contentType: "Application/Octet-Stream"}} {
		a.response = bad
		if canViewResponse(a) {
			t.Fatal("binary or empty response accepted")
		}
	}
	for _, trunc := range []bool{false, true} {
		r := &apiResponse{code: 500, body: "<xml>中文</xml>\r\n", raw: []byte("unavailable"), truncate: trunc}
		a.response = r
		idx := p25ResponseMenu(t, d, b.dc)
		a.response = &apiResponse{body: "replacement"}
		d.toolPopupChoose(idx)
		if d.modal.open {
			t.Fatal("stale response")
		}
		a.response = r
		idx = p25ResponseMenu(t, d, b.dc)
		d.toolPopupChoose(idx)
		v := p25Ready(t, d)
		a.response = nil
		if p25Text(t, v) != r.body || strings.Contains(v.scope, "截断") != trunc {
			t.Fatal("response scope changed")
		}
		d.closeModal()
	}
}

func TestP25SearchCopyAndDPI(t *testing.T) {
	d, _ := p25Owner(t)
	for _, dark := range []bool{false, true} {
		d.app.theme = newTheme(dark)
		data := strings.Repeat("other\n", 80) + "Needle\n中文 needle\n"
		d.openLargeText("viewer", "scope", []string{data})
		v := p25Ready(t, d)
		w := d.modal.winuiWin
		h := snapshotOwnedModal(t, d)
		edit := ownedModalEdit(t, d)
		if p19FocusWindow() != edit {
			t.Fatal("initial focus")
		}
		if _, ok := v.selected(); ok {
			t.Fatal("implicit first row")
		}
		p19SetEditText(edit, "needle")
		wapi.SendMessageW(edit, 0x010D, 0, 0)
		p19SendKey(edit, 13, 0)
		if v.tv.SearchQuery() != "" {
			t.Fatal("composition submitted")
		}
		p19SendKey(edit, 27, 0)
		if !d.modal.open {
			t.Fatal("IME escape closed viewer")
		}
		p19SetEditText(edit, "needle")
		p19SendKey(edit, 13, 0)
		p19WaitUntil(t, 3*time.Second, func() bool { pumpMessages(); return v.tv.SearchStats().CachedMatches == 2 }, "search failed")
		snapshotOwnedModal(t, d)
		if m, ok := v.tv.CurrentMatch(); !ok || m.Index != 80 || v.tv.Offset == 0 {
			t.Fatal("first hit not in view")
		}
		p19SendKey(edit, 114, 0)
		if m, _ := v.tv.CurrentMatch(); m.Index != 81 {
			t.Fatal("F3")
		}
		p19SetShiftState(true)
		p19SendKey(edit, 114, 0)
		p19SetShiftState(false)
		if m, _ := v.tv.CurrentMatch(); m.Index != 80 {
			t.Fatal("Shift+F3")
		}
		v.Activate(w, 0, viewCase)
		p19WaitUntil(t, 3*time.Second, func() bool { pumpMessages(); return v.tv.SearchStats().CachedMatches == 1 }, "case sensitive search")
		for _, dpi := range []int32{144, 192, 96} {
			wapi.MoveWindow(h, 20, 20, 850*dpi/96, 540*dpi/96, false)
			wapi.SendMessageW(h, 0x02E0, uintptr(dpi)|uintptr(dpi)<<16, 0)
			snapshotOwnedModal(t, d)
			x, y, cx, cy := p19ControlRect(edit, h)
			if w.DPI() != dpi || !wapi.IsWindowVisible(edit) || x < 0 || y < 0 || cx <= 0 || cy <= 0 || x+cx > 850*dpi/96 || y+cy > 540*dpi/96 || nativeEditText(edit) != "needle" {
				t.Fatalf("invalid edit at dpi %d", dpi)
			}
		}
		wapi.SetFocus(h)
		if !v.Key(w, host.KeyEvent{Ctrl: true, Key: 'F'}) {
			t.Fatal("Ctrl+F not accepted")
		}
		w.Invalidate()
		snapshotOwnedModal(t, d)
		if p19FocusWindow() != edit {
			t.Fatal("Ctrl+F did not focus search")
		}
		v.tv.SetSelection(81, 80)
		var clip string
		v.copy = func(s string, cb func(error)) error { clip = s; cb(nil); return nil }
		v.Copy(w, 0, 0)
		p19WaitUntil(t, time.Second, func() bool { pumpMessages(); return !v.copyPending }, "copy pending")
		if clip != "Needle\n中文 needle" {
			t.Fatal("wrong selected text")
		}
		p19SendKey(edit, 27, 0)
		pumpMessages()
		if d.modal.open || !isWindowEnabledTest(d.hwnd) || p19FocusWindow() != d.hwnd {
			t.Fatal("restore owner focus")
		}
	}
}

type p25Short struct{}

func (p25Short) Write([]byte) (int, error) { return 0, nil }
func TestP25BoundariesAndAtomicExport(t *testing.T) {
	ctx := context.Background()
	prefix := strings.Repeat("a", 65535)
	raw := prefix + "中\r\n\r尾\n"
	src, err := indexLargeText(ctx, []string{raw, prefix + "\r\n"})
	if err != nil || src.Len() != 6 || src.At(0).Text != prefix+"中" || src.At(1).Text != "" || src.At(2).Text != "尾" || src.At(3).Text != "" || src.At(4).Text != prefix || src.At(5).Text != "" {
		t.Fatal("CRLF or multibyte index mismatch")
	}
	for _, s := range []string{"x\x00", "\xff"} {
		if _, err := indexLargeText(ctx, []string{s}); !errors.Is(err, errViewerBinary) {
			t.Fatal("invalid UTF-8 or binary accepted")
		}
	}
	for _, size := range []int{largeTextCopyLimit, largeTextCopyLimit + 1} {
		s, _ := indexLargeText(ctx, []string{strings.Repeat("x", size)})
		for _, start := range []int{-1, 0} {
			text, ok := (largeTextRange{s, start, 0}).copyText(ctx)
			if ok != (size == largeTextCopyLimit) || ok && len(text) != size || !ok && text != "" {
				t.Fatal("partial clipboard text")
			}
		}
	}
	path := filepath.Join(t.TempDir(), "测试.txt")
	if err := os.WriteFile(path, []byte("old"), 0600); err != nil {
		t.Fatal(err)
	}
	all := largeTextRange{src, -1, -1}
	for _, r := range []largeTextRange{all, {src, 0, 2}} {
		if err := r.write(ctx, p25Short{}); !errors.Is(err, io.ErrShortWrite) {
			t.Fatal("lost short write")
		}
	}
	for _, fail := range []bool{false, true} {
		err := saveLargeText(path, func(w io.Writer) error {
			if fail {
				return io.ErrShortWrite
			}
			return all.write(ctx, w)
		}, func() bool { return false })
		got, _ := os.ReadFile(path)
		ls, _ := os.ReadDir(filepath.Dir(path))
		if err == nil || string(got) != "old" || len(ls) != 1 {
			t.Fatal("failure damaged target or leaked temp")
		}
	}
	if err := saveLargeText(path, func(w io.Writer) error { return all.write(ctx, w) }, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if string(got) != raw+"\n"+prefix+"\r\n" {
		t.Fatal("original terminators changed")
	}
}

func TestP25ExplicitCopyAndSave(t *testing.T) {
	d, _ := p25Owner(t)
	src := "test\r\n甲乙\n"
	d.openLargeText("title", "scope", []string{src})
	v := p25Ready(t, d)
	w := d.modal.winuiWin
	path := filepath.Join(t.TempDir(), "save.txt")
	v.choose = func(host.FileDialog) (string, bool, error) { return path, true, nil }
	v.tv.SetSelection(0, 1)
	for _, all := range []bool{true, false} {
		want := "test\n甲乙"
		if all {
			want = src
		}
		var clip string
		v.copy = func(text string, done func(error)) error { clip = text; done(nil); return nil }
		v.copyRange(w, all)
		p19WaitUntil(t, time.Second, func() bool { pumpMessages(); return !v.copyPending }, "copy timeout")
		if clip != want {
			t.Fatal("copy scope mismatch")
		}
		v.save(w, all)
		p19WaitUntil(t, time.Second*3, func() bool { pumpMessages(); return v.export == nil }, "export timeout")
		data, err := os.ReadFile(path)
		if err != nil || string(data) != want || !strings.Contains(v.note, "已导出") {
			t.Fatal("save scope mismatch")
		}
	}
}

func TestP25CancellationAndReopen(t *testing.T) {
	d, _ := p25Owner(t)
	body := strings.Repeat("row\n", 1000000)
	d.openLargeText("title", "scope", []string{body})
	old := d.modal.largeText
	d.closeModal()
	d.openLargeText("title", "scope", []string{body})
	v := p25Ready(t, d)
	select {
	case <-old.ready:
	case <-time.After(time.Second):
		t.Fatal("index worker stuck")
	}
	if v.src.Len() != 1000001 || old.ctx.Err() == nil {
		t.Fatal("stale source")
	}
	w := d.modal.winuiWin
	v.edit.Value = "no match"
	v.search(w, false)
	v.choose = func(host.FileDialog) (string, bool, error) { return "", false, nil }
	v.save(w, true)
	if v.export != nil || !strings.Contains(v.note, "取消") {
		t.Fatal("picker cancel")
	}
	path := filepath.Join(t.TempDir(), "file.txt")
	v.choose = func(o host.FileDialog) (string, bool, error) {
		if !o.Save || o.NoOverwritePrompt {
			t.Fatal("missing overwrite confirmation")
		}
		return path, true, nil
	}
	v.tv.SetSelection(0, v.src.Len()-1)
	v.save(w, false)
	job := v.export
	d.closeModal()
	d.openLargeText("new", "scope", []string{"new"})
	nv := p25Ready(t, d)
	select {
	case <-job.done:
	case <-time.After(4 * time.Second):
		t.Fatal("export worker stuck")
	}
	pumpMessages()
	ls, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(ls) != 0 || v.ctx.Err() == nil || v.tv.SearchStats().Searching || p25Text(t, nv) != "new" || nv.note != "" {
		t.Fatal("late result or temporary file")
	}
}

func TestP25ThreeRoutesHandles(t *testing.T) {
	d, s := p25Owner(t)
	b := testOffscreenSurface(t, 800)
	d.app.api.sent = true
	d.app.api.response = &apiResponse{body: "{\"demo\":true}"}
	round := func(i int) {
		for j := 0; j < 3; j++ {
			p19ActivateOwner(d.hwnd)
			switch (i + j) % 3 {
			case 0:
				p25CellMenu(t, d, s, b.dc)
				d.explorerMenuChooseKind("rs-text")
				d.drainPending()
			case 1:
				p25Messages(t, d, s, b.dc)
			case 2:
				idx := p25ResponseMenu(t, d, b.dc)
				d.toolPopupChoose(idx)
			}
			v := p25Ready(t, d)
			d.closeModal()
			pumpMessages()
			if d.modal.open || v.ctx.Err() == nil || !isWindowEnabledTest(d.hwnd) {
				t.Fatal("owner or job still active")
			}
		}
	}
	for i := 0; i < 10; i++ {
		round(i)
	}
	flushIconGDI.Call()
	g, u, err := uitest.StableHandleBaseline(func() (int, int) { return gdiHandleCount(), userHandleCount() })
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 30; i++ {
		round(i)
	}
	flushIconGDI.Call()
	g1, u1 := gdiHandleCount(), userHandleCount()
	t.Logf("90 viewer lifetimes GDI %d -> %d USER %d -> %d", g, g1, u, u1)
	if g <= 0 || u <= 0 || g1 > g || u1 > u {
		t.Fatal("viewer handle growth")
	}
}

func TestP25SparseMatchNavigation(t *testing.T) {
	d, _ := p25Owner(t)
	data := "命中\n" + strings.Repeat("other\n", 600) + strings.Repeat("命中\n", 1023) + strings.Repeat("other\n", 15000) + "命中"
	d.openLargeText("viewer", "sparse", []string{data})
	v := p25Ready(t, d)
	w := d.modal.winuiWin
	edit := ownedModalEdit(t, d)
	p19SetEditText(edit, "命中")
	p19SendKey(edit, 13, 0)
	check := func(row int) {
		t.Helper()
		p19WaitUntil(t, 3*time.Second, func() bool { pumpMessages(); return !v.tv.SearchStats().Searching }, "navigation stalled")
		snapshotOwnedModal(t, d)
		m, ok := v.tv.CurrentMatch()
		if !ok || m.Index != row || v.tv.SearchStats().CachedMatches > 1024 || row < v.tv.Offset || row >= v.tv.Offset+v.tv.VisibleRows() {
			t.Fatalf("expected visible row=%d got %+v offset=%d stats=%+v", row, m, v.tv.Offset, v.tv.SearchStats())
		}
	}
	key := func(prev bool) {
		t.Helper()
		p19SetShiftState(prev)
		defer p19SetShiftState(false)
		p19SendKey(edit, 114, 0)
	}
	check(0)
	for range 1023 {
		v.search(w, false)
	}
	check(1623)
	key(false)
	check(16624)
	for range 1023 {
		v.search(w, true)
	}
	check(601)
	key(true)
	check(0)
	key(true)
	check(16624)
	key(false)
	check(0)

	// Replace a queued navigation before the posted continuation executes.
	v.search(w, false)
	if !v.tv.SearchStats().Searching {
		t.Fatal("sparse navigation did not yield")
	}
	p19SetEditText(edit, "other")
	v.search(w, false)
	check(1)
	p19SetEditText(edit, "命中")
	v.search(w, false)
	check(0)
	// A fresh query fills the first 1024 slots. Advance to the last cached
	// hit before closing during the scan across the 15,000-line gap.
	for range 1023 {
		v.search(w, false)
	}
	check(1623)
	v.search(w, false)
	if !v.tv.SearchStats().Searching {
		t.Fatal("expected continuation before close")
	}
	d.closeModal()
	pumpMessages()
	if v.tv.SearchStats().Searching || v.tv.SearchStats().CachedMatches != 0 {
		t.Fatal("closed viewer kept search state")
	}
}
