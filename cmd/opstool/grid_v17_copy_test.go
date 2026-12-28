package main

// v17 结果集选区/复制链路。

import (
	"strings"
	"testing"
	"unsafe"
)

func captureCopy(t *testing.T) (*string, func()) {
	t.Helper()
	prev := clipboardWriter
	var got string
	clipboardWriter = func(owner uintptr, text string) bool { got = text; return true }
	return &got, func() { clipboardWriter = prev }
}

func TestV17SingleCellCopy(t *testing.T) {
	d, s := gridFixture(t, 5, 3)
	out, restore := captureCopy(t)
	defer restore()
	s.view.selMode = selCell
	s.view.selRow, s.view.selCol = 1, 1
	d.copySelection(s)
	key := s.result.columns[1].key
	want := s.result.rows[1][key]
	if *out != want {
		t.Fatalf("单格复制=%q want %q", *out, want)
	}
	if !strings.Contains(d.app.toast, "已复制单元格值") {
		t.Fatalf("Toast=%q", d.app.toast)
	}
	if strings.Contains(*out, "\t") || strings.HasSuffix(*out, "\n") {
		t.Fatalf("单格复制不应带制表符/换行: %q", *out)
	}
}

func TestV17RangeTSVAndToast(t *testing.T) {
	d, s := gridFixture(t, 6, 4)
	out, restore := captureCopy(t)
	defer restore()
	s.view.selMode = selRange
	s.view.selAnchorRow, s.view.selAnchorCol = 1, 1
	s.view.selRow, s.view.selCol = 3, 2
	d.copySelection(s)
	lines := strings.Split(strings.TrimRight(*out, "\r\n"), "\r\n")
	if len(lines) != 3 {
		t.Fatalf("选区行数=%d want 3", len(lines))
	}
	if fields := strings.Split(lines[0], "\t"); len(fields) != 2 {
		t.Fatalf("选区列数=%d want 2 (%q)", len(fields), lines[0])
	}
	if !strings.Contains(d.app.toast, "3 行 × 2 列") {
		t.Fatalf("Toast=%q", d.app.toast)
	}
}

func TestV17NoSelectionCopiesHeader(t *testing.T) {
	d, s := gridFixture(t, 4, 3)
	out, restore := captureCopy(t)
	defer restore()
	s.view.selMode = selNone
	d.copySelection(s)
	first := strings.SplitN(*out, "\r\n", 2)[0]
	labels := []string{s.result.columns[0].label, s.result.columns[1].label, s.result.columns[2].label}
	if first != strings.Join(labels, "\t") {
		t.Fatalf("表头=%q want %q", first, strings.Join(labels, "\t"))
	}
	if !strings.Contains(d.app.toast, "含表头") {
		t.Fatalf("Toast=%q", d.app.toast)
	}
}

func TestV17ClipboardRoundTrip(t *testing.T) {
	const want = "OpsTool 剪贴板 roundtrip"
	if !setClipboardText(0, want) {
		t.Fatal("剪贴板不可用")
	}
	if got := getClipboardText(0); got != want {
		t.Fatalf("剪贴板回读=%q want %q", got, want)
	}
	if isolatedClipboard != nil {
		return
	}
	getData := user32.NewProc("GetClipboardData")
	if r, _, _ := procOpenClipboard.Call(0); r == 0 {
		t.Fatal("无法打开剪贴板")
	}
	defer procCloseClipboard.Call()
	h, _, _ := getData.Call(cfUnicodeText)
	if h == 0 {
		t.Fatal("GetClipboardData 为空")
	}
	ptr, _, _ := procGlobalLock.Call(h)
	if ptr == 0 {
		t.Fatal("GlobalLock 失败")
	}
	defer procGlobalUnlock.Call(h)
	var u16 [128]uint16
	size, _, _ := procGlobalSize.Call(h)
	procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&u16[0])), ptr, min(size, unsafe.Sizeof(u16)))
	var sb strings.Builder
	for _, v := range u16 {
		if v == 0 {
			break
		}
		sb.WriteRune(rune(v))
	}
	if sb.String() != want {
		t.Fatalf("剪贴板回读=%q want %q", sb.String(), want)
	}
}
