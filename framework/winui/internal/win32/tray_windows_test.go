package win32

import (
	"strings"
	"testing"
	"unsafe"
)

func TestTrayStructABIAndTruncation(t *testing.T) {
	ptr := unsafe.Sizeof(uintptr(0))
	wantSize := uintptr(956)
	if ptr == 8 {
		wantSize = 976
	}
	if got := unsafe.Sizeof(NotifyIconDataW{}); got != wantSize {
		t.Fatalf("NOTIFYICONDATAW size = %d, want %d (ptr=%d)", got, wantSize, ptr)
	}
	var d NotifyIconDataW
	offsets := []struct {
		name string
		got  uintptr
		want uintptr
	}{
		{"Hwnd", unsafe.Offsetof(d.Hwnd), 4},
		{"UID", unsafe.Offsetof(d.UID), 8},
		{"UFlags", unsafe.Offsetof(d.UFlags), 12},
		{"UCallbackMessage", unsafe.Offsetof(d.UCallbackMessage), 16},
		{"HIcon", unsafe.Offsetof(d.HIcon), 20},
		{"SzTip", unsafe.Offsetof(d.SzTip), 24},
		{"DwState", unsafe.Offsetof(d.DwState), 280},
		{"DwStateMask", unsafe.Offsetof(d.DwStateMask), 284},
		{"SzInfo", unsafe.Offsetof(d.SzInfo), 288},
		{"TimeoutOrVersion", unsafe.Offsetof(d.TimeoutOrVersion), 800},
		{"SzInfoTitle", unsafe.Offsetof(d.SzInfoTitle), 804},
		{"DwInfoFlags", unsafe.Offsetof(d.DwInfoFlags), 932},
		{"GuidItem", unsafe.Offsetof(d.GuidItem), 936},
		{"HBalloonIcon", unsafe.Offsetof(d.HBalloonIcon), 952},
	}
	if ptr == 8 {
		for i := range offsets {
			switch offsets[i].name {
			case "Hwnd":
				offsets[i].want = 8
			case "UID":
				offsets[i].want = 16
			case "UFlags":
				offsets[i].want = 20
			case "UCallbackMessage":
				offsets[i].want = 24
			case "HIcon":
				offsets[i].want = 32
			case "SzTip":
				offsets[i].want = 40
			case "DwState":
				offsets[i].want = 296
			case "DwStateMask":
				offsets[i].want = 300
			case "SzInfo":
				offsets[i].want = 304
			case "TimeoutOrVersion":
				offsets[i].want = 816
			case "SzInfoTitle":
				offsets[i].want = 820
			case "DwInfoFlags":
				offsets[i].want = 948
			case "GuidItem":
				offsets[i].want = 952
			case "HBalloonIcon":
				offsets[i].want = 968
			}
		}
	}
	for _, o := range offsets {
		if o.got != o.want {
			t.Errorf("NOTIFYICONDATAW.%s offset = %d, want %d", o.name, o.got, o.want)
		}
	}
	firstZero := func(a []uint16) int {
		for i, u := range a {
			if u == 0 {
				return i
			}
		}
		return len(a)
	}
	SetNotifyIconTip(&d, strings.Repeat("T", 500))
	if n := firstZero(d.SzTip[:]); n != 127 || d.SzTip[127] != 0 {
		t.Fatalf("tip truncation length = %d", n)
	}
	SetNotifyIconTip(&d, strings.Repeat("😀", 300))
	n := firstZero(d.SzTip[:])
	if n >= 128 || n%2 != 0 || (n > 0 && d.SzTip[n-1] >= 0xD800 && d.SzTip[n-1] <= 0xDBFF) {
		t.Fatalf("surrogate split at %d", n)
	}
	SetNotifyIconTip(&d, "a\x00b")
	if n := firstZero(d.SzTip[:]); n != 2 || d.SzTip[2] != 0 {
		t.Fatalf("embedded NUL sanitized length = %d", n)
	}
	SetNotifyIconInfo(&d, strings.Repeat("题", 200), strings.Repeat("文", 500))
	if n := firstZero(d.SzInfoTitle[:]); n != 63 || d.SzInfoTitle[63] != 0 {
		t.Fatalf("info title length = %d", n)
	}
	if n := firstZero(d.SzInfo[:]); n != 255 || d.SzInfo[255] != 0 {
		t.Fatalf("info body length = %d", n)
	}
	if TaskbarCreatedMessage() == 0 {
		t.Fatal("TaskbarCreated message is zero")
	}
	made := NewNotifyIconData(123, 7, 0x8003, 456, "tip")
	if made.CbSize != uint32(wantSize) || made.Hwnd != 123 || made.UID != 7 ||
		made.UCallbackMessage != 0x8003 || made.HIcon != 456 || made.UFlags != NifMessage|NifIcon|NifTip {
		t.Fatalf("NewNotifyIconData = %+v", made)
	}
}
