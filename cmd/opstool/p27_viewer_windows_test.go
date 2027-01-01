package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/soldors/winui/host"
	"github.com/soldors/winui/widget"
	"github.com/twgh/xcgui/wapi"
)

func TestP27LargeTextRawCharacterRangesCopyAndSave(t *testing.T) {
	ctx := context.Background()
	records := []string{"a\r\nb\n", "c\rd\n"}
	src, err := indexLargeText(ctx, records)
	if err != nil {
		t.Fatal(err)
	}
	if src.Len() != 6 || src.At(0).Text != "a" || src.At(1).Text != "b" || src.At(2).Text != "" ||
		src.At(3).Text != "c" || src.At(4).Text != "d" || src.At(5).Text != "" {
		t.Fatalf("raw line index mismatch len=%d", src.Len())
	}
	wholeRaw := "a\r\nb\n\nc\rd\n"
	var got strings.Builder
	n, err := widget.WriteCharacterRangeTo(ctx, &got, src, widget.CharacterRange{StartLine: 0, StartByte: 0, EndLine: 5, EndByte: 0}, widget.SelectionWriteOptions{})
	if err != nil || int(n) != len(wholeRaw) || got.String() != wholeRaw {
		t.Fatalf("whole raw character range n=%d err=%v got=%q want=%q", n, err, got.String(), wholeRaw)
	}
	cases := []struct {
		r    widget.CharacterRange
		want string
	}{
		{widget.CharacterRange{StartLine: 0, StartByte: 0, EndLine: 1, EndByte: 1}, "a\r\nb"},
		{widget.CharacterRange{StartLine: 0, StartByte: 1, EndLine: 1, EndByte: 1}, "\r\nb"},
		{widget.CharacterRange{StartLine: 2, StartByte: 0, EndLine: 3, EndByte: 1}, "\nc"},
		{widget.CharacterRange{StartLine: 1, StartByte: 0, EndLine: 4, EndByte: 1}, "b\n\nc\rd"},
	}
	for _, tc := range cases {
		var b strings.Builder
		n, err := widget.WriteCharacterRangeTo(ctx, &b, src, tc.r, widget.SelectionWriteOptions{ChunkBytes: 3})
		if err != nil || b.String() != tc.want || int(n) != len(tc.want) {
			t.Fatalf("range %+v n=%d err=%v got=%q want=%q", tc.r, n, err, b.String(), tc.want)
		}
	}
	// Short-write loop, cancellation and bounded copy.
	var short strings.Builder
	sw := &p27ShortWriter{w: &short, max: 3}
	if n, err := widget.WriteCharacterRangeTo(ctx, sw, src, widget.CharacterRange{EndLine: 5}, widget.SelectionWriteOptions{ChunkBytes: 4}); err != nil || short.String() != wholeRaw || int(n) != len(wholeRaw) {
		t.Fatalf("short range writer n=%d err=%v got=%q", n, err, short.String())
	}
	if _, err := widget.WriteCharacterRangeTo(ctx, p25Short{}, src, widget.CharacterRange{EndLine: 5}, widget.SelectionWriteOptions{}); !errors.Is(err, io.ErrShortWrite) {
		t.Fatalf("zero short writer err=%v", err)
	}
	cctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := widget.WriteCharacterRangeTo(cctx, io.Discard, src, widget.CharacterRange{EndLine: 5}, widget.SelectionWriteOptions{}); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled range err=%v", err)
	}
	small, trunc := widget.CharacterRangeTextBounded(src, widget.CharacterRange{EndLine: 5}, 5)
	if !trunc || small != "a\r\nb\n" {
		t.Fatalf("bounded raw range=%q trunc=%v", small, trunc)
	}

	// Viewer copy/save uses raw terminators for character selection; line mode
	// keeps the existing normalized-LF behavior.
	d, _ := p25Owner(t)
	d.openLargeText("raw viewer", "scope", records)
	v := p25Ready(t, d)
	w := d.modal.winuiWin
	if !v.tv.SetCharacterSelection(0, 0, 1, 1) {
		t.Fatal("viewer char selection failed")
	}
	var clip string
	v.copy = func(text string, done func(error)) error {
		clip = text
		done(nil)
		return nil
	}
	v.copyRange(w, false)
	p19WaitUntil(t, time.Second, func() bool { pumpMessages(); return !v.copyPending }, "char copy")
	if clip != "a\r\nb" {
		t.Fatalf("char selection copy=%q want CRLF preserved", clip)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "range.txt")
	v.choose = func(host.FileDialog) (string, bool, error) { return path, true, nil }
	v.save(w, false)
	p19WaitUntil(t, 3*time.Second, func() bool { pumpMessages(); return v.export == nil }, "char save")
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "a\r\nb" {
		t.Fatalf("char selection save=%q err=%v", data, err)
	}
	v.tv.SetCharacterSelection(0, 0, 5, 0)
	v.copyRange(w, true)
	p19WaitUntil(t, time.Second, func() bool { pumpMessages(); return !v.copyPending }, "copy all")
	if clip != wholeRaw {
		t.Fatalf("copy all=%q want=%q", clip, wholeRaw)
	}
	v.tv.SetSelection(0, 1)
	v.copyRange(w, false)
	p19WaitUntil(t, time.Second, func() bool { pumpMessages(); return !v.copyPending }, "line copy")
	if clip != "a\nb" {
		t.Fatalf("line mode copy changed=%q want normalized LF", clip)
	}
	d.closeModal()
	pumpMessages()
}

type p27ShortWriter struct {
	w   io.Writer
	max int
}

func (w *p27ShortWriter) Write(p []byte) (int, error) {
	if len(p) > w.max {
		p = p[:w.max]
	}
	return w.w.Write(p)
}

func p27SetCtrlState(down bool) {
	var state [256]byte
	if down {
		state[0x11] = 0x80
		state[0xA2] = 0x80
	}
	user32.NewProc("SetKeyboardState").Call(uintptr(unsafe.Pointer(&state[0])))
}

func p27LP(x, y int32) uintptr {
	return uintptr(uint16(int16(x))) | uintptr(uint16(int16(y)))<<16
}

func TestP27LargeTextViewGotoStatusWrapCharacterState(t *testing.T) {
	d, _ := p25Owner(t)
	lines := []string{"第一行", "第二行 Needle 中文 😀", "第三行"}
	for i := 0; i < 20; i++ {
		lines = append(lines, fmt.Sprintf("普通行-%d needle", i))
	}
	data := strings.Join(lines, "\r\n") + "\r\n"
	d.openLargeText("P27 interactions", "scope", []string{data})
	v := p25Ready(t, d)
	w := d.modal.winuiWin
	if !v.tv.CharacterSelectionEnabled() {
		t.Fatal("viewer did not opt into character selection")
	}
	edit := ownedModalEdit(t, d)
	p19SetEditText(edit, "中文")
	p19SendKey(edit, 13, 0)
	p19WaitUntil(t, 3*time.Second, func() bool {
		pumpMessages()
		st := v.tv.SearchStats()
		_, ok := v.tv.CurrentMatch()
		return st.CachedMatches == 1 && !st.Searching && ok
	}, "中文 search")
	line, col, ok := v.tv.CurrentMatchPosition(v.src)
	if !ok || line != 2 {
		t.Fatalf("match position line=%d col=%d ok=%v", line, col, ok)
	}
	status := v.statusText()
	if !strings.Contains(status, fmt.Sprintf("当前第 %d 行第 %d 列", line, col)) || !strings.Contains(status, "已扫描") {
		t.Fatalf("status missing match line/col or progress: %q", status)
	}
	// Toggle wrap and character mode via commands; selection/search identity
	// remains logical.
	v.Activate(w, 0, viewWrap)
	if !v.tv.WrapEnabled() {
		t.Fatal("wrap toggle did not enable")
	}
	if l2, c2, ok2 := v.tv.CurrentMatchPosition(v.src); !ok2 || l2 != line || c2 != col {
		t.Fatalf("wrap changed match position %d:%d -> %d:%d", line, col, l2, c2)
	}
	v.Activate(w, 0, viewWrap)
	if v.tv.WrapEnabled() {
		t.Fatal("wrap toggle did not disable")
	}
	v.Activate(w, 0, viewCharMode)
	if v.tv.CharacterSelectionEnabled() {
		t.Fatal("char mode toggle did not disable")
	}
	v.Activate(w, 0, viewCharMode)
	if !v.tv.CharacterSelectionEnabled() {
		t.Fatal("char mode toggle did not re-enable")
	}
	// Real Ctrl+G message defers from the native EDIT to the modal KeyView.
	p27SetCtrlState(true)
	wapi.SendMessageW(edit, wapi.WM_KEYDOWN, 'G', 0)
	p27SetCtrlState(false)
	if !v.gotoMode {
		t.Fatal("Ctrl+G message did not enter goto mode")
	}
	snapshotOwnedModal(t, d)
	offsetBefore := v.tv.Offset
	p19SetEditText(edit, "99999")
	p19SendKey(edit, 13, 0)
	if v.tv.Offset != offsetBefore || !v.gotoMode || !strings.Contains(v.note, "行号无效") {
		t.Fatalf("out-of-range goto changed position/state: offset=%d->%d goto=%v note=%q", offsetBefore, v.tv.Offset, v.gotoMode, v.note)
	}
	p19SetEditText(edit, "22")
	p19SendKey(edit, 13, 0)
	snapshotOwnedModal(t, d)
	if v.gotoMode || v.tv.Offset > 21 || v.tv.Offset+max(1, v.tv.VisibleRows()) <= 21 || !strings.Contains(v.note, "已跳转到第 22 行") {
		t.Fatalf("valid goto failed: offset=%d visible=%d goto=%v note=%q", v.tv.Offset, v.tv.VisibleRows(), v.gotoMode, v.note)
	}
	if v.edit.Value != "中文" {
		t.Fatalf("goto did not restore search edit text: %q", v.edit.Value)
	}
	// Ctrl+F focuses/restores search edit.
	if !v.Key(w, host.KeyEvent{Ctrl: true, Key: 'F'}) || p19FocusWindow() != edit {
		t.Fatal("Ctrl+F did not focus search edit")
	}
	// Real mouse drag on a visible row creates a character selection through
	// DragPressView; scrollbar hit paths stay separate.
	snapshotOwnedModal(t, d)
	view := v.tv.ViewRect()
	dpi := w.DPI()
	lineH := (20*dpi + 48) / 96
	x := view.Left + 80
	y := view.Top + lineH/2
	h := snapshotOwnedModal(t, d)
	wapi.SendMessageW(h, 0x201, 1, p27LP(x, y))
	wapi.SendMessageW(h, 0x200, 1, p27LP(x+90, y))
	wapi.SendMessageW(h, 0x202, 0, p27LP(x+90, y))
	if _, _, _, _, ok := v.tv.CharacterSelection(); !ok {
		t.Fatal("mouse drag did not create character selection")
	}
	if txt, _ := v.tv.SelectedTextBounded(v.src, 0); txt == "" {
		t.Fatal("mouse drag character selection is empty")
	}
	p19SendKey(edit, 27, 0)
	pumpMessages()
}

func TestP27PartialSearchStatusNeverReportsCachedAsGlobal(t *testing.T) {
	d, _ := p25Owner(t)
	data := strings.Repeat("hit\n", 1500)
	d.openLargeText("partial", "scope", []string{data})
	v := p25Ready(t, d)
	edit := ownedModalEdit(t, d)
	p19SetEditText(edit, "hit")
	p19SendKey(edit, 13, 0)
	p19WaitUntil(t, 3*time.Second, func() bool {
		pumpMessages()
		st := v.tv.SearchStats()
		return st.Partial && !st.Searching && st.CachedMatches == 1024
	}, "partial search cap")
	status := v.statusText()
	if !strings.Contains(status, "仅缓存 1024 处") || !strings.Contains(status, "缓存不完整") || strings.Contains(status, " · 1024 处匹配") {
		t.Fatalf("partial search status treats cached cap as global total: %q", status)
	}
	d.closeModal()
	pumpMessages()
}

func TestP27ThreeRoutesUseNewViewerControls(t *testing.T) {
	d, s := p25Owner(t)
	b := testOffscreenSurface(t, 800)
	d.app.api.sent = true
	d.app.api.response = &apiResponse{body: "{\"demo\":true}\r\n第二行\n"}
	routes := []struct {
		name string
		open func()
	}{
		{"cell", func() {
			p25CellMenu(t, d, s, b.dc)
			d.explorerMenuChooseKind("rs-text")
			d.drainPending()
		}},
		{"messages", func() { p25Messages(t, d, s, b.dc) }},
		{"response", func() {
			idx := p25ResponseMenu(t, d, b.dc)
			d.toolPopupChoose(idx)
		}},
	}
	for _, rt := range routes {
		rt.open()
		v := p25Ready(t, d)
		w := d.modal.winuiWin
		if !v.tv.CharacterSelectionEnabled() {
			t.Fatalf("%s route did not opt into char selection", rt.name)
		}
		if v.src.Len() == 0 || !v.tv.SetCharacterSelection(0, 0, 0, min(1, len(v.src.At(0).Text))) {
			t.Fatalf("%s route contains no selectable text", rt.name)
		}
		if _, _, _, _, ok := v.tv.CharacterSelection(); !ok {
			t.Fatalf("%s route char selection disappeared", rt.name)
		}
		v.Activate(w, 0, viewWrap)
		if !v.tv.WrapEnabled() {
			t.Fatalf("%s route wrap toggle failed", rt.name)
		}
		before := v.tv.Offset
		if !v.tv.JumpToLine(1) || v.tv.Offset != 0 {
			t.Fatalf("%s route jump line failed before=%d", rt.name, before)
		}
		d.closeModal()
		pumpMessages()
	}
}
